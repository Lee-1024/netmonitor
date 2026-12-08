package config

import (
	"fmt"
	"net"
	"net/url"
	"strconv"
)

type Postgres struct {
	DSN             string `yaml:"dsn"`
	Host            string `yaml:"host"`
	Port            int    `yaml:"port"`
	User            string `yaml:"user"`
	Password        string `yaml:"password"`
	Database        string `yaml:"database"`
	SSLMode         string `yaml:"sslmode"`
	MaxOpen         int    `yaml:"max_open_conns"`
	MaxIdle         int    `yaml:"max_idle_conns"`
	LifetimeMinutes int    `yaml:"conn_max_lifetime_minutes"`
}

type ClickHouse struct {
	Enabled       *bool  `yaml:"enabled"`
	DSN           string `yaml:"dsn"`
	Address       string `yaml:"address"`
	Database      string `yaml:"database"`
	Username      string `yaml:"username"`
	Password      string `yaml:"password"`
	DialSeconds   int    `yaml:"dial_timeout_seconds"`
	WriteSeconds  int    `yaml:"write_timeout_seconds"`
	MaxOpen       int    `yaml:"max_open_conns"`
	MaxIdle       int    `yaml:"max_idle_conns"`
	RetentionDays int    `yaml:"retention_days"`
}

func (c *Server) resolveDatabases() error {
	p, h := c.Postgres, c.ClickHouse
	if p.DSN != "" {
		c.PostgresDSN = p.DSN
	}
	if h.DSN != "" {
		c.ClickHouseDSN = h.DSN
	}
	if p.Host != "" {
		if c.PostgresDSN != "" || p.Port < 0 || p.Port > 65535 || p.Database == "" || p.User == "" {
			return fmt.Errorf("postgresql: 请检查 host、port、database、user，结构化地址须独立配置")
		}
		if p.Port == 0 {
			p.Port = 5432
		}
		if p.SSLMode == "" {
			p.SSLMode = "require"
		}
		u := url.URL{Scheme: "postgres", Host: net.JoinHostPort(p.Host, strconv.Itoa(p.Port)), User: url.UserPassword(p.User, p.Password), Path: "/" + p.Database, RawQuery: url.Values{"sslmode": {p.SSLMode}}.Encode()}
		c.PostgresDSN = u.String()
	}
	if h.Address != "" {
		u, err := url.Parse(h.Address)
		if err != nil || u.Hostname() == "" || u.User != nil || u.Fragment != "" || u.RawQuery != "" || (u.Path != "" && u.Path != "/") || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "clickhouse") || c.ClickHouseDSN != "" || h.Database == "" {
			return fmt.Errorf("clickhouse: address 须为 HTTP、HTTPS 或 clickhouse 地址，并单独设置 database")
		}
		u.Path = "/" + h.Database
		u.User = url.UserPassword(h.Username, h.Password)
		c.ClickHouseDSN = u.String()
	}
	if h.Enabled != nil {
		if !*h.Enabled {
			if c.PostgresDSN != "" {
				return fmt.Errorf("双库模式需要启用 ClickHouse")
			}
			c.ClickHouseDSN = ""
		} else if c.ClickHouseDSN == "" {
			return fmt.Errorf("启用 ClickHouse 后必须配置连接地址")
		}
	}
	if p.MaxOpen < 0 || p.MaxIdle < 0 || p.LifetimeMinutes < 0 || h.MaxOpen < 0 || h.MaxIdle < 0 || h.DialSeconds < 0 || h.WriteSeconds < 0 || h.RetentionDays < 0 || h.RetentionDays > 3650 {
		return fmt.Errorf("数据库连接池、超时或保留期超出范围")
	}
	if p.MaxOpen == 0 {
		p.MaxOpen = 25
	}
	if p.MaxIdle == 0 {
		p.MaxIdle = min(5, p.MaxOpen)
	}
	if p.LifetimeMinutes == 0 {
		p.LifetimeMinutes = 30
	}
	if h.MaxOpen == 0 {
		h.MaxOpen = 10
	}
	if h.MaxIdle == 0 {
		h.MaxIdle = min(5, h.MaxOpen)
	}
	if h.DialSeconds == 0 {
		h.DialSeconds = 5
	}
	if h.WriteSeconds == 0 {
		h.WriteSeconds = 30
	}
	if p.MaxIdle > p.MaxOpen || h.MaxIdle > h.MaxOpen {
		return fmt.Errorf("最大空闲连接数不得超过最大连接数")
	}
	c.Postgres, c.ClickHouse = p, h
	return nil
}
