package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"netmonitor/api/v1"
	"strconv"
	"strings"
	"time"
)

type eventInput struct {
	ID      string          `json:"id"`
	Kind    string          `json:"kind"`
	Payload json.RawMessage `json:"payload"`
}

func (p *Platform) ingest(w http.ResponseWriter, r *http.Request) {
	select {
	case p.ingestSlots <- struct{}{}:
		defer func() { <-p.ingestSlots }()
	default:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "事件入库繁忙，请稍后重试"})
		return
	}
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
	if err := p.storeEvents(r.Context(), host, batch.Events); err != nil {
		if errors.Is(err, errReceiptCapacity) {
			writeJSON(w, 507, map[string]string{"error": err.Error()})
			return
		}
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, &v1.BatchAck{Accepted: int32(len(batch.Events))})
}

// events 使用参数化查询和 seq 游标；当前 q 仅在受限窗口扫描，避免无限请求。
func (p *Platform) events(w http.ResponseWriter, r *http.Request) {
	params, err := url.ParseQuery(r.URL.RawQuery)
	if err != nil {
		writeJSON(w, 400, map[string]string{"error": "查询编码无效"})
		return
	}
	for name, values := range params {
		switch name {
		case "host_id", "kind", "state", "q", "limit", "before", "from", "to", "request_id", "http_status", "local_port", "remote_port", "dns_domain", "dns_phase", "dns_match", "direction", "process", "tcp_outcome", "process_key", "family_key", "udp_direction", "export":
		default:
			writeJSON(w, 400, map[string]string{"error": "未知筛选参数"})
			return
		}
		if len(values) != 1 {
			writeJSON(w, 400, map[string]string{"error": "筛选参数重复"})
			return
		}
	}
	if params.Has("export") && params.Get("export") != "json" {
		writeJSON(w, 400, map[string]string{"error": "仅支持 JSON 导出"})
		return
	}
	limit := 100
	if raw := r.URL.Query().Get("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 500 {
			writeJSON(w, 400, map[string]string{"error": "limit 范围为 1–500"})
			return
		}
		limit = n
	}
	var bounds [2]time.Time
	for index, name := range []string{"from", "to"} {
		if value := r.URL.Query().Get(name); value != "" {
			parsed, err := time.Parse(time.RFC3339, value)
			if err != nil {
				writeJSON(w, 400, map[string]string{"error": "时间范围须使用 RFC3339"})
				return
			}
			bounds[index] = parsed
		}
	}
	if !bounds[0].IsZero() && !bounds[1].IsZero() && !bounds[0].Before(bounds[1]) {
		writeJSON(w, 400, map[string]string{"error": "结束时间必须晚于开始时间"})
		return
	}
	// 普通页面查询默认只读取最近 24 小时，避免无筛选请求扫描整个月的事件。
	if bounds[0].IsZero() && bounds[1].IsZero() {
		bounds[1] = time.Now().UTC()
		bounds[0] = bounds[1].Add(-24 * time.Hour)
	}
	if bounds[0].IsZero() {
		bounds[0] = bounds[1].Add(-24 * time.Hour)
	}
	if bounds[1].IsZero() {
		bounds[1] = time.Now().UTC()
	}
	if !bounds[0].Before(bounds[1]) || bounds[1].Sub(bounds[0]) > 31*24*time.Hour {
		writeJSON(w, 400, map[string]string{"error": "查询区间须大于零且不超过 31 天"})
		return
	}
	var before int64
	if raw := r.URL.Query().Get("before"); raw != "" {
		seq, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || seq <= 0 {
			writeJSON(w, 400, map[string]string{"error": "非法分页游标"})
			return
		}
		before = seq
	}
	q := r.URL.Query().Get("q")
	if len(q) > 200 {
		writeJSON(w, 400, map[string]string{"error": "搜索条件过长"})
		return
	}
	requestID := strings.ToLower(strings.TrimSpace(r.URL.Query().Get("request_id")))
	if requestID != "" && (len(requestID) != 32 || strings.Trim(requestID, "0123456789abcdef") != "") {
		writeJSON(w, 400, map[string]string{"error": "HTTP 请求 ID 须为 32 位十六进制字符"})
		return
	}
	httpStatus := strings.TrimSpace(r.URL.Query().Get("http_status"))
	if httpStatus != "" {
		code, err := strconv.Atoi(httpStatus)
		if err != nil || code < 100 || code > 599 {
			writeJSON(w, 400, map[string]string{"error": "HTTP 状态码无效"})
			return
		}
	}
	if q != "" && !bounds[0].IsZero() && bounds[1].Sub(bounds[0]) > 24*time.Hour {
		writeJSON(w, 400, map[string]string{"error": "关键词搜索时间范围最多 24 小时，请先缩小时间范围"})
		return
	}
	ports := map[string]string{}
	for _, side := range []string{"local", "remote"} {
		if raw := r.URL.Query().Get(side + "_port"); raw != "" {
			port, err := strconv.Atoi(raw)
			if err != nil || port < 1 || port > 65535 {
				writeJSON(w, 400, map[string]string{"error": "端口须为 1–65535 的整数"})
				return
			}
			ports[side] = ":" + strconv.Itoa(port)
		}
	}
	domain := strings.ToLower(strings.TrimSuffix(strings.TrimSpace(params.Get("dns_domain")), "."))
	dnsPhase := params.Get("dns_phase")
	kind := params.Get("kind")
	match := params.Get("dns_match")
	if match != "" && (match != "contains" || kind != "connection_summary") {
		writeJSON(w, 400, map[string]string{"error": "域名包含匹配仅支持连接摘要"})
		return
	}
	if len(domain) > 253 || (dnsPhase != "" && dnsPhase != "query" && dnsPhase != "response") {
		writeJSON(w, 400, map[string]string{"error": "DNS 域名或报文类型无效"})
		return
	}
	if dnsPhase != "" || (domain != "" && kind != "connection_summary") {
		if kind != "" && kind != "dns_packet" {
			writeJSON(w, 400, map[string]string{"error": "域名筛选仅支持 DNS 报文和连接摘要，报文类型仅支持 DNS 报文"})
			return
		}
		kind = "dns_packet"
	}
	direction, process := params.Get("direction"), strings.TrimSpace(params.Get("process"))
	outcome := params.Get("tcp_outcome")
	if outcome != "" {
		if (outcome != "established_observed" && outcome != "establishment_not_observed") ||
			(kind != "" && kind != "connection_summary") {
			writeJSON(w, 400, map[string]string{"error": "TCP 建立状态筛选无效"})
			return
		}
		kind = "connection_summary"
	}
	family := strings.ToLower(params.Get("family_key"))
	if family != "" && (params.Get("host_id") == "" || len(family) != 64 || strings.Trim(family, "0123456789abcdef") != "") {
		writeJSON(w, 400, map[string]string{"error": "进程关系需要主机和完整身份键"})
		return
	}
	processKey := strings.ToLower(strings.TrimSpace(params.Get("process_key")))
	if processKey != "" && (len(processKey) != 64 || strings.Trim(processKey, "0123456789abcdef") != "") {
		writeJSON(w, 400, map[string]string{"error": "进程标识须为 64 位十六进制字符串"})
		return
	}
	udpDirection := params.Get("udp_direction")
	if udpDirection != "" {
		if (udpDirection != "in" && udpDirection != "out") || (kind != "" && kind != "udp_flow") {
			writeJSON(w, 400, map[string]string{"error": "UDP 方向筛选无效"})
			return
		}
		kind = "udp_flow"
	}
	if len(process) > 64 || (direction != "" && direction != "in" && direction != "out" && direction != "unknown") {
		writeJSON(w, 400, map[string]string{"error": "进程或方向筛选无效"})
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	items, next, err := p.queryEvents(ctx, bounds, map[string]string{
		"host_id": params.Get("host_id"), "kind": kind, "state": params.Get("state"),
		"dns_domain": domain, "dns_match": match, "dns_phase": dnsPhase,
		"direction": direction, "process": process,
		"tcp_outcome": outcome,
		"process_key": processKey, "family_key": family,
		"http_status":   httpStatus,
		"request_id":    requestID,
		"udp_direction": udpDirection,
	}, ports, before, q, limit)
	if err != nil {
		p.failure(w, err)
		return
	}
	if params.Has("export") {
		actor := "admin_token"
		if p.opts.Accounts {
			actor = p.sessionUser(r)
			if actor == "" {
				writeJSON(w, 401, map[string]string{"error": "登录已过期"})
				return
			}
		}
		audit, _ := json.Marshal(map[string]any{"actor": actor, "host_id": params.Get("host_id"), "kind": kind, "from": bounds[0], "to": bounds[1], "before": before, "count": len(items)})
		if _, err = p.db.ExecContext(ctx, p.bind("INSERT INTO audit(at,action,object) VALUES(?,?,?)"), time.Now().UTC().Format(time.RFC3339Nano), "events_export", string(audit)); err != nil {
			p.failure(w, err)
			return
		}
		w.Header().Set("Content-Disposition", `attachment; filename="events.json"`)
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
		m["online"] = m["status"] != "stopped" && time.Since(parsed) < 90*time.Second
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
	dbStats := p.db.Stats()
	p.ingestStageMu.RLock()
	lastStage, lastStageMS := p.ingestLastStage, p.ingestLastStageMS
	p.ingestStageMu.RUnlock()
	pool := map[string]any{"postgres_open": dbStats.OpenConnections, "postgres_in_use": dbStats.InUse, "postgres_idle": dbStats.Idle, "postgres_wait_count": dbStats.WaitCount, "postgres_wait_duration_ms": dbStats.WaitDuration.Milliseconds(), "ingest_batches": p.ingestBatches.Load(), "ingest_slow_batches": p.ingestSlow.Load(), "ingest_total_ms": p.ingestTotalMS.Load(), "ingest_max_ms": p.ingestMaxMS.Load(), "ingest_last_stage": lastStage, "ingest_last_stage_ms": lastStageMS}
	if p.analytics != nil {
		s := p.analytics.Stats()
		pool["clickhouse_open"] = s.OpenConnections
		pool["clickhouse_in_use"] = s.InUse
		pool["clickhouse_idle"] = s.Idle
		pool["clickhouse_wait_count"] = s.WaitCount
		pool["clickhouse_wait_duration_ms"] = s.WaitDuration.Milliseconds()
	}
	if err := p.db.QueryRowContext(r.Context(), `SELECT COUNT(*) FROM hosts`).Scan(&hosts); err != nil {
		p.failure(w, err)
		return
	}
	if p.analytics != nil {
		var latest time.Time
		if err := p.analytics.QueryRowContext(r.Context(), "SELECT count(), max(received_at) FROM "+p.liveEvents()).Scan(&events, &latest); err != nil {
			p.failure(w, err)
			return
		}
		if events > 0 {
			last = latest.UTC().Format(time.RFC3339Nano)
		}
		writeJSON(w, 200, map[string]any{"hosts": hosts, "events": events, "last_event_at": last, "retention_days": p.opts.RetentionDays, "storage": "postgres_clickhouse", "database_pool": pool})
		return
	}
	if err := p.db.QueryRowContext(r.Context(), `SELECT COUNT(*),COALESCE(MAX(received_at),'') FROM events`).Scan(&events, &last); err != nil {
		p.failure(w, err)
		return
	}
	writeJSON(w, 200, map[string]any{"hosts": hosts, "events": events, "last_event_at": last, "retention_events": p.opts.MaxEvents, "storage": "sqlite_preview", "database_pool": pool})
}
