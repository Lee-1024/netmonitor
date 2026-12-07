package server

import (
	"encoding/json"
	"net/http"
	"strconv"
	"time"
)

type eventInput struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

func (p *Platform) ingest(w http.ResponseWriter, r *http.Request) {
	host, _ := p.authorized(r)
	var batch struct {
		Events []eventInput `json:"events"`
	}
	if err := readJSON(w, r, &batch); err != nil || len(batch.Events) == 0 || len(batch.Events) > 100 {
		writeJSON(w, 400, map[string]string{"error": "事件批次应为 1–100 条"})
		return
	}
	for _, e := range batch.Events {
		if len(e.ID) == 0 || len(e.ID) > 128 || len(e.Kind) == 0 || len(e.Kind) > 64 || len(e.Payload) > 256*1024 || !json.Valid(e.Payload) {
			writeJSON(w, 400, map[string]string{"error": "事件字段或大小非法"})
			return
		}
	}
	tx, err := p.db.BeginTx(r.Context(), nil)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, e := range batch.Events {
		// 幂等重试按 host/id 唯一；不同主机不能相互覆盖。
		result, insertErr := tx.ExecContext(r.Context(), `INSERT OR IGNORE INTO receipts VALUES(?,?,?)`, host, e.ID, now)
		if insertErr != nil {
			p.failure(w, insertErr)
			return
		}
		inserted, _ := result.RowsAffected()
		if inserted == 0 {
			continue
		}
		if _, err = tx.ExecContext(r.Context(), `INSERT OR IGNORE INTO events(id,host_id,kind,received_at,payload) VALUES(?,?,?,?,?)`, e.ID, host, e.Kind, now, string(e.Payload)); err != nil {
			p.failure(w, err)
			return
		}
	}
	var receipts int64
	if err = tx.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM receipts`).Scan(&receipts); err != nil {
		p.failure(w, err)
		return
	}
	if receipts > 2000000 {
		writeJSON(w, 507, map[string]string{"error": "去重记录达到试用容量上限，需扩容或迁移存储"})
		return
	}
	_, err = tx.ExecContext(r.Context(), `DELETE FROM events WHERE seq <= (SELECT seq FROM events ORDER BY seq DESC LIMIT 1 OFFSET ?)`, p.opts.MaxEvents)
	if err != nil {
		p.failure(w, err)
		return
	}
	if err = tx.Commit(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]int{"accepted": len(batch.Events)})
}

// events 使用参数化查询和 seq 游标；当前 q 仅在受限窗口扫描，避免无限请求。
func (p *Platform) events(w http.ResponseWriter, r *http.Request) {
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			writeJSON(w, 400, map[string]string{"error": "limit 范围为 1–500"})
			return
		}
		limit = n
	}
	query := `SELECT seq,id,host_id,kind,received_at,payload FROM events WHERE 1=1`
	args := []any{}
	for _, field := range []string{"host_id", "kind"} {
		if value := r.URL.Query().Get(field); value != "" {
			query += " AND " + field + "=?"
			args = append(args, value)
		}
	}
	if raw := r.URL.Query().Get("before"); raw != "" {
		seq, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seq <= 0 {
			writeJSON(w, 400, map[string]string{"error": "非法分页游标"})
			return
		}
		query += " AND seq<?"
		args = append(args, seq)
	}
	q := r.URL.Query().Get("q")
	if len(q) > 200 {
		writeJSON(w, 400, map[string]string{"error": "搜索条件过长"})
		return
	}
	if q != "" {
		query += " AND instr(payload,?)>0"
		args = append(args, q)
	}
	query += " ORDER BY seq DESC LIMIT ?"
	args = append(args, limit+1)
	rows, err := p.db.QueryContext(r.Context(), query, args...)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	next := ""
	var last int64
	for rows.Next() {
		var seq int64
		var id, host, kind, at, payload string
		if err := rows.Scan(&seq, &id, &host, &kind, &at, &payload); err != nil {
			p.failure(w, err)
			return
		}
		if len(items) == limit {
			next = strconv.FormatInt(last, 10)
			break
		}
		last = seq
		items = append(items, map[string]any{"id": id, "host_id": host, "kind": kind, "received_at": at, "payload": json.RawMessage(payload)})
	}
	if err = rows.Err(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items, "next_cursor": next})
}
func (p *Platform) hosts(w http.ResponseWriter, r *http.Request) {
	rows, err := p.db.QueryContext(r.Context(), `SELECT host_id,last_seen,metadata FROM hosts ORDER BY host_id`)
	if err != nil {
		p.failure(w, err)
		return
	}
	defer rows.Close()
	items := []map[string]any{}
	for rows.Next() {
		var host, at, raw string
		if err = rows.Scan(&host, &at, &raw); err != nil {
			p.failure(w, err)
			return
		}
		m := map[string]any{}
		_ = json.Unmarshal([]byte(raw), &m)
		m["host_id"] = host
		m["last_seen"] = at
		parsed, _ := time.Parse(time.RFC3339Nano, at)
		m["online"] = time.Since(parsed) < 90*time.Second
		items = append(items, m)
	}
	if err = rows.Err(); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"items": items})
}
func (p *Platform) stats(w http.ResponseWriter, r *http.Request) {
	var hosts, events int64
	var last string
	if err := p.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM hosts`).Scan(&hosts); err != nil {
		p.failure(w, err)
		return
	}
	if err := p.db.QueryRowContext(r.Context(), `SELECT COUNT(*),COALESCE(MAX(received_at),'') FROM events`).Scan(&events, &last); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"hosts": hosts, "events": events, "last_event_at": last, "retention_events": p.opts.MaxEvents, "storage": "sqlite_preview"})
}
