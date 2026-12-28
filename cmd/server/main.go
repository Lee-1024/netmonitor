// 中央服务入口仅负责配置、日志和退出信号，业务逻辑放在 internal/server。
package main

import (
	"context"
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
	trust, err := server.LoadAgentTrust(cfg.AgentClientCA, cfg.AgentCertPins)
	if err != nil {
		logger.Error("加载 Agent 证书策略失败", "error", err)
		return 1
	}
	platform, err := openPlatform(cfg, logger, trust)
	if err != nil {
		logger.Error("初始化管理平台失败", "error", err)
		return 1
	}
	if cfg.LocalAgentTokenOutput != "" {
		return 0
	}
	handler := server.NewHandler(logger)
	if platform != nil {
		defer platform.Close()
		handler = platform.Handler()
	}
	if err := server.RunHandler(ctx, cfg.Listen, logger, handler, cfg.TLSCert, cfg.TLSKey, trust.TLSConfig()); err != nil {
		logger.Error("中央服务运行失败", "error", err)
		return 1
	}
	return 0
}
