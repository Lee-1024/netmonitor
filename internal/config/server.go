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
	Listen      string
	LogLevel    string
	DBPath      string
	Credentials string
	WebDir      string
	TLSCert     string
	TLSKey      string
	MaxEvents   int
	ArtifactDir string
}

// ParseServer 不读取全局参数，便于测试与复用；未知参数直接报错。
func ParseServer(args []string) (Server, error) {
	var c Server
	fs := flag.NewFlagSet("netmonitor-server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.StringVar(&c.Listen, "listen", "127.0.0.1:8080", "HTTP 监听地址")
	fs.StringVar(&c.LogLevel, "log-level", "info", "日志级别 debug/info/warn/error")
	fs.StringVar(&c.DBPath, "db", "data/netmonitor.db", "平台 SQLite 数据库路径")
	fs.StringVar(&c.Credentials, "credentials-file", "", "凭据 JSON 文件；指定后启用管理平台")
	fs.StringVar(&c.WebDir, "web-dir", "web/dist", "前端静态资源目录")
	fs.StringVar(&c.ArtifactDir, "artifact-dir", "artifacts", "已签名 Agent 二进制目录（只提供单文件下载）")
	fs.StringVar(&c.TLSCert, "tls-cert", "", "HTTPS 证书文件")
	fs.StringVar(&c.TLSKey, "tls-key", "", "HTTPS 私钥文件")
	fs.IntVar(&c.MaxEvents, "max-events", 100000, "最多保留的事件数，试用后端容量限制")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if fs.NArg() != 0 {
		return c, fmt.Errorf("不支持位置参数")
	}
	if (c.TLSCert == "") != (c.TLSKey == "") {
		return c, fmt.Errorf("tls-cert 与 tls-key 必须同时指定")
	}
	if c.MaxEvents < 100 || c.MaxEvents > 10000000 {
		return c, fmt.Errorf("max-events 范围 100–10000000")
	}
	_, port, err := net.SplitHostPort(c.Listen)
	if err != nil {
		return c, fmt.Errorf("listen 必须为 host:port: %w", err)
	}
	n, err := strconv.Atoi(port)
	if err != nil || n < 0 || n > 65535 {
		return c, fmt.Errorf("listen 端口必须在 0–65535 范围，0 表示由系统分配")
	}
	switch c.LogLevel {
	case "debug", "info", "warn", "error":
	default:
		return c, fmt.Errorf("log-level 必须为 debug/info/warn/error")
	}
	return c, nil
}
