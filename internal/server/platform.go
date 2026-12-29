package server

import (
	"crypto/subtle"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	_ "modernc.org/sqlite"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// PlatformOptions 是单机试用后端配置；凭据从文件读取，不能写入日志。
type PlatformOptions struct {
	AgentTrust                                                                                         *AgentTrust
	PostgresMaxOpen, PostgresMaxIdle, PostgresLifetimeMinutes                                          int
	ClickHouseMaxOpen, ClickHouseMaxIdle, ClickHouseDialSeconds, ClickHouseWriteSeconds, RetentionDays int
	Accounts, SecureCookie                                                                             bool
	BootstrapPassword                                                                                  string
	PostgresDSN, ClickHouseDSN                                                                         string
	DBPath, AdminToken, WebDir, ArtifactDir                                                            string
	AgentTokens                                                                                        map[string]string
	MaxEvents                                                                                          int
}
type Platform struct {
	hostRevision      atomic.Uint64
	ingestBatches     atomic.Uint64
	ingestSlow        atomic.Uint64
	ingestTotalMS     atomic.Uint64
	ingestMaxMS       atomic.Uint64
	ingestStageMu     sync.RWMutex
	ingestLastStage   string
	ingestLastStageMS int64
	ingestSlots       chan struct{}
	loginSlots        chan struct{}
	analytics         *sql.DB
	db                *sql.DB
	opts              PlatformOptions
	logger            *slog.Logger
}

// OpenPlatform 使用 SQLite WAL + FULL 同步提供初版持久化。接口隔离便于后续迁移集中存储。
func OpenPlatform(opts PlatformOptions, logger *slog.Logger) (*Platform, error) {
	if (!opts.Accounts && opts.AdminToken == "") || len(opts.AgentTokens) == 0 {
		return nil, fmt.Errorf("启用平台需要管理员和 Agent 凭据")
	}
	seen := map[string]bool{opts.AdminToken: true}
	for host, token := range opts.AgentTokens {
		if strings.TrimSpace(host) == "" || token == "" || seen[token] {
			return nil, fmt.Errorf("主机标识或凭据为空/重复")
		}
		seen[token] = true
	}
	if opts.MaxEvents <= 0 {
		opts.MaxEvents = 100000
	}
	if opts.PostgresDSN != "" || opts.ClickHouseDSN != "" {
		if opts.PostgresDSN == "" || opts.ClickHouseDSN == "" {
			return nil, fmt.Errorf("必须同时配置 PostgreSQL 和 ClickHouse")
		}
		p := &Platform{opts: opts, logger: logger}
		if err := p.openExternal(); err != nil {
			_ = p.Close()
			return nil, err
		}
		return p.finishOpen()
	}
	if err := os.MkdirAll(filepath.Dir(opts.DBPath), 0700); err != nil {
		return nil, err
	}
	db, err := sql.Open("sqlite", opts.DBPath)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	p := &Platform{db: db, opts: opts, logger: logger}
	_, err = db.Exec(`PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL; PRAGMA busy_timeout=5000;
 CREATE TABLE IF NOT EXISTS events(seq INTEGER PRIMARY KEY AUTOINCREMENT,id TEXT NOT NULL,host_id TEXT NOT NULL,kind TEXT NOT NULL,received_at TEXT NOT NULL,payload TEXT NOT NULL,UNIQUE(host_id,id));
 CREATE INDEX IF NOT EXISTS events_host ON events(host_id,seq);
 CREATE TABLE IF NOT EXISTS receipts(host_id TEXT NOT NULL,id TEXT NOT NULL,seen_at TEXT NOT NULL,PRIMARY KEY(host_id,id));
 CREATE INDEX IF NOT EXISTS receipts_time ON receipts(seen_at);
 CREATE TABLE IF NOT EXISTS agent_configs(host_id TEXT PRIMARY KEY,version INTEGER NOT NULL,config TEXT NOT NULL,updated_at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS hosts(host_id TEXT PRIMARY KEY,last_seen TEXT NOT NULL,metadata TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS releases(version TEXT PRIMARY KEY,manifest TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS upgrades(id TEXT PRIMARY KEY,host_id TEXT NOT NULL,version TEXT NOT NULL,status TEXT NOT NULL,message TEXT NOT NULL,updated_at TEXT NOT NULL);
 CREATE TABLE IF NOT EXISTS audit(seq INTEGER PRIMARY KEY AUTOINCREMENT,at TEXT NOT NULL,action TEXT NOT NULL,object TEXT NOT NULL);`)
	if err != nil {
		db.Close()
		return nil, err
	}
	return p.finishOpen()
}
func (p *Platform) Close() error {
	var errs []error
	for _, db := range []*sql.DB{p.analytics, p.db} {
		if db != nil {
			errs = append(errs, db.Close())
		}
	}
	return errors.Join(errs...)
}
func (p *Platform) authorized(r *http.Request) (string, bool) {
	raw := r.Header.Get("Authorization")
	if !strings.HasPrefix(raw, "Bearer ") {
		return "", false
	}
	token := strings.TrimPrefix(raw, "Bearer ")
	if subtle.ConstantTimeCompare([]byte(token), []byte(p.opts.AdminToken)) == 1 {
		return "", true
	}
	for host, expected := range p.opts.AgentTokens {
		if subtle.ConstantTimeCompare([]byte(token), []byte(expected)) == 1 {
			return host, false
		}
	}
	return "", false
}
func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}
func readJSON(w http.ResponseWriter, r *http.Request, v any) error {
	r.Body = http.MaxBytesReader(w, r.Body, 2<<20)
	dec := json.NewDecoder(r.Body)
	if err := dec.Decode(v); err != nil {
		return err
	}
	var extra any
	if err := dec.Decode(&extra); err != io.EOF {
		return fmt.Errorf("请求只能包含一个 JSON 对象")
	}
	return nil
}
func (p *Platform) failure(w http.ResponseWriter, err error) {
	p.logger.Error("平台请求处理失败", "error", err)
	writeJSON(w, 500, map[string]string{"error": "服务端处理失败，请查看服务日志"})
}

