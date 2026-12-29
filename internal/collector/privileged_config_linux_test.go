package collector

import (
	"context"
	"net"
	"net/http"
	"net/http/httptest"
	"netmonitor/internal/pipeline"
	"os"
	"strings"
	"testing"
	"time"
)

func TestPrivilegedConfigLifecycle(t *testing.T) {
	if os.Getenv("NETMONITOR_PRIVILEGED") != "1" {
		t.Skip("requires dedicated Linux runner")
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(204) }))
	defer srv.Close()
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	policy := &HTTPPolicy{}
	initial := pipeline.DefaultConfig()
	policy.Desired.Store(&initial)
	ctx = WithPolicy(ctx, policy)
	observed := make(chan string, 4)
	ctx = WithHTTPPreview(ctx, "", func(p HTTPPreview) error {
		if p.Kind == "http_request" && p.Destination == srv.Listener.Addr().String() {
			select {
			case observed <- p.Host:
			case <-ctx.Done():
			}
		}
		return nil
	})
	done := make(chan error, 1)
	go func() {
		done <- WatchDNS(ctx, func() {}, func(DNSPacket) error { return nil }, func(UDPFlow) error { return nil })
	}()
	apply := func(cfg *pipeline.AgentConfig) {
		t.Helper()
		if err := cfg.Validate(); err != nil {
			t.Fatal(err)
		}
		policy.Desired.Store(cfg)
		for policy.Active.Load() != cfg {
			select {
			case err := <-done:
				t.Fatal("capture stopped", err)
			case <-ctx.Done():
				t.Fatal("apply timeout", cfg.Version)
			case <-time.After(20 * time.Millisecond):
			}
		}
		t.Log("active", cfg.Version, cfg.HTTP)
	}
	apply(&initial)
	request := func(host string) {
		r, err := http.NewRequestWithContext(ctx, "GET", srv.URL, nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = host
		r.Close = true
		r.Header.Set("X-Padding", strings.Repeat("x", 1300))
		res, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		res.Body.Close()
		if res.StatusCode != 204 {
			t.Fatal(res.Status)
		}
	}
	small := initial
	small.Version = 1
	small.HTTP = pipeline.HTTPConfig{Enabled: true, MaxConnections: 8, TimeoutSeconds: 2, MaxHeaderBytes: 1024, ParsePorts: []uint16{uint16(srv.Listener.Addr().(*net.TCPAddr).Port)}}
	apply(&small)
	request("small.test")
	for policy.RequestHeaderLimitHits.Load() == 0 {
		select {
		case <-ctx.Done():
			t.Fatal("expected header limit")
		case <-time.After(20 * time.Millisecond):
		}
	}
	large := small
	large.Version = 2
	large.HTTP.MaxHeaderBytes = 4096
	large.HTTP.MaxConnections = 16
	large.HTTP.TimeoutSeconds = 4
	apply(&large)
	request("large.test")
	select {
	case host := <-observed:
		if host != "large.test" {
			t.Fatal(host)
		}
	case <-ctx.Done():
		t.Fatal("missing request")
	}
	off := initial
	off.Version = 3
	apply(&off)
	request("disabled.test")
	cancel()
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	if len(observed) != 0 || policy.Failed.Load() {
		t.Fatal("unexpected capture")
	}
}
