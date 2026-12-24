package server

import (
	"encoding/json"
	"fmt"
	"net/http"
	"time"
)

type agentConfigRequest struct {
	Version int `json:"version"`
	HTTP    struct {
		Enabled        bool     `json:"enabled"`
		ParsePorts     []uint16 `json:"parse_ports"`
		MaxConnections int      `json:"max_connections"`
		MaxHeaderBytes int      `json:"max_header_bytes"`
		TimeoutSeconds int      `json:"timeout_seconds"`
	} `json:"http"`
}

func (p *Platform) agentConfig(w http.ResponseWriter, r *http.Request) {
	host, admin := p.authorized(r)
	if r.Method == "GET" {
		if admin {
			host = r.URL.Query().Get("host_id")
			if host == "" {
				writeJSON(w, 400, map[string]string{"error": "管理员读取配置必须指定 host_id"})
				return
			}
		}
		var version int
		var raw string
		if p.db.QueryRowContext(r.Context(), p.bind("SELECT version,config FROM agent_configs WHERE host_id=?"), host).Scan(&version, &raw) != nil {
			writeJSON(w, 200, agentConfigRequest{Version: 1})
			return
		}
		var cfg agentConfigRequest
		if json.Unmarshal([]byte(raw), &cfg) != nil {
			writeJSON(w, 500, map[string]string{"error": "Agent 配置损坏"})
			return
		}
		writeJSON(w, 200, cfg)
		return
	}
	if !admin {
		writeJSON(w, 403, map[string]string{"error": "只有管理员可以修改 Agent 配置"})
		return
	}
	var cfg agentConfigRequest
	if readJSON(w, r, &cfg) != nil || cfg.Version <= 0 || cfg.HTTP.MaxConnections <= 0 || cfg.HTTP.MaxHeaderBytes <= 0 || cfg.HTTP.TimeoutSeconds <= 0 {
		writeJSON(w, 400, map[string]string{"error": "Agent 配置无效"})
		return
	}
	raw, _ := json.Marshal(cfg)
	var current int
	_ = p.db.QueryRowContext(r.Context(), p.bind("SELECT version FROM agent_configs WHERE host_id=?"), host).Scan(&current)
	if current > 0 && cfg.Version <= current {
		writeJSON(w, 409, map[string]string{"error": fmt.Sprintf("配置版本冲突，当前版本为 %d", current)})
		return
	}
	if _, err := p.db.ExecContext(r.Context(), p.bind("INSERT INTO agent_configs(host_id,version,config,updated_at) VALUES(?,?,?,?) ON CONFLICT(host_id) DO UPDATE SET version=excluded.version,config=excluded.config,updated_at=excluded.updated_at"), host, cfg.Version, string(raw), time.Now().UTC().Format(time.RFC3339Nano)); err != nil {
		p.failure(w, err)
		return
	}
	_, _ = p.db.ExecContext(r.Context(), p.bind("INSERT INTO audit(at,action,object) VALUES(?,?,?)"), time.Now().UTC().Format(time.RFC3339Nano), "agent_config_update", host)
	writeJSON(w, 200, cfg)
}
