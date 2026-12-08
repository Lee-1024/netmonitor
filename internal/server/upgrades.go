package server

import (
	"crypto/rand"
	"database/sql"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"netmonitor/internal/updater"
	"time"
)

func (p *Platform) releases(w http.ResponseWriter, r *http.Request) {
	rows, err := p.db.QueryContext(r.Context(), `SELECT manifest FROM releases ORDER BY version`)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer rows.Close()
	items := []json.RawMessage{}
	for rows.Next() {
		var data string
		if err = rows.Scan(&data); err != nil {
			p.failure(w, err)
			return
		}
		items = append(items, json.RawMessage(data))
	}
	writeJSON(w, 200, map[string]any{"items": items})
}

// importRelease 只导入元数据，真实制品必须由受控 HTTPS 仓库提供；更新器独立验签。
func (p *Platform) importRelease(w http.ResponseWriter, r *http.Request) {
	var m updater.Manifest
	if err := readJSON(w, r, &m); err != nil {
		writeJSON(w, 400, map[string]string{"error": "非法发布元数据"})
		return
	}
	sig, err := base64.StdEncoding.DecodeString(m.Signature)
	digest, derr := hex.DecodeString(m.SHA256)
	if err != nil || len(sig) != 64 || derr != nil || len(digest) != 32 || m.Version == "" || len(m.Version) > 100 || m.OS != "linux" || (m.Arch != "amd64" && m.Arch != "arm64") || updater.ValidateURL(m.URL) != nil {
		writeJSON(w, 400, map[string]string{"error": "发布平台、签名、摘要或 URL 格式错误"})
		return
	}
	m.ID = ""
	m.HostID = ""
	raw, _ := json.Marshal(m)
	tx, err := p.db.BeginTx(r.Context(), nil)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(r.Context(), p.bind(`INSERT INTO releases VALUES(?,?)`), m.Version, string(raw)); err != nil {
		writeJSON(w, 409, map[string]string{"error": "版本已存在，不可覆盖"})
		return
	}
	_, err = tx.ExecContext(r.Context(), p.bind(`INSERT INTO audit(at,action,object) VALUES(?,?,?)`), time.Now().UTC().Format(time.RFC3339Nano), "release_import", m.Version)
	if err != nil {
		p.failure(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 201, m)
}

type upgrade struct {
	ID        string `json:"id"`
	HostID    string `json:"host_id"`
	Version   string `json:"version"`
	Status    string `json:"status"`
	Message   string `json:"message"`
	UpdatedAt string `json:"updated_at"`
}

func (p *Platform) upgrades(w http.ResponseWriter, r *http.Request) {
	rows, err := p.db.QueryContext(r.Context(), `SELECT id,host_id,version,status,message,updated_at FROM upgrades ORDER BY updated_at DESC LIMIT 500`)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer rows.Close()
	items := []upgrade{}
	for rows.Next() {
		var u upgrade
		if err = rows.Scan(&u.ID, &u.HostID, &u.Version, &u.Status, &u.Message, &u.UpdatedAt); err != nil {
			p.failure(w, err)
			return
		}
		items = append(items, u)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
func (p *Platform) createUpgrade(w http.ResponseWriter, r *http.Request) {
	var input struct {
		HostID  string `json:"host_id"`
		Version string `json:"version"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeJSON(w, 400, map[string]string{"error": "非法请求"})
		return
	}
	if _, ok := p.opts.AgentTokens[input.HostID]; !ok {
		writeJSON(w, 400, map[string]string{"error": "主机未注册"})
		return
	}
	tx, err := p.db.BeginTx(r.Context(), nil)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	var raw, meta string
	if p.analytics != nil {
		// 同一主机的升级创建与状态更新在 PostgreSQL 事务内串行。
		if _, err = tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", input.HostID); err != nil {
			p.failure(w, err)
			return
		}
	}
	if err = tx.QueryRowContext(r.Context(), p.bind(`SELECT manifest FROM releases WHERE version=?`), input.Version).Scan(&raw); err != nil {
		writeJSON(w, 400, map[string]string{"error": "发布版本不存在"})
		return
	}
	if err = tx.QueryRowContext(r.Context(), p.bind(`SELECT metadata FROM hosts WHERE host_id=?`), input.HostID).Scan(&meta); err != nil {
		writeJSON(w, 400, map[string]string{"error": "主机尚未上报环境，不能升级"})
		return
	}
	var m updater.Manifest
	var host struct{ OS, Arch string }
	_ = json.Unmarshal([]byte(raw), &m)
	_ = json.Unmarshal([]byte(meta), &host)
	if m.OS != host.OS || m.Arch != host.Arch {
		writeJSON(w, 409, map[string]string{"error": "版本与主机平台不匹配"})
		return
	}
	var active int
	if err = tx.QueryRowContext(r.Context(), p.bind(`SELECT COUNT(*) FROM upgrades WHERE host_id=? AND status NOT IN ('succeeded','failed','rolled_back')`), input.HostID).Scan(&active); err != nil {
		p.failure(w, err)
		return
	}
	if active != 0 {
		writeJSON(w, 409, map[string]string{"error": "该主机已有未结束任务"})
		return
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		p.failure(w, err)
		return
	}
	u := upgrade{ID: hex.EncodeToString(id[:]), HostID: input.HostID, Version: input.Version, Status: "pending", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	_, err = tx.ExecContext(r.Context(), p.bind(`INSERT INTO upgrades VALUES(?,?,?,?,?,?)`), u.ID, u.HostID, u.Version, u.Status, "", u.UpdatedAt)
	if err == nil {
		_, err = tx.ExecContext(r.Context(), p.bind(`INSERT INTO audit(at,action,object) VALUES(?,?,?)`), u.UpdatedAt, "upgrade_create", u.ID)
	}
	if err != nil {
		p.failure(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 201, u)
}
func (p *Platform) pollUpgrade(w http.ResponseWriter, r *http.Request) {
	host, _ := p.authorized(r)
	if query := r.URL.Query().Get("host_id"); query != "" && query != host {
		writeJSON(w, 403, map[string]string{"error": "主机身份不匹配"})
		return
	}
	var id, raw string
	err := p.db.QueryRowContext(r.Context(), p.bind(`SELECT u.id,r.manifest FROM upgrades u JOIN releases r ON u.version=r.version WHERE u.host_id=? AND u.status NOT IN ('succeeded','failed','rolled_back') ORDER BY u.updated_at LIMIT 1`), host).Scan(&id, &raw)
	if errors.Is(err, sql.ErrNoRows) {
		writeJSON(w, 200, map[string]any{"item": nil})
		return
	}
	if err != nil {
		p.failure(w, err)
		return
	}
	var m updater.Manifest
	_ = json.Unmarshal([]byte(raw), &m)
	m.ID = id
	m.HostID = host
	writeJSON(w, 200, map[string]any{"item": m})
}
func (p *Platform) upgradeStatus(w http.ResponseWriter, r *http.Request) {
	host, _ := p.authorized(r)
	var input struct {
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	if err := readJSON(w, r, &input); err != nil || len(input.Message) > 2048 {
		writeJSON(w, 400, map[string]string{"error": "非法状态报告"})
		return
	}
	allowed := map[string]bool{"downloading": true, "switching": true, "verifying": true, "succeeded": true, "failed": true, "rolling_back": true, "rolled_back": true}
	if !allowed[input.Status] {
		writeJSON(w, 400, map[string]string{"error": "未知任务状态"})
		return
	}
	tx, err := p.db.BeginTx(r.Context(), nil)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	var previous string
	if p.analytics != nil {
		if _, err = tx.ExecContext(r.Context(), "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", host); err != nil {
			p.failure(w, err)
			return
		}
	}
	if err = tx.QueryRowContext(r.Context(), p.bind(`SELECT status FROM upgrades WHERE id=? AND host_id=?`), r.PathValue("id"), host).Scan(&previous); err != nil {
		writeJSON(w, 404, map[string]string{"error": "任务不存在"})
		return
	}
	terminal := previous == "succeeded" || previous == "failed" || previous == "rolled_back"
	if terminal && previous != input.Status {
		writeJSON(w, 409, map[string]string{"error": "终态不可更改"})
		return
	}
	_, err = tx.ExecContext(r.Context(), p.bind(`UPDATE upgrades SET status=?,message=?,updated_at=? WHERE id=? AND host_id=?`), input.Status, input.Message, time.Now().UTC().Format(time.RFC3339Nano), r.PathValue("id"), host)
	if err != nil {
		p.failure(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		p.failure(w, err)
		return
	}
	p.logger.Info("升级任务状态更新", "task_id", r.PathValue("id"), "host_id", host, "status", input.Status)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
