package collector

import (
	"context"
	"net"
	"os"
	"testing"
	"time"

	"golang.org/x/sys/unix"
)

func TestUnknownUDPDirection(t *testing.T) {
	if udpDirection(&unix.SockaddrLinklayer{Pkttype: unix.PACKET_OTHERHOST}) != "unknown" {
		t.Fatal("unexpected attribution")
	}
}

func TestPrivilegedUDPLifecycle(t *testing.T) {
	if os.Getenv("NETMONITOR_PRIVILEGED") != "1" {
		t.Skip("requires dedicated Linux runner")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 16*time.Second)
	defer cancel()
	ready := make(chan struct{})
	done := make(chan error, 1)
	flows := make(chan UDPFlow, 16)
	namespace, err := os.Readlink("/proc/self/ns/net")
	if err != nil {
		t.Fatal(err)
	}
	targets := map[string]string{}
	var senders []*net.UDPConn
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		receiver, err := net.ListenPacket("udp", addr)
		if err != nil {
			t.Fatal(err)
		}
		defer receiver.Close()
		sender, err := net.DialUDP("udp", nil, receiver.LocalAddr().(*net.UDPAddr))
		if err != nil {
			t.Fatal(err)
		}
		defer sender.Close()
		targets[receiver.LocalAddr().String()] = sender.LocalAddr().String()
		senders = append(senders, sender)
	}
	go func() {
		done <- WatchDNS(ctx, func() { close(ready) }, func(DNSPacket) error { return nil }, func(f UDPFlow) error {
			if targets[f.Destination] == f.Source {
				select {
				case flows <- f:
				case <-ctx.Done():
				}
			}
			return nil
		})
	}()
	select {
	case <-ready:
	case err := <-done:
		t.Fatal(err)
	case <-ctx.Done():
		t.Fatal("startup timeout")
	}
	for _, sender := range senders {
		for range 3 {
			if _, err := sender.Write([]byte("udp")); err != nil {
				t.Fatal(err)
			}
		}
	}
	seen := map[string]bool{}
	for len(seen) < 2 {
		select {
		case f := <-flows:
			if f.Direction != "loopback" || f.Datagrams != 3 || f.PayloadBytes != 9 || f.Namespace != namespace || seen[f.Destination] {
				t.Fatal(f)
			}
			seen[f.Destination] = true
			t.Log(f.Destination, f.Datagrams, f.PayloadBytes)
		case err := <-done:
			t.Fatal("capture stopped", err)
		case <-ctx.Done():
			t.Fatal("missing flows", seen)
		}
	}
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}
