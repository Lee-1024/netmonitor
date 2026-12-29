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
	if err != nil || len(sig) != 64 || derr != nil || len(digest) != 32 || m.Version == "" || len(m.Version) > 100 || m.ValidatePlatform() != nil || updater.ValidateURL(m.URL) != nil {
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
	claim        string
	NotBefore    string `json:"not_before,omitempty"`
	ExpiresAt    string `json:"expires_at,omitempty"`
	StateVersion int    `json:"state_version"`
	Online       bool   `json:"online"`
	ID           string `json:"id"`
	HostID       string `json:"host_id"`
	Version      string `json:"version"`
	Status       string `json:"status"`
	Message      string `json:"message"`
	UpdatedAt    string `json:"updated_at"`
}

func (p *Platform) upgrades(w http.ResponseWriter, r *http.Request) {
	tx, err := p.db.BeginTx(r.Context(), nil)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	if err = p.expireTasks(r.Context(), tx, "", time.Now()); err != nil {
		p.failure(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		p.failure(w, err)
		return
	}
	rows, err := p.db.QueryContext(r.Context(), "SELECT u.id,u.host_id,u.version,u.status,u.message,u.updated_at,u.not_before,u.expires_at,COALESCE(h.last_seen,''),COALESCE(h.metadata,'') FROM upgrades u LEFT JOIN hosts h ON h.host_id=u.host_id ORDER BY u.updated_at DESC LIMIT 500")
	if err != nil {
		p.failure(w, err)
		return
	}
	defer rows.Close()
	items := []upgrade{}
	for rows.Next() {
		var u upgrade
		var seen, meta string
		if err = rows.Scan(&u.ID, &u.HostID, &u.Version, &u.Status, &u.Message, &u.UpdatedAt, &u.NotBefore, &u.ExpiresAt, &seen, &meta); err != nil {
			p.failure(w, err)
			return
		}
		u.StateVersion = updater.StateVersion(u.Status)
		u.Online = hostOnline(seen, meta)
		items = append(items, u)
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
func (p *Platform) createUpgrade(w http.ResponseWriter, r *http.Request) {
	var input struct {
		NotBefore *time.Time `json:"not_before"`
		ExpiresAt *time.Time `json:"expires_at"`
		HostID    string     `json:"host_id"`
		Version   string     `json:"version"`
	}
	if err := readJSON(w, r, &input); err != nil {
		writeJSON(w, 400, map[string]string{"error": "非法请求"})
		return
	}
	now := time.Now().UTC()
	start := now
	if input.NotBefore != nil {
		start = input.NotBefore.UTC()
	}
	end := start.Add(24 * time.Hour)
	if input.ExpiresAt != nil {
		end = input.ExpiresAt.UTC()
	}
	if !end.After(start) || !end.After(now) || start.Year() < 1 || end.Year() > 9999 {
		writeJSON(w, 400, map[string]string{"error": "维护窗口无效或已过期"})
		return
	}
	actor := "admin_token"
	if p.opts.Accounts {
		actor = p.sessionUser(r)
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
	var raw, meta, seen string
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
	if err = tx.QueryRowContext(r.Context(), p.bind(`SELECT metadata,last_seen FROM hosts WHERE host_id=?`), input.HostID).Scan(&meta, &seen); err != nil {
		writeJSON(w, 400, map[string]string{"error": "主机尚未上报环境，不能升级"})
		return
	}
	var m updater.Manifest
	var host struct{ OS, Arch, Kernel string }
	_ = json.Unmarshal([]byte(raw), &m)
	_ = json.Unmarshal([]byte(meta), &host)
	if !m.Compatible(host.OS, host.Arch, host.Kernel) {
		writeJSON(w, 409, map[string]string{"error": "版本与主机系统、架构或内核不匹配"})
		return
	}
	if err = p.expireTasks(r.Context(), tx, input.HostID, time.Now()); err != nil {
		p.failure(w, err)
		return
	}
	var active int
	if err = tx.QueryRowContext(r.Context(), p.bind(`SELECT COUNT(*) FROM upgrades WHERE host_id=? AND status NOT IN ('succeeded','failed','rolled_back','expired')`), input.HostID).Scan(&active); err != nil {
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
	u := upgrade{Online: hostOnline(seen, meta), NotBefore: start.Format(taskTime), ExpiresAt: end.Format(taskTime), ID: hex.EncodeToString(id[:]), HostID: input.HostID, Version: input.Version, Status: "pending", UpdatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	_, err = tx.ExecContext(r.Context(), p.bind(`INSERT INTO upgrades(id,host_id,version,status,message,updated_at,not_before,expires_at) VALUES(?,?,?,?,?,?,?,?)`), u.ID, u.HostID, u.Version, u.Status, "", u.UpdatedAt, u.NotBefore, u.ExpiresAt)
	if err == nil {
		err = p.taskAudit(r.Context(), tx, u, "upgrade_create", actor, "")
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
	err := p.db.QueryRowContext(r.Context(), p.bind(`SELECT u.id,r.manifest FROM upgrades u JOIN releases r ON u.version=r.version WHERE u.host_id=? AND u.expires_at='' AND u.claim_id='' AND u.status NOT IN ('succeeded','failed','rolled_back') ORDER BY u.updated_at LIMIT 1`), host).Scan(&id, &raw)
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
