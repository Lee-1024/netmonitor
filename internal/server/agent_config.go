package server

import (
	"database/sql"
	"encoding/json"
	"net/http"
	"netmonitor/internal/pipeline"
	"time"
)

func (p *Platform) agentConfig(w http.ResponseWriter, r *http.Request) {
	agent := r.URL.Path == "/api/v1/agent/config"
	host := r.URL.Query().Get("host_id")
	if agent {
		host, _ = p.authorized(r)
	}
	if host == "" || p.opts.AgentTokens[host] == "" {
		writeJSON(w, 400, map[string]string{"error": "请选择已注册主机"})
		return
	}
	ctx := r.Context()
	var cfg pipeline.AgentConfig
	if r.Method == "GET" {
		var raw string
		err := p.db.QueryRowContext(ctx, p.bind("SELECT config FROM agent_configs WHERE host_id=?"), host).Scan(&raw)
		if err == sql.ErrNoRows {
			if agent {
				w.WriteHeader(204)
				return
			}
			cfg = pipeline.DefaultConfig()
		} else if err != nil {
			p.failure(w, err)
			return
		} else if json.Unmarshal([]byte(raw), &cfg) != nil || cfg.Validate() != nil {
			writeJSON(w, 500, map[string]string{"error": "配置损坏"})
			return
		}
		writeJSON(w, 200, cfg)
		return
	}
	if readJSON(w, r, &cfg) != nil || cfg.Validate() != nil || cfg.HTTP.ParsePorts == nil || cfg.Version >= 2147483646 {
		writeJSON(w, 400, map[string]string{"error": "配置无效，请检查端口、连接数与头部大小"})
		return
	}
	actor := "admin_token"
	if p.opts.Accounts {
		actor = p.sessionUser(r)
		if actor == "" {
			w.WriteHeader(401)
			return
		}
	}
	cfg.Version++
	raw, _ := json.Marshal(cfg)
	at := time.Now().UTC().Format(time.RFC3339Nano)
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	query := "UPDATE agent_configs SET version=?,config=?,updated_at=? WHERE host_id=? AND version=?"
	args := []any{cfg.Version, string(raw), at, host, cfg.Version - 1}
	if cfg.Version == 1 {
		query = "INSERT INTO agent_configs(version,config,updated_at,host_id) VALUES(?,?,?,?) ON CONFLICT(host_id) DO NOTHING"
		args = args[:4]
	}
	res, err := tx.ExecContext(ctx, p.bind(query), args...)
	if err != nil {
		p.failure(w, err)
		return
	}
	n, err := res.RowsAffected()
	if err != nil {
		p.failure(w, err)
		return
	}
	if n != 1 {
		writeJSON(w, 409, map[string]string{"error": "版本冲突，请重新加载配置"})
		return
	}
	audit, _ := json.Marshal(map[string]any{"host_id": host, "actor": actor, "config": cfg})
	if _, err = tx.ExecContext(ctx, p.bind("INSERT INTO audit(at,action,object) VALUES(?,?,?)"), at, "agent_config_update", string(audit)); err != nil {
		p.failure(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, cfg)
}
