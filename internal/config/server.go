// Package config 校验启动配置，在监听端口前暴露配置错误。
package config

import (
	"flag"
	"fmt"
	"io"
	"net"
	"strconv"
)

// Server 是中央服务的启动参数。默认仅监听本机，避免开发服务意外暴露。
type Server struct {
	Listen   string
	LogLevel string
}

// ParseServer 不读取全局参数，便于测试与复用；未知参数直接报错。
func ParseServer(args []string) (Server, error) {
	var c Server
	fs := flag.NewFlagSet("netmonitor-server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&c.Listen, "listen", "127.0.0.1:8080", "HTTP 监听地址")
	fs.StringVar(&c.LogLevel, "log-level", "info", "日志级别 debug/info/warn/error")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() != 0 {
		return c, fmt.Errorf("不支持位置参数")
	}
	_, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return c, fmt.Errorf("listen 必须为 host:port: %w", err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 1 || n > 65535 {
		return c, fmt.Errorf("listen 端口必须在 1–65535 范围")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return c, fmt.Errorf("log-level 必须为 debug/info/warn/error")
	}
	return c, nil
}