func (p *Platform) Handler() http.Handler {
	mux := http.NewServeMux()
	if p.opts.ArtifactDir != "" {
		mux.HandleFunc("GET /artifacts/{name}", func(w http.ResponseWriter, r *http.Request) {
			name := r.PathValue("name")
			if name == "" || filepath.Base(name) != name || strings.ContainsAny(name, "/\\") {
				http.NotFound(w, r)
				return
			}
			path := filepath.Join(p.opts.ArtifactDir, name)
			info, err := os.Lstat(path)
			if err != nil || !info.Mode().IsRegular() {
				http.NotFound(w, r)
				return
			}
			http.ServeFile(w, r, path)
		})
	}
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { writeJSON(w, 200, map[string]string{"status": "ok"}) })
	mux.HandleFunc("GET /readyz", func(w http.ResponseWriter, r *http.Request) {
		if err := p.db.PingContext(r.Context()); err != nil {
			writeJSON(w, 503, map[string]string{"status": "not_ready"})
			return
		}
		if p.analytics != nil && p.analytics.PingContext(r.Context()) != nil {
			writeJSON(w, 503, map[string]string{"status": "not_ready"})
			return
		}
		writeJSON(w, 200, map[string]string{"status": "ready"})
	})
	api := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/session", func(w http.ResponseWriter, r *http.Request) {
		user := p.sessionUser(r)
		writeJSON(w, 200, map[string]any{"accounts": p.opts.Accounts, "username": user, "role": p.role(r, user)})
	})
	if p.opts.Accounts {
		mux.HandleFunc("POST /api/v1/login", p.login)
		mux.HandleFunc("POST /api/v1/logout", p.logout)
		api.HandleFunc("GET /api/v1/users", p.users)
		api.HandleFunc("POST /api/v1/users", p.users)
	}
	api.HandleFunc("POST /api/v1/agent/events", p.ingest)
	api.HandleFunc("POST /api/v1/agent/heartbeat", p.heartbeat)
	api.HandleFunc("GET /api/v1/events", p.events)
	api.HandleFunc("GET /api/v1/connection-trends", p.connectionTrends)
	api.HandleFunc("GET /api/v1/hosts", p.hosts)
	api.HandleFunc("GET /api/v1/live", p.live)
	api.HandleFunc("GET /api/v1/agent/config", p.agentConfig)
	api.HandleFunc("GET /api/v1/agent-config", p.agentConfig)
	api.HandleFunc("PUT /api/v1/agent-config", p.agentConfig)
	api.HandleFunc("GET /api/v1/stats", p.stats)
	api.HandleFunc("GET /api/v1/releases", p.releases)
	api.HandleFunc("POST /api/v1/releases", p.importRelease)
	api.HandleFunc("GET /api/v1/upgrades", p.upgrades)
	api.HandleFunc("POST /api/v1/upgrades", p.createUpgrade)
	api.HandleFunc("GET /api/v1/agent/upgrades", p.pollUpgrade)
	api.HandleFunc("POST /api/v1/agent/upgrades/claim", p.claimUpgrade)
	api.HandleFunc("GET /api/v1/agent/upgrades/{id}/health", p.upgradeHealth)
	api.HandleFunc("POST /api/v1/agent/upgrades/{id}/status", p.upgradeStatus)
	mux.Handle("/api/", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, admin := p.authorized(r)
		agentRoute := strings.HasPrefix(r.URL.Path, "/api/v1/agent/")
		if p.opts.Accounts && !agentRoute {
			user := p.sessionUser(r)
			admin = user != ""
			if admin && !allowedConsole(p.role(r, user), r) {
				writeJSON(w, 403, map[string]string{"error": "当前角色无权执行此操作"})
				return
			}
		}
		if (agentRoute && host == "") || (!agentRoute && !admin) {
			writeJSON(w, 401, map[string]string{"error": "身份凭据无效或无权访问"})
			return
		}
		if agentRoute && !p.opts.AgentTrust.allows(r.TLS, host) {
			writeJSON(w, 403, map[string]string{"error": "客户端证书无效或未绑定该主机"})
			return
		}
		if agentRoute && r.Header.Get("X-Netmonitor-Host-ID") != "" && r.Header.Get("X-Netmonitor-Host-ID") != host {
			writeJSON(w, 403, map[string]string{"error": "主机标识与令牌不匹配"})
			return
		}
		api.ServeHTTP(w, r)
	}))
	if p.opts.WebDir != "" {
		mux.Handle("/", http.FileServer(http.Dir(p.opts.WebDir)))
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Referrer-Policy", "no-referrer")
		mux.ServeHTTP(w, r)
	})
}

func (p *Platform) heartbeat(w http.ResponseWriter, r *http.Request) {
	host, _ := p.authorized(r)
	var metadata map[string]any
	if err := readJSON(w, r, &metadata); err != nil || metadata == nil {
		writeJSON(w, 400, map[string]string{"error": "非法心跳"})
		return
	}
	received := time.Now().UTC()
	delete(metadata, "clock_offset_ms")
	if raw, ok := metadata["sent_at"].(string); ok {
		if sent, err := time.Parse(time.RFC3339Nano, raw); err == nil {
			metadata["clock_offset_ms"] = sent.Sub(received).Milliseconds()
		}
	}
	data, _ := json.Marshal(metadata)
	_, err := p.db.ExecContext(r.Context(), p.bind(`INSERT INTO hosts VALUES(?,?,?) ON CONFLICT(host_id) DO UPDATE SET last_seen=excluded.last_seen,metadata=excluded.metadata`), host, received.Format(time.RFC3339Nano), string(data))
	if err != nil {
		p.failure(w, err)
		return
	}
	p.hostRevision.Add(1)
	writeJSON(w, 200, map[string]bool{"ok": true})
}
