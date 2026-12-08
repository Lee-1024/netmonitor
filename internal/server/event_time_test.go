package server

import (
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"path/filepath"
	"testing"
)

func TestEventTimeRange(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{
		DBPath:     filepath.Join(t.TempDir(), "events.db"),
		AdminToken: "admin", AgentTokens: map[string]string{"host": "agent"},
	}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	for id, timestamp := range map[string]string{
		"before": "2026-12-08T01:00:00Z",
		"start":  "2026-12-08T01:00:00.1Z",
		"inside": "2026-12-08T01:00:00.199999999Z",
		"end":    "2026-12-08T01:00:00.2Z",
	} {
		if _, err := p.db.Exec(`INSERT INTO events(id,host_id,kind,received_at,payload) VALUES(?,?,?,?,?)`, id, "host", "tcp_accept", timestamp, "{}"); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest("GET", "/api/v1/events?from=2026-12-08T09:00:00.1%2B08:00&to=2026-12-08T01:00:00.2Z", nil)
	req.Header.Set("Authorization", "Bearer admin")
	response := httptest.NewRecorder()
	p.Handler().ServeHTTP(response, req)
	var result struct {
		Items []struct{ ID string }
	}
	if err := json.Unmarshal(response.Body.Bytes(), &result); err != nil || response.Code != 200 || len(result.Items) != 2 {
		t.Fatalf("筛选失败，状态 %d，响应 %s，解析错误 %v", response.Code, response.Body, err)
	}
	for _, item := range result.Items {
		if item.ID != "start" && item.ID != "inside" {
			t.Fatalf("出现范围之外的记录 %s", item.ID)
		}
	}
}
