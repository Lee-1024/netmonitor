package server

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// 外部模式只接收独立测试实例的显式配置，绝不沿用服务端运行环境的 DSN。
func TestTrafficReplay(t *testing.T) {
	t.Run("sqlite", func(t *testing.T) {
		checkTrafficReplay(t, PlatformOptions{DBPath: filepath.Join(t.TempDir(), "replay.db")})
	})
	t.Run("dual", func(t *testing.T) {
		pg, ch := os.Getenv("NETMONITOR_TEST_POSTGRES_DSN"), os.Getenv("NETMONITOR_TEST_CLICKHOUSE_DSN")
		if pg == "" && ch == "" {
			t.Skip("requires isolated databases")
		}
		if pg == "" || ch == "" {
			t.Fatal("both test DSNs required")
		}
		checkTrafficReplay(t, PlatformOptions{PostgresDSN: pg, ClickHouseDSN: ch})
	})
}

func checkTrafficReplay(t *testing.T, opts PlatformOptions) {
	var id [12]byte
	if _, err := rand.Read(id[:]); err != nil {
		t.Fatal(err)
	}
	host := "test-" + hex.EncodeToString(id[:])
	opts.AdminToken = "test-admin"
	opts.AgentTokens = map[string]string{host: "test-agent"}
	p, err := OpenPlatform(opts, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if p != nil {
			p.Close()
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 25*time.Second)
	defer cancel()
	event := eventInput{ID: "bucket-1", Kind: "interface_traffic", Payload: json.RawMessage(`{"from":"2026-01-01T00:00:00Z","to":"2026-01-01T00:00:30Z","interfaces":{"lo":{"rx_bytes":77}}}`)}
	if p.analytics != nil {
		// 模拟 PG 已保留键，但分析库写入尚未开始。
		if _, err = p.db.ExecContext(ctx, "INSERT INTO event_identity(host_id,id,received_at) VALUES($1,$2,statement_timestamp())", host, event.ID); err != nil {
			t.Fatal(err)
		}
	}
	if err = p.storeEvents(ctx, host, []eventInput{event, event}); err != nil {
		t.Fatal(err)
	}
	if p.analytics != nil {
		// 复现分析库已提交而 PG 确认丢失的持久状态，只操作本次随机测试主机。
		if _, err = p.db.ExecContext(ctx, "UPDATE event_identity SET delivered=false WHERE host_id=$1 AND id=$2", host, event.ID); err != nil {
			t.Fatal(err)
		}
	}
	// 重启服务端，确保去重不依赖进程内状态。
	if err = p.Close(); err != nil {
		t.Fatal(err)
	}
	p, err = OpenPlatform(opts, slog.Default())
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = p.storeEvents(ctx, host, []eventInput{event}); err != nil {
			t.Fatal(err)
		}
	}
	rows, _, err := p.queryEvents(ctx, [2]time.Time{}, map[string]string{"host_id": host, "kind": event.Kind}, nil, 0, "", 10)
	if err != nil || len(rows) != 1 {
		t.Fatalf("replay: %d rows, %v", len(rows), err)
	}
	var data struct {
		Interfaces map[string]struct {
			Bytes int `json:"rx_bytes"`
		}
	}
	if json.Unmarshal(rows[0]["payload"].(json.RawMessage), &data) != nil || data.Interfaces["lo"].Bytes != 77 {
		t.Fatal(rows)
	}
	if p.analytics != nil {
		var delivered bool
		if err = p.db.QueryRowContext(ctx, "SELECT delivered FROM event_identity WHERE host_id=$1 AND id=$2", host, event.ID).Scan(&delivered); err != nil || !delivered {
			t.Fatal(delivered, err)
		}
	}
}
