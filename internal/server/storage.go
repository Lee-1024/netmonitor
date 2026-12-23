package server

import (
	"context"
	"database/sql"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/ClickHouse/clickhouse-go/v2"
	_ "github.com/jackc/pgx/v5/stdlib"
)

const metadataSchema = `
 CREATE TABLE IF NOT EXISTS hosts(host_id TEXT PRIMARY KEY,last_seen TEXT NOT NULL,metadata TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS releases(version TEXT PRIMARY KEY,manifest TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS upgrades(id TEXT PRIMARY KEY,host_id TEXT NOT NULL,version TEXT NOT NULL,status TEXT NOT NULL,message TEXT NOT NULL,updated_at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS audit(seq BIGSERIAL PRIMARY KEY,at TEXT NOT NULL,action TEXT NOT NULL,object TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS event_identity(seq BIGSERIAL PRIMARY KEY,host_id TEXT NOT NULL,id TEXT NOT NULL,received_at TIMESTAMPTZ NOT NULL,delivered BOOLEAN NOT NULL DEFAULT FALSE,UNIQUE(host_id,id));
 CREATE TABLE IF NOT EXISTS agent_configs(host_id TEXT PRIMARY KEY,version INTEGER NOT NULL,config TEXT NOT NULL,updated_at TEXT NOT NULL);
 CREATE INDEX IF NOT EXISTS event_identity_pending ON event_identity(delivered,seq);`

const clickhouseSchema = `CREATE TABLE IF NOT EXISTS netmonitor_events (
 seq Int64, id String, host_id String, kind LowCardinality(String),
 received_at DateTime64(6, 'UTC'), payload String
) ENGINE = ReplacingMergeTree
PARTITION BY toDate(received_at)
ORDER BY seq
TTL toDateTime(received_at + INTERVAL 1 MONTH) DELETE`

// 查询先隐藏过期记录，物理删除由 ClickHouse 后台 TTL 合并执行。
func (p *Platform) eventExpiry() string {
	if p.opts.RetentionDays == 0 {
		return "toDateTime(received_at + INTERVAL 1 MONTH)"
	}
	return fmt.Sprintf("toDateTime(received_at + INTERVAL %d DAY)", p.opts.RetentionDays)
}

func (p *Platform) liveEvents() string {
	return "netmonitor_events FINAL WHERE " + p.eventExpiry() + " > now()"
}

