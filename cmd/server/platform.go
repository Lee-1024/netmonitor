package main

import (
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"

	"netmonitor/internal/config"
	"netmonitor/internal/server"
)

// openPlatform 解析部署凭据并组装平台依赖。
func openPlatform(cfg config.Server, logger *slog.Logger, trust *server.AgentTrust) (*server.Platform, error) {
	if cfg.Credentials != "" || cfg.Accounts || len(cfg.AgentTokens) > 0 {
		var credentials struct {
			Admin  string            `json:"admin_token"`
			Agents map[string]string `json:"agents"`
		}
		credentials.Agents = cfg.AgentTokens
		if cfg.Credentials != "" {
			data, err := os.ReadFile(cfg.Credentials)
			if err != nil {
				return nil, fmt.Errorf("读取凭据失败: %w", err)
			}
			if err = json.Unmarshal(data, &credentials); err != nil {
				return nil, fmt.Errorf("凭据格式错误: %w", err)
			}
		}
		if cfg.LocalAgentTokenOutput != "" {
			host := os.Getenv("NETMONITOR_LOCAL_AGENT_HOST")
			if host == "" && len(credentials.Agents) == 1 {
				for id := range credentials.Agents {
					host = id
				}
			}
			token := credentials.Agents[host]
			if token == "" {
				return nil, fmt.Errorf("无法选择本机 Agent，请设置 NETMONITOR_LOCAL_AGENT_HOST")
			}
			if err := os.WriteFile(cfg.LocalAgentTokenOutput, []byte(token), 0600); err != nil {
				return nil, err
			}
			fmt.Println(host)
			fmt.Println(cfg.Listen)
			return nil, nil
		}
		password := cfg.BootstrapPassword
		if cfg.BootstrapPasswordFile != "" {
			data, err := os.ReadFile(cfg.BootstrapPasswordFile)
			if err != nil {
				return nil, fmt.Errorf("读取初始密码文件失败: %w", err)
			}
			password = strings.TrimRight(string(data), "\r\n")
		}
		if cfg.PostgresDSN == "" {
			cfg.PostgresDSN = os.Getenv("NETMONITOR_POSTGRES_DSN")
		}
		if cfg.ClickHouseDSN == "" {
			cfg.ClickHouseDSN = os.Getenv("NETMONITOR_CLICKHOUSE_DSN")
		}
		platform, err := server.OpenPlatform(server.PlatformOptions{AgentTrust: trust, PostgresMaxOpen: cfg.Postgres.MaxOpen, PostgresMaxIdle: cfg.Postgres.MaxIdle, PostgresLifetimeMinutes: cfg.Postgres.LifetimeMinutes, ClickHouseMaxOpen: cfg.ClickHouse.MaxOpen, ClickHouseMaxIdle: cfg.ClickHouse.MaxIdle, ClickHouseDialSeconds: cfg.ClickHouse.DialSeconds, ClickHouseWriteSeconds: cfg.ClickHouse.WriteSeconds, RetentionDays: cfg.ClickHouse.RetentionDays, Accounts: cfg.Accounts, SecureCookie: cfg.SecureCookie || cfg.TLSCert != "", BootstrapPassword: password, PostgresDSN: cfg.PostgresDSN, ClickHouseDSN: cfg.ClickHouseDSN, DBPath: cfg.DBPath, AdminToken: credentials.Admin, AgentTokens: credentials.Agents, MaxEvents: cfg.MaxEvents, WebDir: cfg.WebDir, ArtifactDir: cfg.ArtifactDir}, logger)
		if err != nil {
			return nil, fmt.Errorf("启动管理平台失败: %w", err)
		}
		return platform, nil
	}
	if cfg.LocalAgentTokenOutput != "" {
		return nil, fmt.Errorf("未配置 Agent 凭据")
	}
	return nil, nil

}
