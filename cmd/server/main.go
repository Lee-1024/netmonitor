// 中央服务入口仅负责配置、日志和退出信号，业务逻辑放在 internal/server。
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"netmonitor/internal/config"
	"netmonitor/internal/logging"
	"netmonitor/internal/server"
	"os"
	"os/signal"
	"syscall"
)

func main() { os.Exit(run()) }

func run() int {
	logger, _ := logging.New(os.Stderr, "info", "server")
	cfg, err := config.ParseServer(os.Args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Println("用法: server [--listen 127.0.0.1:8080] [--log-level debug|info|warn|error]")
		return 0
	}
	if err != nil {
		logger.Error("启动配置错误", "error", err)
		return 2
	}
	logger, err = logging.New(os.Stderr, cfg.LogLevel, "server")
	if err != nil {
		return 2
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	handler := server.NewHandler(logger)
	if cfg.Credentials != "" {
		var credentials struct {
			Admin  string            `json:"admin_token"`
			Agents map[string]string `json:"agents"`
		}
		data, err := os.ReadFile(cfg.Credentials)
		if err != nil {
			logger.Error("读取凭据失败", "error", err)
			return 2
		}
		if err = json.Unmarshal(data, &credentials); err != nil {
			logger.Error("凭据格式错误", "error", err)
			return 2
		}
		platform, err := server.OpenPlatform(server.PlatformOptions{DBPath: cfg.DBPath, AdminToken: credentials.Admin, AgentTokens: credentials.Agents, MaxEvents: cfg.MaxEvents, WebDir: cfg.WebDir, ArtifactDir: cfg.ArtifactDir}, logger)
		if err != nil {
			logger.Error("启动管理平台失败", "error", err)
			return 1
		}
		defer platform.Close()
		handler = platform.Handler()
		logger.Info("管理平台已启用", "storage", "sqlite_preview", "max_events", cfg.MaxEvents)
	}
	if err := server.RunHandler(ctx, cfg.Listen, logger, handler, cfg.TLSCert, cfg.TLSKey); err != nil {
		logger.Error("中央服务运行失败", "error", err)
		return 1
	}
	return 0
}
