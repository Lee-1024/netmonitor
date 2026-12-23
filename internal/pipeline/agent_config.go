package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
)

type HTTPConfig struct {
	Enabled        bool     `json:"enabled"`
	ParsePorts     []uint16 `json:"parse_ports"`
	MaxConnections int      `json:"max_connections"`
	MaxHeaderBytes int      `json:"max_header_bytes"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}
type AgentConfig struct {
	Version int        `json:"version"`
	HTTP    HTTPConfig `json:"http"`
}

func LoadAgentConfig(path string) (AgentConfig, error) {
	c := AgentConfig{Version: 1, HTTP: HTTPConfig{MaxConnections: 1024, MaxHeaderBytes: 8192, TimeoutSeconds: 10}}
	if path == "" {
		return c, nil
	}
	b, e := os.ReadFile(path)
	if e != nil {
		return c, fmt.Errorf("读取 Agent 配置失败: %w", e)
	}
	if e = json.Unmarshal(b, &c); e != nil {
		return c, fmt.Errorf("解析 Agent 配置失败: %w", e)
	}
	if c.Version <= 0 || c.HTTP.MaxConnections <= 0 || c.HTTP.MaxHeaderBytes <= 0 || c.HTTP.TimeoutSeconds <= 0 {
		return c, fmt.Errorf("Agent 配置值无效")
	}
	return c, nil
}
