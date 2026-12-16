package server

import (
	"context"
	"log/slog"
	"path/filepath"
	"testing"
	"time"
)

func TestConnectionTrendWindow(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{
		DBPath:     filepath.Join(t.TempDir(), "events.db"),
		AdminToken: "admin", AgentTokens: map[string]string{"host": "agent"},
	}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	now := time.Date(2026, 12, 8, 10, 0, 0, 0, time.UTC)

	for _, row := range []struct {
		id, host string
		offset   time.Duration
	}{
		{"before", "host", -time.Hour - time.Nanosecond},
		{"start", "host", -time.Hour},
		{"inside", "host", -time.Minute},
		{"end", "host", 0},
		{"other", "other", -time.Minute},
	} {
		if _, err := p.db.Exec(`INSERT INTO events(id,host_id,kind,received_at,payload) VALUES(?,?,?,?,?)`,
			row.id, row.host, "connection_summary", now.Add(row.offset).Format(time.RFC3339Nano), `{"local":"127.0.0.1:1234","remote":"127.0.0.1:8080"}`); err != nil {
			t.Fatal(err)
		}
	}
	result, err := p.queryConnectionTrends(context.Background(), "host", now, time.Hour)
	if err != nil || len(result.Hours) != 1 || result.Hours[0].Count != 2 || len(result.Peers) != 1 || result.Peers[0].Count != 2 || len(result.Pairs) != 1 || result.Pairs[0].Count != 2 || result.Pairs[0].Host != "host" {
		t.Fatalf("时间边界或主机范围错误: %+v %v", result, err)
	}
}

func TestServiceTrendGroupsEphemeralPorts(t *testing.T) {
	p, err := OpenPlatform(PlatformOptions{DBPath: filepath.Join(t.TempDir(), "test.db"), AdminToken: "admin", AgentTokens: map[string]string{"host": "agent"}}, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer p.Close()
	now := time.Now().UTC()
	for id, payload := range map[string]string{
		"a": `{"local":"a:1234","remote":"b:443","initiator":{"comm":"curl"}}`,
		"b": `{"local":"a:1235","remote":"b:443","initiator":{"comm":"curl"}}`,
		"c": `{"local":"a:80","remote":"b:1234","receiver":{"comm":"server"}}`,
		"d": `{"local":"a:80","remote":"b:1234"}`,
	} {
		if _, err := p.db.Exec("INSERT INTO events(id,host_id,kind,received_at,payload) VALUES(?,?,?,?,?)", id, "host", "connection_summary", now.Add(-time.Minute).Format(time.RFC3339Nano), payload); err != nil {
			t.Fatal(err)
		}
	}
	result, err := p.queryConnectionTrends(context.Background(), "host", now, time.Hour)
	if err != nil || len(result.Services) != 2 || result.Services[0].Count != 2 || result.Services[0].Endpoint != "b:443" || result.Services[1].Endpoint != "a:80" {
		t.Fatalf("服务排行错误: %+v %v", result.Services, err)
	}
}
