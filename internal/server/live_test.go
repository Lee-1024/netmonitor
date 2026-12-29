package server

import (
	"bufio"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestLiveProxyReconnectAndRevocation(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "live.db"), Accounts: true, BootstrapPassword: "test-password-12", AgentTokens: map[string]string{"h": "agent"}}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	origin := httptest.NewServer(p.Handler())
	defer origin.Close()
	target, _ := url.Parse(origin.URL)
	proxy := httptest.NewServer(httputil.NewSingleHostReverseProxy(target))
	defer proxy.Close()
	client := http.Client{Timeout: 12 * time.Second}
	login, err := client.Post(proxy.URL+"/api/v1/login", "application/json", strings.NewReader(`{"username":"admin","password":"test-password-12"}`))
	if err != nil {
		t.Fatal(err)
	}
	login.Body.Close()
	cookie := login.Cookies()[0]
	open := func(want int) *http.Response {
		t.Helper()
		req, _ := http.NewRequest("GET", proxy.URL+"/api/v1/live", nil)
		req.AddCookie(cookie)
		res, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		if res.StatusCode != want {
			res.Body.Close()
			t.Fatal(res.Status)
		}
		return res
	}
	first := open(200)
	if first.Header.Get("Content-Type") != "text/event-stream" || first.Header.Get("X-Accel-Buffering") != "no" {
		t.Fatal(first.Header)
	}
	line, err := bufio.NewReader(first.Body).ReadString('\n')
	first.Body.Close()
	if err != nil || line != "data: 0\n" {
		t.Fatal(line, err)
	}
	p.hostRevision.Add(1)
	second := open(200)
	defer second.Body.Close()
	reader := bufio.NewReader(second.Body)
	if line, err = reader.ReadString('\n'); err != nil || line != "data: 1\n" {
		t.Fatal(line, err)
	}
	if _, err = p.db.Exec("DELETE FROM console_sessions"); err != nil {
		t.Fatal(err)
	}
	if _, err = io.ReadAll(reader); err != nil {
		t.Fatal(err)
	}
	open(401).Body.Close()
}
