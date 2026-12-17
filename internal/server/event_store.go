package server

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"time"
)

var errReceiptCapacity = errors.New("去重记录达到试用容量上限，需扩容或迁移存储")

func (p *Platform) storeEvents(ctx context.Context, host string, events []eventInput) error {
	if p.analytics != nil {
		return p.insertExternal(ctx, host, events)
	}
	tx, err := p.db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	now := time.Now().UTC().Format(time.RFC3339Nano)
	for _, e := range events {
		// 幂等重试按 host/id 唯一；不同主机不能相互覆盖。
		result, insertErr := tx.ExecContext(ctx, `INSERT OR IGNORE INTO receipts VALUES(?,?,?)`, host, e.ID, now)
		if insertErr != nil {
			return insertErr
		}
		inserted, _ := result.RowsAffected()
		if inserted == 0 {
			continue
		}
		if _, err = tx.ExecContext(ctx, `INSERT OR IGNORE INTO events(id,host_id,kind,received_at,payload) VALUES(?,?,?,?,?)`, e.ID, host, e.Kind, now, string(e.Payload)); err != nil {
			return err
		}
	}
	var receipts int64
	if err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM receipts`).Scan(&receipts); err != nil {
		return err
	}
	if receipts > 2000000 {
		return errReceiptCapacity
	}
	_, err = tx.ExecContext(ctx, `DELETE FROM events WHERE seq <= (SELECT seq FROM events ORDER BY seq DESC LIMIT 1 OFFSET ?)`, p.opts.MaxEvents)
	if err != nil {
		return err
	}
	if err = tx.Commit(); err != nil {
		return err
	}
	return nil
}

func (p *Platform) queryEvents(ctx context.Context, bounds [2]time.Time, filters, ports map[string]string, before int64, q string, limit int) ([]map[string]any, string, error) {
	query := `SELECT seq,id,host_id,kind,received_at,payload FROM events WHERE 1=1`
	args := []any{}
	// 历史时间戳的小数秒位数不固定，转成固定宽度 UTC 后再比较。
	const utcLayout = "2006-01-02T15:04:05.000000000Z"
	const normalizedTime = "(substr(received_at,1,19) || '.' || substr(substr(received_at,21,length(received_at)-21) || '000000000',1,9) || 'Z')"
	db, timeColumn := p.db, normalizedTime
	if p.analytics != nil {
		db, timeColumn = p.analytics, "received_at"
		query = "SELECT seq,id,host_id,kind,received_at,payload FROM " + p.liveEvents()
	}
	for index, operator := range []string{">=", "<"} {
		if !bounds[index].IsZero() {
			query += " AND " + timeColumn + operator
			if p.analytics != nil {
				query += "parseDateTime64BestEffort(?, 9, 'UTC')"
			} else {
				query += "?"
			}
			args = append(args, bounds[index].UTC().Format(utcLayout))
		}
	}
	for _, field := range []string{"host_id", "kind"} {
		if value := filters[field]; value != "" {
			query += " AND " + field + "=?"
			args = append(args, value)
		}
	}
	// 端点以冒号和完整端口结尾，IPv4 和带方括号的 IPv6 使用同一规则。
	for _, side := range []string{"local", "remote"} {
		if suffix := ports[side]; suffix != "" {
			outbound, inbound := "source", "destination"
			if side == "remote" {
				outbound, inbound = inbound, outbound
			}
			field := "CASE WHEN kind = 'udp_flow' THEN CASE json_type(payload, '$.outgoing') WHEN 'true' THEN json_extract(payload, '$." + outbound + "') WHEN 'false' THEN json_extract(payload, '$." + inbound + "') END ELSE json_extract(payload, '$." + side + "') END"
			if p.analytics != nil {
				field = "CASE WHEN kind = 'udp_flow' THEN CASE JSONExtractRaw(payload, 'outgoing') WHEN 'true' THEN JSONExtractString(payload, '" + outbound + "') WHEN 'false' THEN JSONExtractString(payload, '" + inbound + "') ELSE '' END ELSE JSONExtractString(payload, '" + side + "') END"
				query += " AND endsWith(" + field + ", ?)"
				args = append(args, suffix)
			} else {
				query += " AND substr(" + field + ", ?) = ?"
				args = append(args, -len(suffix), suffix)
			}
		}
	}
	if outcome := filters["tcp_outcome"]; outcome != "" {
		if p.analytics != nil {
			query += " AND JSONExtractString(payload, 'outcome') = ?"
		} else {
			query += " AND json_extract(payload, '$.outcome') = ?"
		}
		args = append(args, outcome)
	}
	if state := filters["state"]; state != "" {
		if p.analytics != nil {
			query += " AND JSONExtractString(payload, 'state') = ?"
		} else {
			query += " AND json_extract(payload, '$.state') = ?"
		}
		args = append(args, state)
	}
	initiator := "COALESCE(json_type(payload, '$.initiator'), '') = 'object'"
	receiver := "COALESCE(json_type(payload, '$.receiver'), '') = 'object'"
	if p.analytics != nil {
		initiator = "startsWith(JSONExtractRaw(payload, 'initiator'), '{')"
		receiver = "startsWith(JSONExtractRaw(payload, 'receiver'), '{')"
	}
	query += map[string]string{
		"out":     " AND (" + initiator + ")",
		"in":      " AND NOT (" + initiator + ") AND (" + receiver + ")",
		"unknown": " AND NOT (" + initiator + ") AND NOT (" + receiver + ")",
	}[filters["direction"]]
	if direction := filters["udp_direction"]; direction != "" {
		value := "true"
		if direction == "in" {
			value = "false"
		}
		if p.analytics != nil {
			query += " AND JSONExtractRaw(payload, 'outgoing') = ?"
		} else {
			query += " AND json_type(payload, '$.outgoing') = ?"
		}
		args = append(args, value)
	}
	if key := filters["process_key"]; key != "" {
		if p.analytics != nil {
			query += " AND (JSONExtractString(payload,'initiator','process_key') = ? OR JSONExtractString(payload,'receiver','process_key') = ? OR JSONExtractString(payload,'process_key') = ?"
		} else {
			query += " AND (json_extract(payload,'$.initiator.process_key') = ? OR json_extract(payload,'$.receiver.process_key') = ? OR json_extract(payload,'$.process_key') = ?"
		}
		for _, field := range []string{"owners", "owner_candidates"} {
			if p.analytics != nil {
				query += " OR arrayExists(owner -> JSONExtractString(owner, 'process_key') = ?, JSONExtractArrayRaw(payload, '" + field + "'))"
			} else {
				query += " OR EXISTS (SELECT 1 FROM json_each(payload, '$." + field + "') AS owner WHERE owner.type = 'object' AND json_extract(owner.value, '$.process_key') = ?)"
			}
		}
		query += ")"
		args = append(args, key, key, key, key, key)
	}
	if process := filters["process"]; process != "" {
		if p.analytics != nil {
			query += " AND (JSONExtractString(payload,'initiator','comm') = ? OR JSONExtractString(payload,'receiver','comm') = ? OR JSONExtractRaw(payload,'initiator','pid') = ? OR JSONExtractRaw(payload,'receiver','pid') = ?)"
		} else {
			query += " AND (json_extract(payload,'$.initiator.comm') = ? OR json_extract(payload,'$.receiver.comm') = ? OR CAST(json_extract(payload,'$.initiator.pid') AS TEXT) = ? OR CAST(json_extract(payload,'$.receiver.pid') AS TEXT) = ?)"
		}
		args = append(args, process, process, process, process)
	}
	if before > 0 {
		query += " AND seq<?"
		args = append(args, before)
	}
	if domain := filters["dns_domain"]; domain != "" {
		if p.analytics != nil {
			query += " AND arrayExists(question -> lower(replaceRegexpOne(JSONExtractString(question, 'name'), '[.]$', '')) = ?, JSONExtractArrayRaw(payload, 'questions'))"
		} else {
			query += " AND EXISTS (SELECT 1 FROM json_each(payload, '$.questions') AS question WHERE lower(rtrim(json_extract(question.value, '$.name'), '.')) = ?)"
		}
		args = append(args, domain)
	}
	if phase := filters["dns_phase"]; phase != "" {
		expected := "false"
		if phase == "response" {
			expected = "true"
		}
		if p.analytics != nil {
			query += " AND JSONExtractRaw(payload, 'response') = ?"
		} else {
			query += " AND json_type(payload, '$.response') = ?"
		}
		args = append(args, expected)
	}
	if q != "" {
		if p.analytics != nil {
			query += " AND position(payload,?)>0"
		} else {
			query += " AND instr(payload,?)>0"
		}
		args = append(args, q)
	}
	query += " ORDER BY seq DESC LIMIT ?"
	args = append(args, limit+1)
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, "", err
	}
	defer rows.Close()
	items := []map[string]any{}
	next := ""
	var last int64
	for rows.Next() {
		var seq int64
		var id, host, kind, at, payload string
		var timestamp time.Time
		var scanTime any = &at
		if p.analytics != nil {
			scanTime = &timestamp
		}
		if err := rows.Scan(&seq, &id, &host, &kind, scanTime, &payload); err != nil {
			return nil, "", err
		}
		if p.analytics != nil {
			at = timestamp.UTC().Format(time.RFC3339Nano)
		}
		if len(items) == limit {
			next = strconv.FormatInt(last, 10)
			break
		}
		last = seq
		items = append(items, map[string]any{"id": id, "host_id": host, "kind": kind, "received_at": at, "payload": json.RawMessage(payload)})
	}
	if err = rows.Err(); err != nil {
		return nil, "", err
	}
	return items, next, nil
}
