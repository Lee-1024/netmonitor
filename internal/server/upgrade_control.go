package server

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"slices"
	"time"

	"netmonitor/internal/updater"
)

const taskFields = "id,host_id,version,status,message,updated_at,not_before,expires_at,claim_id"
const activeTask = "status NOT IN ('succeeded','failed','rolled_back','expired')"

var claimPattern = regexp.MustCompile("^[a-f0-9]{32}$")

func (p *Platform) initUpgradeControl() error {
	rows, err := p.db.Query("SELECT * FROM upgrades LIMIT 0")
	if err != nil {
		return err
	}
	cols, err := rows.Columns()
	rows.Close()
	if err != nil {
		return err
	}
	for _, name := range []string{"not_before", "expires_at", "claim_id"} {
		if !slices.Contains(cols, name) {
			if _, err = p.db.Exec("ALTER TABLE upgrades ADD COLUMN " + name + " TEXT NOT NULL DEFAULT ''"); err != nil {
				return err
			}
		}
	}
	return nil
}

func (u *upgrade) scan(row interface{ Scan(...any) error }) error {
	err := row.Scan(&u.ID, &u.HostID, &u.Version, &u.Status, &u.Message, &u.UpdatedAt, &u.NotBefore, &u.ExpiresAt, &u.claim)
	u.StateVersion = updater.StateVersion(u.Status)
	return err
}

func (p *Platform) taskAudit(ctx context.Context, tx *sql.Tx, u upgrade, action, actor, old string) error {
	data, _ := json.Marshal(map[string]any{"id": u.ID, "host_id": u.HostID, "version": u.Version, "actor": actor, "previous": old, "status": u.Status, "state_version": u.StateVersion, "not_before": u.NotBefore, "expires_at": u.ExpiresAt})
	_, err := tx.ExecContext(ctx, p.bind("INSERT INTO audit(at,action,object) VALUES(?,?,?)"), u.UpdatedAt, action, string(data))
	return err
}

func (p *Platform) advance(ctx context.Context, tx *sql.Tx, u *upgrade, status, message, actor string) error {
	old := u.Status
	u.Status = status
	u.StateVersion = updater.StateVersion(status)
	u.Message = message
	u.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	result, err := tx.ExecContext(ctx, p.bind("UPDATE upgrades SET status=?,message=?,updated_at=?,claim_id=? WHERE id=? AND host_id=? AND status=?"), status, message, u.UpdatedAt, u.claim, u.ID, u.HostID, old)
	if err != nil {
		return err
	}
	if n, err := result.RowsAffected(); err != nil || n != 1 {
		return fmt.Errorf("任务状态已变化")
	}
	return p.taskAudit(ctx, tx, *u, "upgrade_status", actor, old)
}

const taskTime = "2006-01-02T15:04:05.000000000Z"

// 只过期尚未切换的任务，切换后的验证与恢复必须能够继续。
func (p *Platform) expireTasks(ctx context.Context, tx *sql.Tx, host string, now time.Time) error {
	query := "SELECT " + taskFields + " FROM upgrades WHERE expires_at<>'' AND expires_at<=? AND status IN ('pending','claimed','downloading')"
	args := []any{now.UTC().Format(taskTime)}
	if host != "" {
		query += " AND host_id=?"
		args = append(args, host)
	}
	if p.analytics != nil {
		query += " ORDER BY id FOR UPDATE"
	}
	rows, err := tx.QueryContext(ctx, p.bind(query), args...)
	if err != nil {
		return err
	}
	var expired []upgrade
	for rows.Next() {
		var u upgrade
		if err = u.scan(rows); err != nil {
			rows.Close()
			return err
		}
		expired = append(expired, u)
	}
	rows.Close()
	if err = rows.Err(); err != nil {
		return err
	}
	for i := range expired {
		if err = p.advance(ctx, tx, &expired[i], "expired", "维护窗口结束，未执行切换", "server"); err != nil {
			return err
		}
	}
	return nil
}

func (p *Platform) controlTx(ctx context.Context, host string) (*sql.Tx, error) {
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	if p.analytics != nil {
		if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtextextended($1, 0))", host); err != nil {
			tx.Rollback()
			return nil, err
		}
	}
	if err = p.expireTasks(ctx, tx, host, time.Now()); err != nil {
		tx.Rollback()
		return nil, err
	}
	return tx, nil
}

