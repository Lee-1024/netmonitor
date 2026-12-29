package server

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"netmonitor/internal/pipeline"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestConfigLifecycle(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "data", "agent.json")
	local, err := pipeline.LoadAgentConfig(path)
	if err != nil || local.HTTP.Enabled || local.Version != 0 {
		t.Fatal(local, err)
	}
	if _, err = os.Stat(path); err != nil {
		t.Fatal(err)
	}
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(dir, "db"), AgentTokens: map[string]string{"a": "token", "b": "other"}, AdminToken: "secret"}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	srv := httptest.NewServer(p.Handler())
	defer srv.Close()
	token := filepath.Join(dir, "token")
	if err = os.WriteFile(token, []byte("token"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := pipeline.New(pipeline.Options{ServerURL: srv.URL, HostID: "a", TokenFile: token, SpoolDir: filepath.Join(dir, "q"), ConfigFile: path, AllowInsecure: true}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if empty, err := c.FetchAgentConfig(t.Context()); err != nil || empty.Version != 0 {
		t.Fatal("unexpected override", empty, err)
	}
	put := func(auth string, want int) {
		body, _ := json.Marshal(local)
		r := httptest.NewRequest("PUT", "/api/v1/agent-config?host_id=a", bytes.NewReader(body))
		r.Header.Set("Authorization", "Bearer "+auth)
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	local.HTTP.Enabled = true
	local.HTTP.ParsePorts = []uint16{0}
	put("secret", 400)
	local.HTTP.ParsePorts = []uint16{8080}
	put("token", 401)
	put("secret", 200)
	put("secret", 409)
	cfg, err := c.FetchAgentConfig(t.Context())
	if err != nil || cfg.Version != 1 || !cfg.HTTP.Enabled || cfg.HTTP.ParsePorts[0] != 8080 {
		t.Fatal(cfg, err)
	}
	if err = pipeline.SaveAgentConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	r := httptest.NewRequest("GET", "/api/v1/agent-config?host_id=b", nil)
	r.Header.Set("Authorization", "Bearer secret")
	w := httptest.NewRecorder()
	p.Handler().ServeHTTP(w, r)
	var other pipeline.AgentConfig
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &other) != nil || other.Version != 0 || other.HTTP.Enabled {
		t.Fatal(w.Body.String())
	}
	local = cfg
	local.HTTP.Enabled = false
	put("secret", 200)
	var count int
	if err = p.db.QueryRow("SELECT count(*) FROM audit WHERE action='agent_config_update'").Scan(&count); err != nil || count != 2 {
		t.Fatal(count, err)
	}
	srv.Close()
	if _, err = c.FetchAgentConfig(t.Context()); err == nil {
		t.Fatal("offline")
	}
	cached, err := pipeline.LoadAgentConfig(path)
	if err != nil || cached.Version != 1 {
		t.Fatal(cached, err)
	}
}

func TestHeartbeatClockOffset(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "clock.db"), AdminToken: "admin", AgentTokens: map[string]string{"h": "agent"}}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	h := p.Handler()
	for _, offset := range []time.Duration{time.Minute, -time.Minute, 0} {
		payload := map[string]any{"clock_offset_ms": 999999}
		if offset != 0 {
			payload["sent_at"] = time.Now().Add(offset).UTC()
		}
		raw, _ := json.Marshal(payload)
		r := httptest.NewRequest("POST", "/api/v1/agent/heartbeat", bytes.NewReader(raw))
		r.Header.Set("Authorization", "Bearer agent")
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatal(w.Body)
		}
		r = httptest.NewRequest("GET", "/api/v1/hosts", nil)
		r.Header.Set("Authorization", "Bearer admin")
		w = httptest.NewRecorder()
		h.ServeHTTP(w, r)
		var page struct {
			Items []struct {
				Offset *int64 `json:"clock_offset_ms"`
				Online bool
			}
		}
		if json.Unmarshal(w.Body.Bytes(), &page) != nil || len(page.Items) != 1 || !page.Items[0].Online {
			t.Fatal(w.Body)
		}
		v := page.Items[0].Offset
		if offset == 0 {
			if v != nil {
				t.Fatal("legacy offset")
			}
		} else if v == nil || *v > offset.Milliseconds() || *v < offset.Milliseconds()-3000 {
			t.Fatal(w.Body)
		}
	}
}
