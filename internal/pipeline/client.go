package pipeline

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"netmonitor/api/v1"
	"netmonitor/internal/transport"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"
)

var ErrCapacity = errors.New("spool capacity exceeded")

type Options struct {
	ClientCert, ClientKey                                               string
	ServerURL, HostID, TokenFile, SpoolDir, ConfigFile, Version, Kernel string
	MaxSpoolBytes                                                       int64
	AllowInsecure                                                       bool
}
type Client struct {
	capacityDrops [2]uint64
	queuedBytes   int64
	queuedEvents  int
	opts          Options
	token         string
	http          *http.Client
	mu            sync.Mutex
	closed        bool
	logger        *slog.Logger
	unlock        func() error
}

func (c *Client) FetchAgentConfig(ctx context.Context) (AgentConfig, error) {
	var cfg AgentConfig
	req, err := http.NewRequestWithContext(ctx, "GET", strings.TrimRight(c.opts.ServerURL, "/")+"/api/v1/agent/config", nil)
	if err != nil {
		return cfg, err
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if c.opts.HostID != "" {
		req.Header.Set("X-Netmonitor-Host-ID", c.opts.HostID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return cfg, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return cfg, fmt.Errorf("server HTTP %d", resp.StatusCode)
	}
	if resp.StatusCode == 204 {
		return cfg, nil
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, 65537))
	if err != nil {
		return cfg, err
	}
	if len(data) > 65536 || json.Unmarshal(data, &cfg) != nil || cfg.Version < 1 || cfg.Validate() != nil {
		return cfg, fmt.Errorf("无效的远端配置")
	}
	return cfg, nil
}

func New(o Options, l *slog.Logger) (*Client, error) {
	u, e := url.Parse(o.ServerURL)
	if e != nil || u.Host == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || (u.Scheme != "https" && !(o.AllowInsecure && u.Scheme == "http")) {
		return nil, errors.New("invalid server URL: HTTPS required")
	}
	if u.Scheme != "https" && (o.ClientCert != "" || o.ClientKey != "") {
		return nil, errors.New("双向 TLS 需要 HTTPS")
	}
	tr, e := transport.AgentTransport(o.ClientCert, o.ClientKey)
	if e != nil {
		return nil, e
	}
	b, e := os.ReadFile(o.TokenFile)
	if e != nil {
		return nil, fmt.Errorf("read token: %w", e)
	}
	t := strings.TrimSpace(string(b))
	if t == "" || strings.ContainsAny(t, "\r\n") {
		return nil, errors.New("invalid token")
	}
	if o.SpoolDir == "" {
		return nil, errors.New("spool directory required")
	}
	if o.MaxSpoolBytes <= 0 {
		o.MaxSpoolBytes = 64 << 20
	}
	if e = os.MkdirAll(o.SpoolDir, 0700); e != nil {
		return nil, e
	}
	unlock, e := acquireLock(o.SpoolDir)
	if e != nil {
		return nil, e
	}
	// 队列绑定主机和服务端，避免更换配置后把旧事件归属到另一主机。
	identityPath := filepath.Join(o.SpoolDir, ".identity")
	identity := strings.TrimRight(o.ServerURL, "/") + "\n" + o.HostID
	previous, identityErr := os.ReadFile(identityPath)
	if identityErr == nil && string(previous) != identity {
		_ = unlock()
		return nil, fmt.Errorf("持久队列属于其他主机或服务端，请使用独立 spool-dir")
	}
	if identityErr != nil && !os.IsNotExist(identityErr) {
		_ = unlock()
		return nil, identityErr
	}
	if os.IsNotExist(identityErr) {
		if err := writeIdentity(identityPath, []byte(identity)); err != nil {
			_ = unlock()
			return nil, err
		}
	}
	if l == nil {
		l = slog.Default()
	}
	c := &Client{opts: o, token: t, logger: l, unlock: unlock}
	// 启动时清点旧队列。此后入队和确认删除都在锁内更新容量。
	entries, err := os.ReadDir(o.SpoolDir)
	if err != nil {
		_ = unlock()
		return nil, err
	}
	for _, entry := range entries {
		// 持有独占锁后才清理崩溃遗留的临时写入。已重命名的队列文件始终保留。
		if entry.Type().IsRegular() && isQueueTemp(entry.Name()) {
			if err := os.Remove(filepath.Join(o.SpoolDir, entry.Name())); err != nil {
				_ = unlock()
				return nil, err
			}
			continue
		}
		if entry.Name() == ".lock" {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			_ = unlock()
			return nil, err
		}
		if filepath.Ext(entry.Name()) == ".json" {
			c.queuedEvents++
		}
		c.queuedBytes += info.Size()
	}
	c.http = &http.Client{Transport: tr, Timeout: 45 * time.Second, CheckRedirect: func(r *http.Request, via []*http.Request) error { return http.ErrUseLastResponse }}
	return c, nil
}
func (c *Client) Close() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil
	}
	c.closed = true
	return c.unlock()
}
func (c *Client) Emit(v any) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return errors.New("client closed")
	}
	var id [16]byte
	if _, e := rand.Read(id[:]); e != nil {
		return e
	}
	kind := "event"
	raw, e := json.Marshal(v)
	if e != nil {
		return e
	}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) == nil {
		_ = json.Unmarshal(fields["kind"], &kind)
	}
	// 一个主机在同一采样区间只产生一个全网卡桶。重建入队时沿用同一标识。
	if kind == "interface_traffic" {
		var bounds struct{ From, To time.Time }
		if json.Unmarshal(raw, &bounds) != nil || bounds.From.IsZero() || !bounds.To.After(bounds.From) {
			return errors.New("无效的网卡流量区间")
		}
		digest := sha256.Sum256([]byte(kind + "|" + bounds.From.UTC().Format(time.RFC3339Nano) + "|" + bounds.To.UTC().Format(time.RFC3339Nano)))
		copy(id[:], digest[:])
	}
	// 与服务端限额一致，拒绝不可上传的数据进入队头阻塞后续事件。
	if len(raw) > 256*1024 || kind == "" || len(kind) > 64 {
		return fmt.Errorf("事件 payload 超过 256KiB 或 kind 长度非法")
	}
	b, e := json.Marshal(map[string]any{"events": []any{map[string]any{"id": hex.EncodeToString(id[:]), "kind": kind, "payload": json.RawMessage(raw), "observed_at": time.Now().UTC()}}})
	if e != nil {
		return e
	}
	if len(b) > 1<<20 {
		return errors.New("event exceeds upload limit")
	}
	priority := queuePriority(kind)
	limit := c.opts.MaxSpoolBytes
	if priority == 1 {
		limit -= limit / 10
	}
	if int64(len(b)) > limit-c.queuedBytes {
		c.capacityDrops[priority]++
		return fmt.Errorf("%w: limit=%d", ErrCapacity, limit)
	}
	// 先同步临时文件，再原子重命名，确认接收之前不删除数据。
	f, e := os.CreateTemp(c.opts.SpoolDir, ".pending-")
	if e != nil {
		return e
	}
	name := f.Name()
	defer os.Remove(name)
	if e = f.Chmod(0600); e == nil {
		_, e = f.Write(b)
	}
	if e == nil {
		e = f.Sync()
	}
	ce := f.Close()
	if e != nil {
		return e
	}
	if ce != nil {
		return ce
	}
	if e = os.Rename(name, filepath.Join(c.opts.SpoolDir, fmt.Sprintf("p%d-%020d-%s.json", priority, time.Now().UnixNano(), hex.EncodeToString(id[:])))); e != nil {
		return e
	}
	c.queuedEvents++
	c.queuedBytes += int64(len(b))
	return c.syncDir()
}

