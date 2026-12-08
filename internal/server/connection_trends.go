package server

import (
	"context"
	"database/sql"
	"net/http"
	"time"
)

type trendCount struct {
	Key   string `json:"key"`
	Count uint64 `json:"count"`
}

func (p *Platform) connectionTrends(w http.ResponseWriter, r *http.Request) {
	now := time.Now().UTC()
	ctx, cancel := context.WithTimeout(r.Context(), 10*time.Second)
	defer cancel()
	hours, peers, err := p.queryConnectionTrends(ctx, r.URL.Query().Get("host_id"), now)
	if err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"hours": hours, "peers": peers})
}

func (p *Platform) queryConnectionTrends(ctx context.Context, host string, now time.Time) ([]trendCount, []trendCount, error) {
	db := p.db
	source := "events WHERE kind='connection_summary'"
	hour := "substr(received_at,1,13) || ':00:00Z'"
	peer := "json_extract(payload,'$.remote')"
	timestamp := "(substr(received_at,1,19) || '.' || substr(substr(received_at,21,length(received_at)-21) || '000000000',1,9) || 'Z')"
	bound := "?"
	if p.analytics != nil {
		db = p.analytics
		source = p.liveEvents() + " AND kind='connection_summary'"
		hour = "formatDateTime(received_at, '%Y-%m-%dT%H:00:00Z', 'UTC')"
		peer = "JSONExtractString(payload,'remote')"
		timestamp = "received_at"
		bound = "parseDateTime64BestEffort(?, 9, 'UTC')"
	}
	const layout = "2006-01-02T15:04:05.000000000Z"
	args := []any{now.Add(-24 * time.Hour).Format(layout), now.Format(layout)}
	source += " AND " + timestamp + " >= " + bound + " AND " + timestamp + " < " + bound
	if host != "" {
		source += " AND host_id = ?"
		args = append(args, host)
	}
	hours, err := readTrendCounts(ctx, db, "SELECT "+hour+" AS bucket, count(*) AS total FROM "+source+" GROUP BY bucket ORDER BY bucket", args)
	if err != nil {
		return nil, nil, err
	}
	peers, err := readTrendCounts(ctx, db, "SELECT "+peer+" AS endpoint, count(*) AS total FROM "+source+" AND "+peer+" <> '' GROUP BY endpoint ORDER BY total DESC, endpoint LIMIT 10", args)
	return hours, peers, err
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
