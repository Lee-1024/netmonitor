package server

import (
	"context"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestDevelopmentLifecycle(t *testing.T) {
	logger := slog.Default()
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "dev.db"), AdminToken: "admin", AgentTokens: map[string]string{"local": "agent"}}, logger)
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := listener.Addr().String()
	done := make(chan error, 1)
	go func() { done <- serveListener(ctx, listener, logger, p.Handler(), "", "", nil) }()
	client := http.Client{Timeout: 3 * time.Second}
	for _, path := range []string{"/healthz", "/readyz"} {
		resp, err := client.Get("http://" + addr + path)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatal(path, resp.Status)
		}
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(12 * time.Second):
		t.Fatal("shutdown timeout")
	}
}
