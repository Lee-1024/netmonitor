package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestGroupedServerConfig(t *testing.T) {
	path := filepath.Join(t.TempDir(), "server.yaml")
	data := []byte("server:\n  listen: '127.0.0.1:8033'\n  web_dir: ''\npostgresql:\n  dsn: pg\nclickhouse:\n  dsn: ch\nauth:\n  enabled: true\nagents:\n  tokens:\n    host: agent-token\n")
	if err := os.WriteFile(path, data, 0600); err != nil {
		t.Fatal(err)
	}
	cfg, err := ParseServer([]string{"--config", path, "--listen=127.0.0.1:8080"})
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Listen != "127.0.0.1:8080" || cfg.WebDir != "" || cfg.LogLevel != "info" || cfg.PostgresDSN != "pg" || cfg.ClickHouseDSN != "ch" || !cfg.Accounts || cfg.AgentTokens["host"] != "agent-token" {
		t.Fatal("分组配置、默认值或命令行覆盖未生效")
	}
	for _, invalid := range []string{"listen: ':8000'\n", "logging:\n  typo: info\n"} {
		if err := os.WriteFile(path, append(append([]byte{}, data...), invalid...), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := ParseServer([]string{"--config", path}); err == nil {
			t.Fatal("应拒绝重复声明或未知字段")
		}
	}
}
