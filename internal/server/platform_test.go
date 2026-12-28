package server

import (
	"bytes"
	"encoding/json"
	"io"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestPlatformDurabilityAuthAndIdempotency(t *testing.T) {
	path := filepath.Join(t.TempDir(), "events.db")
	p, err := OpenPlatform(PlatformOptions{DBPath: path, AdminToken: "admin-secret", AgentTokens: map[string]string{"host-a": "agent-secret"}, MaxEvents: 100}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	h := p.Handler()
	req := func(method, url, token, body string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, url, bytes.NewBufferString(body))
		r.Header.Set("Authorization", "Bearer "+token)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}
	payload := `{"events":[{"id":"same-id","kind":"tcp_state","payload":{"local":"127.0.0.1:80","remote":"10.0.0.1:1234"}}]}`
	if w := req("POST", "/api/v1/agent/events", "wrong", payload); w.Code != 401 {
		t.Fatal(w.Code)
	}
	for i := 0; i < 2; i++ {
		if w := req("POST", "/api/v1/agent/events", "agent-secret", payload); w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	if w := req("GET", "/api/v1/events", "agent-secret", ""); w.Code != 401 {
		t.Fatal("agent 不能查询管理接口")
	}
	w := req("GET", "/api/v1/events", "admin-secret", "")
	var response struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &response); err != nil || len(response.Items) != 1 {
		t.Fatalf("%s %v", w.Body.String(), err)
	}
	if w := req("POST", "/api/v1/agent/heartbeat", "agent-secret", `{"version":"dev","status":"running","capabilities":{"tcp":"enabled"}}`); w.Code != 200 {
		t.Fatalf("%s", w.Body.String())
	}
	p.Close()
	p, err = OpenPlatform(PlatformOptions{DBPath: path, AdminToken: "admin-secret", AgentTokens: map[string]string{"host-a": "agent-secret"}, MaxEvents: 100}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	h = p.Handler()
	w = req("GET", "/api/v1/events?host_id=host-a", "admin-secret", "")
	if stopped := req("POST", "/api/v1/agent/heartbeat", "agent-secret", `{"status":"stopped"}`); stopped.Code != 200 {
		t.Fatal(stopped.Body)
	}
	hosts := req("GET", "/api/v1/hosts", "admin-secret", "")
	var result struct {
		Items []struct {
			Online *bool
			Status string
		}
	}
	if json.Unmarshal(hosts.Body.Bytes(), &result) != nil || len(result.Items) != 1 || result.Items[0].Online == nil || *result.Items[0].Online || result.Items[0].Status != "stopped" {
		t.Fatal(hosts.Body)
	}
	response.Items = nil
	_ = json.Unmarshal(w.Body.Bytes(), &response)
	if len(response.Items) != 1 {
		t.Fatalf("重启丢数据: %s", w.Body.String())
	}
}

func TestRetentionDoesNotReinsertDuplicate(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "events.db"), AdminToken: "admin", AgentTokens: map[string]string{"host": "agent"}, MaxEvents: 1}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for _, id := range []string{"first", "second", "first"} {
		r := httptest.NewRequest("POST", "/api/v1/agent/events", bytes.NewBufferString(`{"events":[{"id":"`+id+`","kind":"test","payload":{}}]}`))
		r.Header.Set("Authorization", "Bearer agent")
		w := httptest.NewRecorder()
		p.Handler().ServeHTTP(w, r)
		if w.Code != 200 {
			t.Fatalf("%d %s", w.Code, w.Body.String())
		}
	}
	var id string
	if err = p.db.QueryRow(`SELECT id FROM events`).Scan(&id); err != nil || id != "second" {
		t.Fatalf("重试不应挤掉新事件: %s %v", id, err)
	}
}
