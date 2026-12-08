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
			row.id, row.host, "connection_summary", now.Add(row.offset).Format(time.RFC3339Nano), `{"remote":"127.0.0.1:8080"}`); err != nil {
			t.Fatal(err)
		}
	}
	buckets, peers, err := p.queryConnectionTrends(context.Background(), "host", now, time.Hour)
	if err != nil || len(buckets) != 1 || buckets[0].Count != 2 || len(peers) != 1 || peers[0].Count != 2 {
		t.Fatalf("时间边界或主机范围错误: %+v %+v %v", buckets, peers, err)
	}
}
