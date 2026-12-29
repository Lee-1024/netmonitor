package collector

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/exec"
	"strconv"
	"syscall"
	"testing"
	"time"
)

func TestPrivilegedTCPLifecycle(t *testing.T) {
	if os.Getenv("NETMONITOR_PRIVILEGED") != "1" {
		t.Skip("requires dedicated Linux runner")
	}
	ln, err := net.ListenTCP("tcp4", &net.TCPAddr{IP: net.IPv4(127, 0, 0, 1)})
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	addr := ln.Addr().String()
	filter, err := NewTCPFilterWithPorts("", 0, 0, ln.Addr().(*net.TCPAddr).Port, "")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	ctx, modules := WithModules(ctx)
	ctx = WithProcessIdentity(ctx, os.DirFS("/proc"), "test")
	requests := make(chan HTTPPreview, 8)
	ctx = WithHTTPPreview(ctx, "", func(e HTTPPreview) error {
		if e.Destination == addr && e.Kind == "http_request" {
			select {
			case requests <- e:
			case <-ctx.Done():
			}
		}
		return nil
	})
	ctx, err = WithHTTPPorts(ctx, strconv.Itoa(ln.Addr().(*net.TCPAddr).Port))
	if err != nil {
		t.Fatal(err)
	}
	packetDone := make(chan error, 1)
	go func() {
		packetDone <- WatchDNS(ctx, func() {}, func(DNSPacket) error { return nil }, func(UDPFlow) error { return nil })
	}()
	done := make(chan error, 1)
	accepts := make(chan TCPAcceptEvent, 16)
	summaries := make(chan ConnectionSummary, 16)
	go func() {
		done <- WatchNetwork(ctx, slog.Default(), filter, func(value any) error {
			if e, ok := value.(TCPAcceptEvent); ok && e.Local == addr {
				select {
				case accepts <- e:
				case <-ctx.Done():
				}
			}
			if s, ok := value.(*ConnectionSummary); ok && s.Remote == addr {
				select {
				case summaries <- *s:
				case <-ctx.Done():
				}
			}
			return nil
		})
	}()
	for {
		states, _ := modules.Snapshot()
		if states["tcp_state"].Status == "active" && states["tcp_accept"].Status == "active" && states["packet"].Status == "active" {
			break
		}
		select {
		case err := <-packetDone:
			t.Fatal(err)
		case err := <-done:
			t.Fatal("probe stopped", err)
		case <-ctx.Done():
			t.Fatal(states)
		case <-time.After(25 * time.Millisecond):
		}
	}
	next := func(pid int) ConnectionSummary {
		select {
		case s := <-summaries:
			if s.Partial || s.Initiator == nil || s.Initiator.PID != uint32(pid) {
				t.Fatalf("missing initiator: %+v", s)
			}
			return s
		case err := <-done:
			t.Fatal("probe stopped", err)
		case <-ctx.Done():
			t.Fatal("missing close summary")
		}
		return ConnectionSummary{}
	}
	deadline, _ := ctx.Deadline()
	ln.SetDeadline(deadline)
	client, err := net.DialTimeout("tcp4", addr, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	peer, err := ln.AcceptTCP()
	if err != nil {
		t.Fatal(err)
	}
	defer peer.Close()
	peer.SetDeadline(deadline)
	// 关闭原始描述符后，副本仍应能在同一连接发送数据。
	file, err := client.(*net.TCPConn).File()
	if err != nil {
		t.Fatal(err)
	}
	dup, err := net.FileConn(file)
	file.Close()
	if err != nil {
		t.Fatal(err)
	}
	defer dup.Close()
	dup.SetDeadline(deadline)
	client.Close()
	if _, err = dup.Write([]byte("x")); err != nil {
		t.Fatal(err)
	}
	var buf [1]byte
	if _, err = io.ReadFull(peer, buf[:]); err != nil || buf[0] != 'x' {
		t.Fatal("shared FD", err)
	}
	if err = peer.SetLinger(0); err != nil {
		t.Fatal(err)
	}
	peer.Close()
	_, _ = dup.Read(buf[:])
	dup.Close()
	s := next(os.Getpid())
	if s.Outcome != "established_observed" || s.Local != client.LocalAddr().String() {
		t.Fatalf("short connection: %+v", s)
	}
	if s.Bytes == nil || s.Bytes.Sent != 1 || s.Bytes.RetransmittedSegments == nil || *s.Bytes.RetransmittedSegments != 0 {
		t.Fatalf("one-byte baseline: %+v", s.Bytes)
	}
	t.Log("TCP sent=1, retransmitted_segments=0")
	server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Connection", "close")
		w.WriteHeader(204)
	}), ReadHeaderTimeout: time.Second}
	defer server.Close()
	go server.Serve(ln)
	for _, method := range []string{"GET", "POST"} {
		cmd := exec.CommandContext(ctx, "curl", "-q", "--noproxy", "*", "-fsS", "--max-time", "2", "-H", "Host: lifecycle.test", "-X", method, "-w", "%{http_code}", "http://"+addr+"/")
		if data, err := cmd.CombinedOutput(); err != nil || string(data) != "204" {
			t.Fatalf("%s: %s %v", method, data, err)
		}
		summary := next(cmd.Process.Pid)
		select {
		case req := <-requests:
			if req.Source != summary.Local || req.Method != method || req.Host != "lifecycle.test" || summary.HTTPHost != req.Host || summary.HTTPMethod != method {
				t.Fatalf("request=%+v summary=%+v", req, summary)
			}
			t.Log(method, summary.Local, summary.HTTPHost, "matched")
		case <-ctx.Done():
			t.Fatal("missing HTTP request", method)
		}
		if summary.Outcome != "established_observed" {
			t.Fatalf("%s: %+v", method, summary)
		}
		for {
			select {
			case e := <-accepts:
				if e.Remote != summary.Local {
					continue
				}
				if e.PID != uint32(os.Getpid()) {
					t.Fatal("wrong receiver", e.PID)
				}
			case <-ctx.Done():
				t.Fatal("missing accept", method)
			}
			break
		}
		t.Log(method, "204, initiator and receiver matched")
	}
	server.Close()
	ln.Close()
	failed, err := net.DialTimeout("tcp4", addr, time.Second)
	if failed != nil {
		failed.Close()
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		t.Fatal("expected refusal", err)
	}
	s = next(os.Getpid())
	if s.Outcome != "establishment_not_observed" || s.ConnectDurationNS != nil {
		t.Fatalf("refused: %+v", s)
	}
	cancel()
	if err := <-packetDone; err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
