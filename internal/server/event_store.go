package server

import (
	"context"
	"encoding/json"
	"errors"
	"strconv"
	"strings"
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
				switch filters["kind"] {
				case "connection_summary", "tcp_state", "tcp_snapshot", "udp_snapshot":
					field = "JSONExtractString(payload, '" + side + "')"
				case "http_request", "http_response", "dns_packet":
					field = "JSONExtractString(payload, '" + outbound + "')"
				}
				query += " AND endsWith(" + field + ", ?)"
				args = append(args, suffix)
			} else {
				switch filters["kind"] {
				case "http_request", "http_response", "dns_packet":
					field = "json_extract(payload, '$." + outbound + "')"
				}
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
	if id := filters["request_id"]; id != "" {
		query += " AND kind IN ('http_request','http_response')"
		if p.analytics != nil {
			query += " AND JSONExtractString(payload,'request_id')=?"
		} else {
			query += " AND json_extract(payload,'$.request_id')=?"
		}
		args = append(args, id)
	}
	if status := filters["http_status"]; status != "" {
		if p.analytics != nil {
			query += " AND kind='http_response' AND JSONExtractInt(payload, 'status') = ?"
		} else {
			query += " AND kind='http_response' AND CAST(json_extract(payload, '$.status') AS INTEGER) = ?"
		}
		code, err := strconv.Atoi(status)
		if err != nil {
			return nil, "", err
		}
		args = append(args, int64(code))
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
	if family := filters["family_key"]; family != "" {
		query += " AND kind IN ('exec','process_snapshot','process_exit')"
		if p.analytics != nil {
			query += " AND (JSONExtractString(payload,'process_key')=? OR JSONExtractString(payload,'parent_key')=?)"
		} else {
			query += " AND (json_extract(payload,'$.process_key')=? OR json_extract(payload,'$.parent_key')=?)"
		}
		args = append(args, family, family)
	}
	if clause, values := processCondition(p.analytics != nil, filters["process_key"], filters["process"]); clause != "" {
		query += " AND " + clause
		args = append(args, values...)
	}
	if before > 0 {
		query += " AND seq<?"
		args = append(args, before)
	}
	if domain := filters["dns_domain"]; domain != "" {
		if filters["kind"] == "connection_summary" && filters["dns_match"] == "contains" {
			args = append(args, domain)
			if p.analytics != nil {
				query += " AND (position(JSONExtractString(payload, 'http_host'), ?) > 0 OR arrayExists(candidate -> position(JSONExtractString(candidate, 'domain'), ?) > 0, JSONExtractArrayRaw(payload, 'dns_candidates')))"
			} else {
				query += " AND (instr(json_extract(payload, '$.http_host'), ?) > 0 OR EXISTS (SELECT 1 FROM json_each(payload, '$.dns_candidates') AS candidate WHERE CASE WHEN candidate.type = 'object' THEN instr(json_extract(candidate.value, '$.domain'), ?) > 0 ELSE 0 END))"
			}
		} else if filters["kind"] == "connection_summary" {
			if p.analytics != nil {
				query += " AND arrayExists(candidate -> JSONExtractString(candidate, 'domain') = ?, JSONExtractArrayRaw(payload, 'dns_candidates'))"
			} else {
				query += " AND EXISTS (SELECT 1 FROM json_each(payload, '$.dns_candidates') AS candidate WHERE CASE WHEN candidate.type = 'object' THEN json_extract(candidate.value, '$.domain') = ? ELSE 0 END)"
			}
		} else if p.analytics != nil {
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

// 组合条件必须由同一参与进程满足，包括共享 socket 的各个持有者。
func processCondition(clickhouse bool, key, process string) (string, []any) {
	if key == "" && process == "" {
		return "", nil
	}
	var args []any
	match := func(source, path string) string {
		// source 和 path 仅来自下方固定字段，筛选值全部绑定参数。
		field := func(name string) string {
			if clickhouse {
				fn := "JSONExtractString"
				if name == "pid" {
					fn = "JSONExtractRaw"
				}
				return fn + "(" + source + ", " + path + "'" + name + "')"
			}
			expr := "json_extract(" + source + ", '$." + path + name + "')"
			if name == "pid" {
				return "CAST(" + expr + " AS TEXT)"
			}
			return expr
		}
		var parts []string
		if key != "" {
			parts = append(parts, field("process_key")+" = ?")
			args = append(args, key)
		}
		if process != "" {
			parts = append(parts, "("+field("comm")+" = ? OR "+field("pid")+" = ?)")
			args = append(args, process, process)
		}
		return "(" + strings.Join(parts, " AND ") + ")"
	}
	options := []string{match("payload", "")}
	for _, role := range []string{"initiator", "receiver"} {
		path := role + "."
		if clickhouse {
			path = "'" + role + "', "
		}
		options = append(options, match("payload", path))
	}
	for _, field := range []string{"owners", "owner_candidates", "sender_candidates"} {
		if clickhouse {
			options = append(options, "arrayExists(owner -> "+match("owner", "")+", JSONExtractArrayRaw(payload, '"+field+"'))")
		} else {
			options = append(options, "EXISTS (SELECT 1 FROM json_each(payload, '$."+field+"') AS owner WHERE CASE WHEN owner.type = 'object' THEN "+match("owner.value", "")+" ELSE 0 END)")
		}
	}
	return "(" + strings.Join(options, " OR ") + ")", args
}
