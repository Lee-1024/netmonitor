package server

import (
	"context"
	"database/sql"
	"net/http"
	"strconv"
	"time"
)

type trendCount struct {
	Key   string `json:"key"`
	Count uint64 `json:"count"`
}

type communicationPair struct {
	Host   string `json:"host_id"`
	Local  string `json:"local"`
	Remote string `json:"remote"`
	Count  uint64 `json:"count"`
}

type connectionTrendData struct {
	Services    []serviceTrend      `json:"services"`
	Hours       []trendCount        `json:"hours"`
	Peers       []trendCount        `json:"peers"`
	Pairs       []communicationPair `json:"pairs"`
	WindowHours int                 `json:"window_hours"`
}

type serviceTrend struct {
	Host      string `json:"host_id"`
	Direction string `json:"direction"`
	Process   string `json:"process"`
	Endpoint  string `json:"endpoint"`
	Count     uint64 `json:"count"`
}

func (p *Platform) connectionTrends(w http.ResponseWriter, r *http.Request) {
	window := 24
	if raw := r.URL.Query().Get("window_hours"); raw != "" {
		hours, err := strconv.Atoi(raw)
		if err != nil || (hours != 1 && hours != 6 && hours != 24) {
			writeJSON(w, 400, map[string]string{"error": "时间范围仅支持 1、6 或 24 小时"})
			return
		}
		window = hours
	}
	now := time.Now().UTC()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	data, err := p.queryConnectionTrends(ctx, r.URL.Query().Get("host_id"), now, time.Duration(window)*time.Hour)
	if err != nil {
		p.failure(w, err)
		return
	}
	data.WindowHours = window
	writeJSON(w, 200, data)
}

func (p *Platform) queryConnectionTrends(ctx context.Context, host string, now time.Time, window time.Duration) (connectionTrendData, error) {
	var result connectionTrendData
	db := p.db
	source := "events WHERE kind='connection_summary'"
	hour := "substr(received_at,1,13) || ':00:00Z'"
	peer := "json_extract(payload,'$.remote')"
	local := "json_extract(payload,'$.local')"
	timestamp := "(substr(received_at,1,19) || '.' || substr(substr(received_at,21,length(received_at)-21) || '000000000',1,9) || 'Z')"
	bound := "?"
	if p.analytics != nil {
		db = p.analytics
		source = p.liveEvents() + " AND kind='connection_summary'"
		hour = "formatDateTime(received_at, '%Y-%m-%dT%H:00:00Z', 'UTC')"
		peer = "JSONExtractString(payload,'remote')"
		local = "JSONExtractString(payload,'local')"
		timestamp = "received_at"
		bound = "parseDateTime64BestEffort(?, 9, 'UTC')"
	}
	const layout = "2006-01-02T15:04:05.000000000Z"
	args := []any{now.Add(-window).UTC().Format(layout), now.UTC().Format(layout)}
	source += " AND " + timestamp + " >= " + bound + " AND " + timestamp + " < " + bound
	if host != "" {
		source += " AND host_id = ?"
		args = append(args, host)
	}
	hours, err := readTrendCounts(ctx, db, "SELECT "+hour+" AS bucket, count(*) AS total FROM "+source+" GROUP BY bucket ORDER BY bucket", args)
	if err != nil {
		return result, err
	}
	peers, err := readTrendCounts(ctx, db, "SELECT "+peer+" AS endpoint, count(*) AS total FROM "+source+" AND "+peer+" <> '' GROUP BY endpoint ORDER BY total DESC, endpoint LIMIT 10", args)
	if err != nil {
		return result, err
	}
	// 按主机分组，避免将不同主机上的回环端点合并。
	result.Services, err = p.serviceTrends(ctx, db, source, local, peer, args)
	if err != nil {
		return result, err
	}
	rows, err := db.QueryContext(ctx, "SELECT host_id, "+local+" AS local_endpoint, "+peer+" AS remote_endpoint, count(*) AS total FROM "+source+
		" AND "+local+" <> '' AND "+peer+" <> '' GROUP BY host_id, local_endpoint, remote_endpoint"+
		" ORDER BY total DESC, host_id, local_endpoint, remote_endpoint LIMIT 20", args...)
	if err != nil {
		return result, err
	}
	defer rows.Close()
	result.Hours, result.Peers = hours, peers
	result.Pairs = []communicationPair{}
	for rows.Next() {
		var pair communicationPair
		if err := rows.Scan(&pair.Host, &pair.Local, &pair.Remote, &pair.Count); err != nil {
			return result, err
		}
		result.Pairs = append(result.Pairs, pair)
	}
	return result, rows.Err()
}

// 只按已观测的进程角色选择服务端地址，忽略客户端临时端口。
func (p *Platform) serviceTrends(ctx context.Context, db *sql.DB, source, local, peer string, args []any) ([]serviceTrend, error) {
	initiator := "coalesce(json_extract(payload,'$.initiator.comm'),'')"
	receiver := "coalesce(json_extract(payload,'$.receiver.comm'),'')"
	if p.analytics != nil {
		initiator = "JSONExtractString(payload,'initiator','comm')"
		receiver = "JSONExtractString(payload,'receiver','comm')"
	}
	query := "SELECT host_id, CASE WHEN " + initiator + " <> '' THEN 'out' ELSE 'in' END AS flow_direction," +
		" CASE WHEN " + initiator + " <> '' THEN " + initiator + " ELSE " + receiver + " END AS process_name," +
		" CASE WHEN " + initiator + " <> '' THEN " + peer + " ELSE " + local + " END AS service_endpoint," +
		" count(*) AS total FROM " + source +
		" AND ((" + initiator + " <> '' AND " + receiver + " = '' AND " + peer + " <> '') OR (" +
		receiver + " <> '' AND " + initiator + " = '' AND " + local + " <> ''))" +
		" GROUP BY host_id, flow_direction, process_name, service_endpoint" +
		" ORDER BY total DESC, host_id, flow_direction, process_name, service_endpoint LIMIT 20"
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []serviceTrend{}
	for rows.Next() {
		var entry serviceTrend
		if err := rows.Scan(&entry.Host, &entry.Direction, &entry.Process, &entry.Endpoint, &entry.Count); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}

func readTrendCounts(ctx context.Context, db *sql.DB, query string, args []any) ([]trendCount, error) {
	rows, err := db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	result := []trendCount{}
	for rows.Next() {
		var entry trendCount
		if err := rows.Scan(&entry.Key, &entry.Count); err != nil {
			return nil, err
		}
		result = append(result, entry)
	}
	return result, rows.Err()
}
