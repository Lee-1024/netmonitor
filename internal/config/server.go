// Package config 校验启动配置，在监听端口前暴露配置错误。
package config

import (
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"
)

// Server 是中央服务的启动参数。默认仅监听本机，避免开发服务意外暴露。
type Server struct {
	AgentClientCA         string            `yaml:"agent_client_ca"`
	AgentCertPins         string            `yaml:"agent_cert_pins"`
	LocalAgentTokenOutput string            `json:"-" yaml:"-"`
	Postgres              Postgres          `json:"-" yaml:"-"`
	ClickHouse            ClickHouse        `json:"-" yaml:"-"`
	AgentTokens           map[string]string `yaml:"agent_tokens"`
	BootstrapPassword     string            `yaml:"bootstrap_password"`
	Accounts              bool              `yaml:"accounts"`
	PostgresDSN           string            `yaml:"postgres_dsn"`
	ClickHouseDSN         string            `yaml:"clickhouse_dsn"`
	BootstrapPasswordFile string            `yaml:"bootstrap_password_file"`
	SecureCookie          bool              `yaml:"secure_cookie"`
	Listen                string            `yaml:"listen"`
	LogLevel              string            `yaml:"log_level"`
	DBPath                string            `yaml:"db_path"`
	Credentials           string            `yaml:"credentials_file"`
	WebDir                string            `yaml:"web_dir"`
	TLSCert               string            `yaml:"tls_cert"`
	TLSKey                string            `yaml:"tls_key"`
	MaxEvents             int               `yaml:"max_events"`
	ArtifactDir           string            `yaml:"artifact_dir"`
}

// ParseServer 不读取全局参数，便于测试与复用；未知参数直接报错。
func ParseServer(args []string) (Server, error) {
	var c Server
	var path string
	fs := flag.NewFlagSet("netmonitor-server", flag.ContinueOnError)
	fs.SetOutput(io.Discard)
	fs.BoolVar(&c.SecureCookie, "secure-cookie", false, "仅在 HTTPS 下发送登录 Cookie")
	fs.StringVar(&c.LocalAgentTokenOutput, "local-agent-token-output", "", "开发启动时导出本机 Agent 令牌到临时文件")
	fs.StringVar(&path, "config", "", "服务端 YAML 配置文件")
	fs.StringVar(&c.Listen, "listen", "127.0.0.1:8080", "HTTP 监听地址")
	fs.StringVar(&c.LogLevel, "log-level", "info", "日志级别 debug/info/warn/error")
	fs.StringVar(&c.DBPath, "db", "data/netmonitor.db", "平台 SQLite 数据库路径")
	fs.StringVar(&c.Credentials, "credentials-file", "", "凭据 JSON 文件；指定后启用管理平台")
	fs.StringVar(&c.WebDir, "web-dir", "web/dist", "前端静态资源目录")
	fs.StringVar(&c.ArtifactDir, "artifact-dir", "artifacts", "已签名 Agent 二进制目录（只提供单文件下载）")
	fs.StringVar(&c.AgentClientCA, "agent-client-ca", "", "Agent 客户端 CA 文件")
	fs.StringVar(&c.AgentCertPins, "agent-cert-pins", "", "主机和客户端证书指纹绑定清单")
	fs.StringVar(&c.TLSCert, "tls-cert", "", "HTTPS 证书文件")
	fs.StringVar(&c.TLSKey, "tls-key", "", "HTTPS 私钥文件")
	fs.IntVar(&c.MaxEvents, "max-events", 100000, "最多保留的事件数，试用后端容量限制")
	if err := fs.Parse(args); err != nil {
		return c, err
	}
	if path != "" {
		overrides := map[string]string{}
		fs.Visit(func(f *flag.Flag) { overrides[f.Name] = f.Value.String() })
		file, err := os.Open(path)
		if err != nil {
			return c, err
		}
		defer file.Close()
		var decoder interface{ Decode(any) error }
		if strings.EqualFold(filepath.Ext(path), ".json") {
			legacy := json.NewDecoder(file)
			legacy.DisallowUnknownFields()
			decoder = legacy
		} else {
			decoder = &serverYAML{decoder: yaml.NewDecoder(file)}
		}
		if err := decoder.Decode(&c); err != nil {
			return c, fmt.Errorf("无法解析服务端配置，请检查字段名和类型")
		}
		var extra any
		if decoder.Decode(&extra) != io.EOF {
			return c, fmt.Errorf("配置文件只允许一个配置文档")
		}
		// 显式命令行参数覆盖文件，未指定的值保留文件设置。
		fs.Visit(func(f *flag.Flag) {
			if f.Name != "config" {
				_ = f.Value.Set(overrides[f.Name])
			}
		})
	}
	if fs.NArg() != 0 {
		return c, fmt.Errorf("不支持位置参数")
	}
	if (c.AgentClientCA == "") != (c.AgentCertPins == "") || c.AgentClientCA != "" && c.TLSCert == "" {
		return c, fmt.Errorf("Agent 双向 TLS 需要 HTTPS、客户端 CA 和证书指纹清单")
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
	return c, c.resolveDatabases()
}
