package server

import (
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"netmonitor/internal/updater"
	"time"
)

func (p *Platform) upgradeHealth(w http.ResponseWriter, r *http.Request) {
	host, _ := p.authorized(r)
	var version, status, at, metadata string
	err := p.db.QueryRowContext(r.Context(), p.bind("SELECT u.version,u.status,h.last_seen,h.metadata FROM upgrades u JOIN hosts h ON u.host_id=h.host_id WHERE u.id=? AND u.host_id=?"), r.PathValue("id"), host).Scan(&version, &status, &at, &metadata)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, 404, map[string]string{"error": "任务不存在"})
		return
	}
	if err != nil {
		p.failure(w, err)
		return
	}
	if status != "verifying" {
		writeJSON(w, 409, map[string]string{"error": "任务未进入健康验证阶段"})
		return
	}
	writeJSON(w, 200, assessHeartbeat(version, at, metadata, time.Now()))
}

func assessHeartbeat(version, at, metadata string, now time.Time) updater.Health {
	var m struct {
		Version, Status string
		Capabilities    struct {
			Invocation string `json:"invocation_id"`
			Queue      bool   `json:"queue_self_check"`
			Modules    map[string]struct{ Status string }
		}
	}
	seen, err := time.Parse(time.RFC3339Nano, at)
	if err != nil || seen.After(now) || now.Sub(seen) > 45*time.Second || json.Unmarshal([]byte(metadata), &m) != nil {
		return updater.Health{Reason: "心跳无效或过期"}
	}
	h := updater.Health{Version: m.Version, Invocation: m.Capabilities.Invocation}
	switch {
	case m.Version != version || h.Invocation == "":
		h.Reason = "实例或版本不匹配"
	case m.Status != "online":
		h.Reason = "Agent 未在线"
	case !m.Capabilities.Queue:
		h.Reason = "队列自检未通过"
	default:
		for _, name := range []string{"tcp_state", "tcp_accept", "process", "packet", "tcp_bytes"} {
			if m.Capabilities.Modules[name].Status != "active" {
				h.Reason = name + " 未就绪"
				return h
			}
		}
		h.Ready = true
	}
	return h
}