func (p *Platform) openExternal() error {
	// Zero values previously meant driver defaults, which can create an
	// unbounded number of PostgreSQL connections during a host burst.
	if p.opts.PostgresMaxOpen <= 0 {
		p.opts.PostgresMaxOpen = 16
	}
	if p.opts.PostgresMaxIdle <= 0 {
		p.opts.PostgresMaxIdle = 8
	}
	if p.opts.PostgresLifetimeMinutes <= 0 {
		p.opts.PostgresLifetimeMinutes = 30
	}
	if p.opts.ClickHouseMaxOpen <= 0 {
		p.opts.ClickHouseMaxOpen = 8
	}
	if p.opts.ClickHouseMaxIdle <= 0 {
		p.opts.ClickHouseMaxIdle = 4
	}
	if p.opts.ClickHouseDialSeconds <= 0 {
		p.opts.ClickHouseDialSeconds = 5
	}
	if p.opts.ClickHouseWriteSeconds <= 0 {
		p.opts.ClickHouseWriteSeconds = 15
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	var err error
	p.db, err = sql.Open("pgx", p.opts.PostgresDSN)
	if err != nil {
		return fmt.Errorf("初始化 PostgreSQL 连接失败")
	}
	p.db.SetMaxOpenConns(p.opts.PostgresMaxOpen)
	p.db.SetMaxIdleConns(p.opts.PostgresMaxIdle)
	p.db.SetConnMaxLifetime(time.Duration(p.opts.PostgresLifetimeMinutes) * time.Minute)
	options, err := clickhouse.ParseDSN(p.opts.ClickHouseDSN)
	if err != nil {
		return fmt.Errorf("初始化 ClickHouse 连接失败")
	}
	options.DialTimeout = time.Duration(p.opts.ClickHouseDialSeconds) * time.Second
	p.analytics = clickhouse.OpenDB(options)
	p.analytics.SetMaxOpenConns(p.opts.ClickHouseMaxOpen)
	p.analytics.SetMaxIdleConns(p.opts.ClickHouseMaxIdle)
	if err = p.db.PingContext(ctx); err != nil {
		return fmt.Errorf("PostgreSQL 连接失败，请检查地址、凭据和 TLS")
	}
	if err = p.analytics.PingContext(ctx); err != nil {
		return fmt.Errorf("ClickHouse 连接失败，请检查地址、凭据和 TLS")
	}
	for _, statement := range strings.Split(metadataSchema, ";") {
		if strings.TrimSpace(statement) == "" {
			continue
		}
		if _, err = p.db.ExecContext(ctx, statement); err != nil {
			return fmt.Errorf("初始化 PostgreSQL 表失败，请检查数据库权限: %w", err)
		}
	}
	schema := strings.Replace(clickhouseSchema, "toDateTime(received_at + INTERVAL 1 MONTH)", p.eventExpiry(), 1)
	if _, err = p.analytics.ExecContext(ctx, schema); err != nil {
		return fmt.Errorf("初始化 ClickHouse 事件表失败，请检查版本和建表权限")
	}
	return nil
}

// bind 仅用于源码中的管理 SQL，将 SQLite 占位符换成 PostgreSQL 的编号。
func (p *Platform) bind(query string) string {
	if p.analytics == nil {
		return query
	}
	var out strings.Builder
	for i, part := range strings.Split(query, "?") {
		if i > 0 {
			fmt.Fprintf(&out, "$%d", i)
		}
		out.WriteString(part)
	}
	return out.String()
}

func (p *Platform) insertExternal(ctx context.Context, host string, events []eventInput) (resultErr error) {
	started := time.Now()
	stage := "postgres_identity"
	stageStarted := started
	defer func() {
		elapsed := uint64(time.Since(started).Milliseconds())
		p.ingestBatches.Add(1)
		p.ingestTotalMS.Add(elapsed)
		for {
			old := p.ingestMaxMS.Load()
			if elapsed <= old || p.ingestMaxMS.CompareAndSwap(old, elapsed) {
				break
			}
		}
		if elapsed >= 2000 {
			p.ingestSlow.Add(1)
		}
		p.ingestStageMu.Lock()
		p.ingestLastStage = stage
		p.ingestLastStageMS = time.Since(stageStarted).Milliseconds()
		p.ingestStageMu.Unlock()
		if resultErr != nil || time.Since(started) >= 2*time.Second {
			message := "事件入库耗时较长"
			level := slog.LevelWarn
			if resultErr != nil {
				message = "事件入库失败"
			} else {
				level = slog.LevelInfo
			}
			p.logger.Log(context.Background(), level, message, "host_id", host, "events", len(events),
				"stage", stage, "stage_ms", time.Since(stageStarted).Milliseconds(),
				"total_ms", time.Since(started).Milliseconds(), "success", resultErr == nil, "error", resultErr)
		}
	}()
	type record struct {
		seq   int64
		at    time.Time
		event eventInput
	}
	records := make([]record, 0, len(events))
	// 同批允许重复 ID。固定锁定顺序，避免并发重试交叉锁定同一组事件。
	byID := make(map[string]eventInput, len(events))
	ids := make([]string, 0, len(events))
	for _, event := range events {
		if _, exists := byID[event.ID]; !exists {
			byID[event.ID] = event
			ids = append(ids, event.ID)
		}
	}
	sort.Strings(ids)
	// 一次往返为整批分配或读取标识。重试沿用首次时间及 ClickHouse 排序键。
	rows, err := p.db.QueryContext(ctx, `INSERT INTO event_identity(host_id,id,received_at)
 SELECT $1, input.id, statement_timestamp() FROM unnest($2::text[]) AS input(id) ORDER BY input.id
 ON CONFLICT(host_id,id) DO UPDATE SET id=excluded.id
 RETURNING id,seq,received_at,delivered`, host, ids)
	if err != nil {
		return fmt.Errorf("批量分配事件标识: %w", err)
	}
	defer rows.Close()
	resolved := 0
	for rows.Next() {
		var item record
		var id string
		var delivered bool
		if err := rows.Scan(&id, &item.seq, &item.at, &delivered); err != nil {
			return fmt.Errorf("读取事件标识: %w", err)
		}
		resolved++
		if !delivered {
			item.event = byID[id]
			records = append(records, item)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("批量分配事件标识: %w", err)
	}
	if resolved != len(ids) {
		return fmt.Errorf("批量分配事件标识: 预期 %d 条，返回 %d 条", len(ids), resolved)
	}
	if len(records) == 0 {
		return nil
	}
	stage, stageStarted = "clickhouse_write", time.Now()
	writeCtx := ctx
	if p.opts.ClickHouseWriteSeconds > 0 {
		var cancel context.CancelFunc
		writeCtx, cancel = context.WithTimeout(ctx, time.Duration(p.opts.ClickHouseWriteSeconds)*time.Second)
		defer cancel()
	}
	tx, err := p.analytics.BeginTx(writeCtx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	stmt, err := tx.PrepareContext(writeCtx, "INSERT INTO netmonitor_events (seq,id,host_id,kind,received_at,payload) ")
	if err != nil {
		return err
	}
	defer stmt.Close()
	for _, item := range records {
		if _, err = stmt.ExecContext(writeCtx, item.seq, item.event.ID, host, item.event.Kind, item.at.UTC(), string(item.event.Payload)); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	sequences := make([]int64, 0, len(records))
	for _, item := range records {
		sequences = append(sequences, item.seq)
	}
	stage, stageStarted = "postgres_ack", time.Now()
	_, err = p.db.ExecContext(ctx, "UPDATE event_identity SET delivered=TRUE WHERE delivered=FALSE AND seq=ANY($1)", sequences)
	return err
}