func (p *Platform) claimUpgrade(w http.ResponseWriter, r *http.Request) {
	host, _ := p.authorized(r)
	var input struct {
		Claim string `json:"claim_id"`
	}
	if readJSON(w, r, &input) != nil || !claimPattern.MatchString(input.Claim) {
		writeJSON(w, 400, map[string]string{"error": "领取标识无效"})
		return
	}
	ctx := r.Context()
	tx, err := p.controlTx(ctx, host)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	var u upgrade
	query := "SELECT " + taskFields + " FROM upgrades WHERE host_id=? AND " + activeTask + " AND not_before<=? ORDER BY updated_at LIMIT 1"
	if p.analytics != nil {
		query += " FOR UPDATE"
	}
	err = u.scan(tx.QueryRowContext(ctx, p.bind(query), host, time.Now().UTC().Format(taskTime)))
	var item *updater.Manifest
	if err == nil && (u.Status == "pending" || u.claim == input.Claim && (u.Status == "claimed" || u.Status == "downloading")) {
		var raw, metadata, seen string
		err = tx.QueryRowContext(ctx, p.bind("SELECT r.manifest,h.metadata,h.last_seen FROM releases r JOIN hosts h ON h.host_id=? WHERE r.version=?"), host, u.Version).Scan(&raw, &metadata, &seen)
		if err != nil {
			p.failure(w, err)
			return
		}
		var agent struct{ OS, Arch, Kernel string }
		var m updater.Manifest
		if hostOnline(seen, metadata) && json.Unmarshal([]byte(metadata), &agent) == nil && json.Unmarshal([]byte(raw), &m) == nil && m.Compatible(agent.OS, agent.Arch, agent.Kernel) {
			if u.Status == "pending" {
				u.claim = input.Claim
				if err = p.advance(ctx, tx, &u, "claimed", "升级器已领取", host); err != nil {
					p.failure(w, err)
					return
				}
			}
			m.ID = u.ID
			m.HostID = host
			item = &m
		}
	} else if err != nil && !errors.Is(err, sql.ErrNoRows) {
		p.failure(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"item": item})
}
func hostOnline(seen, meta string) bool {
	at, err := time.Parse(time.RFC3339Nano, seen)
	var h struct{ Status string }
	age := time.Since(at)
	return err == nil && age >= 0 && age < 90*time.Second && json.Unmarshal([]byte(meta), &h) == nil && h.Status != "stopped"
}

func (p *Platform) upgradeStatus(w http.ResponseWriter, r *http.Request) {
	host, _ := p.authorized(r)
	var input struct {
		Status     string `json:"status"`
		Message    string `json:"message"`
		Claim      string `json:"claim_id"`
		Revision   int    `json:"state_version"`
		Invocation string `json:"invocation_id"`
	}
	if readJSON(w, r, &input) != nil || len(input.Message) > 2048 || updater.StateVersion(input.Status) < 2 || input.Status == "expired" {
		writeJSON(w, 400, map[string]string{"error": "非法状态报告"})
		return
	}
	ctx := r.Context()
	tx, err := p.controlTx(ctx, host)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	respond := func(code int, body any) {
		if err := tx.Commit(); err != nil {
			p.failure(w, err)
			return
		}
		writeJSON(w, code, body)
	}
	query := "SELECT " + taskFields + " FROM upgrades WHERE id=? AND host_id=?"
	if p.analytics != nil {
		query += " FOR UPDATE"
	}
	var u upgrade
	err = u.scan(tx.QueryRowContext(ctx, p.bind(query), r.PathValue("id"), host))
	if errors.Is(err, sql.ErrNoRows) {
		respond(404, map[string]string{"error": "任务不存在"})
		return
	}
	if err != nil {
		p.failure(w, err)
		return
	}
	modern := u.ExpiresAt != "" || u.claim != ""
	if modern && (u.claim == "" || input.Claim != u.claim || input.Revision != updater.StateVersion(input.Status)) {
		respond(409, map[string]string{"error": "领取标识或状态版本不匹配"})
		return
	}
	if u.Status == "expired" && (input.Status == "failed" || input.Status == "rolled_back") {
		respond(200, map[string]any{"ok": true, "status": "expired"})
		return
	}
	if u.Status != input.Status {
		if (modern && !updater.CanAdvance(u.Status, input.Status)) || (!modern && u.StateVersion >= updater.StateVersion(input.Status)) {
			respond(409, map[string]any{"error": "任务状态冲突", "status": u.Status, "state_version": u.StateVersion})
			return
		}
		if modern && input.Status == "switching" {
			var at, meta string
			if err = tx.QueryRowContext(ctx, p.bind("SELECT last_seen,metadata FROM hosts WHERE host_id=?"), host).Scan(&at, &meta); err != nil {
				p.failure(w, err)
				return
			}
			now := time.Now().UTC().Format(taskTime)
			if !hostOnline(at, meta) || now < u.NotBefore || u.ExpiresAt != "" && now >= u.ExpiresAt {
				respond(409, map[string]string{"error": "主机离线或不在维护窗口内"})
				return
			}
		}
		if modern && input.Status == "confirmed" {
			var seen, raw string
			if err = tx.QueryRowContext(ctx, p.bind("SELECT last_seen,metadata FROM hosts WHERE host_id=?"), host).Scan(&seen, &raw); err != nil {
				p.failure(w, err)
				return
			}
			health := assessHeartbeat(u.Version, seen, raw, time.Now())
			if !health.Ready || health.Invocation != input.Invocation {
				respond(409, map[string]string{"error": "实例心跳未确认"})
				return
			}
		}
		if err = p.advance(ctx, tx, &u, input.Status, input.Message, host); err != nil {
			p.failure(w, err)
			return
		}
	}
	respond(200, map[string]any{"ok": true, "status": u.Status, "state_version": u.StateVersion})
}
