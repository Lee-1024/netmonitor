package pipeline

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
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

func DefaultConfig() AgentConfig {
	return AgentConfig{HTTP: HTTPConfig{ParsePorts: []uint16{}, MaxConnections: 1024, MaxHeaderBytes: 8192, TimeoutSeconds: 10}}
}
func (c AgentConfig) Validate() error {
	h := c.HTTP
	if c.Version < 0 || c.Version > 2147483646 || h.MaxConnections < 1 || h.MaxConnections > 65536 || h.MaxHeaderBytes < 1024 || h.MaxHeaderBytes > 1048576 || h.TimeoutSeconds < 1 || h.TimeoutSeconds > 60 || len(h.ParsePorts) > 4096 || int64(h.MaxConnections)*int64(h.MaxHeaderBytes) > 128<<20 {
		return fmt.Errorf("配置超限，连接数与头部字节数乘积不得超过 128 MiB")
	}
	seen := map[uint16]bool{}
	for _, p := range h.ParsePorts {
		if p == 0 || seen[p] {
			return fmt.Errorf("端口不能为 0 或重复")
		}
		seen[p] = true
	}
	return nil
}
func SaveAgentConfig(path string, c AgentConfig) error {
	if err := c.Validate(); err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	b, err := json.MarshalIndent(c, "", "  ")
	if err != nil {
		return err
	}
	return writeIdentity(path, b)
}
func LoadAgentConfig(path string) (AgentConfig, error) {
	c := DefaultConfig()
	if path == "" {
		return c, nil
	}
	b, err := os.ReadFile(path)
	if os.IsNotExist(err) {
		return c, SaveAgentConfig(path, c)
	}
	if err != nil {
		return c, err
	}
	if err = json.Unmarshal(b, &c); err != nil {
		return c, err
	}
	// 旧服务在未配置时曾下发全零占位值，升级时恢复安全默认值。
	if c.Version == 1 && !c.HTTP.Enabled && len(c.HTTP.ParsePorts) == 0 && c.HTTP.MaxConnections == 0 && c.HTTP.MaxHeaderBytes == 0 && c.HTTP.TimeoutSeconds == 0 {
		c = DefaultConfig()
		return c, SaveAgentConfig(path, c)
	}
	return c, c.Validate()
}