func writeIdentity(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), ".identity-")
	if err != nil {
		return err
	}
	name := f.Name()
	defer os.Remove(name)
	_, err = f.Write(data)
	if err == nil {
		err = f.Sync()
	}
	closeErr := f.Close()
	if err != nil {
		return err
	}
	if closeErr != nil {
		return closeErr
	}
	if err = os.Rename(name, path); err != nil {
		return err
	}
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}
func (c *Client) post(ctx context.Context, path string, b []byte, expected int) error {
	req, e := http.NewRequestWithContext(ctx, "POST", strings.TrimRight(c.opts.ServerURL, "/")+path, bytes.NewReader(b))
	if e != nil {
		return e
	}
	req.Header.Set("Authorization", "Bearer "+c.token)
	if c.opts.HostID != "" {
		req.Header.Set("X-Netmonitor-Host-ID", c.opts.HostID)
	}
	req.Header.Set("Content-Type", "application/json")
	r, e := c.http.Do(req)
	if e != nil {
		return e
	}
	defer r.Body.Close()
	data, e := io.ReadAll(io.LimitReader(r.Body, 65537))
	if e != nil {
		return e
	}
	if len(data) > 65536 {
		return errors.New("oversized response")
	}
	if r.StatusCode < 200 || r.StatusCode >= 300 {
		return fmt.Errorf("server HTTP %d", r.StatusCode)
	}
	if expected > 0 {
		var a v1.BatchAck
		if json.Unmarshal(data, &a) != nil || int(a.Accepted) != expected {
			return errors.New("invalid acknowledgement")
		}
	}
	return nil
}
func (c *Client) syncDir() error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, e := os.Open(c.opts.SpoolDir)
	if e != nil {
		return e
	}
	defer f.Close()
	return f.Sync()
}
func (c *Client) send(ctx context.Context) error {
	c.mu.Lock()
	if c.closed {
		c.mu.Unlock()
		return errors.New("client closed")
	}
	es, e := filepath.Glob(filepath.Join(c.opts.SpoolDir, "*.json"))
	c.mu.Unlock()
	if e != nil {
		return e
	}
	sort.SliceStable(es, func(i, j int) bool { return queueRank(es[i]) < queueRank(es[j]) })
	for len(es) > 0 {
		// 保留磁盘文件和事件 ID，直到服务端确认整个批次。
		var batch struct {
			Events []json.RawMessage `json:"events"`
		}
		size := 32
		fileSizes := make([]int64, 0, min(len(es), 100))
		for _, path := range es[:min(len(es), 100)] {
			data, err := os.ReadFile(path)
			if err != nil {
				return err
			}
			var queued struct {
				Events []json.RawMessage `json:"events"`
			}
			if err := json.Unmarshal(data, &queued); err != nil || len(queued.Events) != 1 {
				return fmt.Errorf("无法解析持久队列文件 %s", filepath.Base(path))
			}
			if size+len(queued.Events[0])+1 > 1<<20 && len(batch.Events) > 0 {
				break
			}
			size += len(queued.Events[0]) + 1
			batch.Events = append(batch.Events, queued.Events[0])
			fileSizes = append(fileSizes, int64(len(data)))
		}
		body, err := json.Marshal(batch)
		if err != nil {
			return err
		}
		count := len(batch.Events)
		if err := c.post(ctx, "/api/v1/agent/events", body, count); err != nil {
			return fmt.Errorf("上传 %d 条排队事件: %w", count, err)
		}
		c.mu.Lock()
		if c.closed {
			c.mu.Unlock()
			return errors.New("client closed")
		}
		for i, path := range es[:count] {
			if err = os.Remove(path); err != nil {
				break
			}
			c.queuedEvents--
			c.queuedBytes -= fileSizes[i]
		}
		syncErr := c.syncDir()
		c.mu.Unlock()
		if err := errors.Join(err, syncErr); err != nil {
			return err
		}
		es = es[count:]
	}
	return nil
}
func (c *Client) Run(ctx context.Context) error {
	delay := time.Second
	for {
		e := c.send(ctx)
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if e != nil {
			c.logger.Warn("事件上传失败，保留持久队列", "error", e)
			if delay < 30*time.Second {
				delay *= 2
			}
		} else {
			delay = time.Second
		}
		var b [1]byte
		rand.Read(b[:])
		timer := time.NewTimer(delay + time.Duration(b[0])*time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
func (c *Client) Heartbeat(ctx context.Context, metadata any) error {
	return c.sendStatus(ctx, "online", metadata)
}
func (c *Client) ReportStopped(ctx context.Context, metadata any) error {
	return c.sendStatus(ctx, "stopped", metadata)
}
func (c *Client) sendStatus(ctx context.Context, status string, metadata any) error {
	b, e := json.Marshal(map[string]any{"version": c.opts.Version, "os": runtime.GOOS, "arch": runtime.GOARCH, "kernel": c.opts.Kernel, "status": status, "sent_at": time.Now().UTC(), "capabilities": metadata})
	if e != nil {
		return e
	}
	return c.post(ctx, "/api/v1/agent/heartbeat", b, 0)
}

type QueueStats struct {
	PriorityDrops, RegularDrops uint64
	Events                      int
	Bytes, Limit                int64
}

// QueueStats 返回与入队容量检查口径一致的快照，包含队列元数据开销。
func (c *Client) QueueStats() QueueStats {
	c.mu.Lock()
	defer c.mu.Unlock()
	return QueueStats{PriorityDrops: c.capacityDrops[0], RegularDrops: c.capacityDrops[1], Events: c.queuedEvents, Bytes: c.queuedBytes, Limit: c.opts.MaxSpoolBytes}
}
