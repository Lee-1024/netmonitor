package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"netmonitor/internal/logging"
	"netmonitor/internal/transport"
	"netmonitor/internal/updater"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

func main() {
	logger, _ := logging.New(os.Stderr, "info", "updater")
	if e := run(); e != nil {
		logger.Error("升级器退出", "error", e)
		os.Exit(1)
	}
}
func run() error {
	server := flag.String("server", "", "控制端地址")
	host := flag.String("host-id", "", "主机标识")
	clientCert := flag.String("client-cert", "", "客户端证书链 PEM")
	clientKey := flag.String("client-key", "", "客户端私钥 PEM")
	tokenFile := flag.String("token-file", "", "令牌文件")
	keyFile := flag.String("public-key-file", "", "PKIX PEM 公钥")
	dir := flag.String("install-dir", "/opt/netmonitor", "安装目录")
	interval := flag.Duration("interval", 30*time.Second, "轮询间隔")
	flag.Parse()
	if *interval < time.Second || *host == "" {
		return fmt.Errorf("主机标识或轮询间隔无效")
	}
	if e := updater.ValidateURL(*server); e != nil {
		return e
	}
	token, e := os.ReadFile(*tokenFile)
	if e != nil {
		return e
	}
	auth := strings.TrimSpace(string(token))
	if auth == "" {
		return fmt.Errorf("令牌为空")
	}
	if _, e = updater.LoadKeys(*keyFile); e != nil {
		return e
	}
	if e = os.MkdirAll(*dir, 0755); e != nil {
		return e
	}
	unlock, e := acquireLock(filepath.Join(*dir, "updater.lock"))
	if e != nil {
		return e
	}
	defer unlock()
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	tr, err := transport.AgentTransport(*clientCert, *clientKey)
	if err != nil {
		return err
	}
	if *clientCert != "" && !strings.HasPrefix(*server, "https://") {
		return fmt.Errorf("双向 TLS 需要 HTTPS")
	}
	client := &http.Client{Transport: tr, Timeout: 30 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return fmt.Errorf("控制端禁止重定向") }}
	base := strings.TrimRight(*server, "/")
	request := func(ctx context.Context, method, path string, v any, out any) error {
		var b bytes.Buffer
		if v != nil {
			if e := json.NewEncoder(&b).Encode(v); e != nil {
				return e
			}
		}
		req, e := http.NewRequestWithContext(ctx, method, base+path, &b)
		if e != nil {
			return e
		}
		req.Header.Set("Authorization", "Bearer "+auth)
		req.Header.Set("X-Netmonitor-Host-ID", *host)
		req.Header.Set("Content-Type", "application/json")
		res, e := client.Do(req)
		if e != nil {
			return e
		}
		defer res.Body.Close()
		if res.StatusCode < 200 || res.StatusCode >= 300 {
			return fmt.Errorf("控制端响应 %d", res.StatusCode)
		}
		if out != nil {
			return json.NewDecoder(io.LimitReader(res.Body, 1024*1024)).Decode(out)
		}
		return nil
	}
	call := func(method, path string, v, out any) error { return request(ctx, method, path, v, out) }
	m := updater.Manager{Dir: *dir, KeyFile: *keyFile, Service: updater.SystemdService{}, Query: func(check context.Context, id string) (updater.Health, error) {
		var h updater.Health
		err := request(check, "GET", "/api/v1/agent/upgrades/"+url.PathEscape(id)+"/health", nil, &h)
		return h, err
	}}
	recoveryCtx, recoveryCancel := context.WithTimeout(ctx, time.Minute)
	e = m.Recover(recoveryCtx)
	recoveryCancel()
	if e != nil {
		return fmt.Errorf("恢复事务失败：%w", e)
	}
	claim, err := installationID(*dir)
	if err != nil {
		return err
	}
	report := func(ctx context.Context, id, status, message string) error {
		return request(ctx, "POST", "/api/v1/agent/upgrades/"+url.PathEscape(id)+"/status", map[string]any{"status": status, "message": message, "claim_id": claim, "state_version": updater.StateVersion(status)}, nil)
	}
	m.ConfirmRemote = func(ctx context.Context, id, invocation string) error {
		return request(ctx, "POST", "/api/v1/agent/upgrades/"+url.PathEscape(id)+"/status", map[string]any{"status": "confirmed", "state_version": updater.StateVersion("confirmed"), "claim_id": claim, "invocation_id": invocation, "message": "控制端已核对新版实例心跳"}, nil)
	}
	m.BeforeSwitch = func(ctx context.Context, id string) error { return report(ctx, id, "switching", "切换版本") }
	lastPath := filepath.Join(*dir, "last-upgrade-id")
	saved, _ := os.ReadFile(lastPath)
	last := string(saved)
	// 终态先写本地 outbox，网络中断时在下次轮询前重试，不能永久遗失成功/回滚状态。
	outboxPath := filepath.Join(*dir, "pending-status.json")
	if recovered, err := m.ReadResult(); err != nil {
		return err
	} else if recovered != nil && recovered.ID != "" && recovered.ID != last {
		if err := saveStatus(outboxPath, recovered); err != nil {
			return err
		}
		last = recovered.ID
		if err := saveBytes(lastPath, []byte(last)); err != nil {
			return err
		}
	}
	type statusReport struct {
		ID      string `json:"id"`
		Status  string `json:"status"`
		Message string `json:"message"`
	}
	flushStatus := func() error {
		data, err := os.ReadFile(outboxPath)
		if os.IsNotExist(err) {
			return nil
		}
		if err != nil {
			return err
		}
		var status statusReport
		if err = json.Unmarshal(data, &status); err != nil {
			return err
		}
		if err = report(ctx, status.ID, status.Status, status.Message); err != nil {
			return err
		}
		return os.Remove(outboxPath)
	}
	for {
		if err := flushStatus(); err != nil {
			log.Print("重试升级状态失败：", err)
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(*interval):
			}
			continue
		}
		var envelope struct {
			Item *updater.Manifest `json:"item"`
		}
		if e = call("POST", "/api/v1/agent/upgrades/claim", map[string]string{"claim_id": claim}, &envelope); e != nil {
			log.Print("轮询失败：", e)
		} else if item := envelope.Item; item != nil && item.ID != last {
			if item.HostID != *host || item.ID == "" {
				log.Print("拒绝主机标识不匹配的任务")
			} else {
				m.Report = func(status, message string) {
					log.Print(message)
					if e := report(ctx, item.ID, status, message); e != nil {
						log.Print("状态上报失败：", e)
					}
				}
				applyCtx, cancel := context.WithTimeout(ctx, 10*time.Minute)
				e = m.Apply(applyCtx, *item)
				cancel()
				// 事务仍存在说明恢复未完成，不可进入下一任务；让 supervisor 重启并恢复。
				if _, journalErr := os.Stat(filepath.Join(*dir, "transaction.json")); journalErr == nil {
					return fmt.Errorf("升级事务未恢复完成，停止轮询等待恢复: %v", e)
				} else if !os.IsNotExist(journalErr) {
					return journalErr
				}
				if e != nil {
					if errors.Is(e, updater.ErrRolledBack) {
						log.Print("升级检查失败并已回滚：", e)
					} else {
						m.Report("failed", e.Error())
					}
				}
				final := statusReport{ID: item.ID, Status: "succeeded", Message: "新版实例、探针、队列与远程心跳确认通过"}
				if errors.Is(e, updater.ErrRolledBack) {
					final.Status = "rolled_back"
					final.Message = "新版本未通过检查，旧版本已恢复"
				} else if e != nil {
					final.Status = "failed"
					final.Message = e.Error()
				}
				if err := saveStatus(filepath.Join(*dir, "final-status.json"), final); err != nil {
					return err
				}
				if err := saveStatus(outboxPath, final); err != nil {
					return err
				}
				last = item.ID
				if e = saveBytes(lastPath, []byte(last)); e != nil {
					return fmt.Errorf("保存任务标识失败：%w", e)
				}
			}
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(*interval):
		}
	}
}

// 本地任务凭据和状态持久化使用同目录临时文件，避免半写 JSON。
func saveStatus(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	return saveBytes(path, b)
}
func saveBytes(path string, b []byte) error {
	f, e := os.OpenFile(path+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return err
	}
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer dir.Close()
	return dir.Sync()
}

// 由安装目录独占锁保护，重启后复用，避免领取应答丢失导致任务失联。
func installationID(dir string) (string, error) {
	path := filepath.Join(dir, "claim-id")
	data, err := os.ReadFile(path)
	if err == nil {
		if _, err = hex.DecodeString(string(data)); err != nil || len(data) != 32 {
			return "", fmt.Errorf("领取标识损坏")
		}
		return string(data), nil
	}
	if !os.IsNotExist(err) {
		return "", err
	}
	var id [16]byte
	if _, err = rand.Read(id[:]); err != nil {
		return "", err
	}
	value := hex.EncodeToString(id[:])
	return value, saveBytes(path, []byte(value))
}
