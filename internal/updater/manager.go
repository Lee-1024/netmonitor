package updater

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

type Service interface {
	Restart(context.Context) error
	Healthy(context.Context, string) error
	Invocation(context.Context, string) (string, error)
}
type Manager struct {
	Dir           string
	KeyFile       string
	Key           ed25519.PublicKey
	Service       Service
	Query         HealthQuery
	BeforeSwitch  func(context.Context, string) error
	ConfirmRemote func(context.Context, string, string) error
	Report        func(string, string)
}
type journal struct {
	TaskID   string `json:"task_id"`
	Previous string `json:"previous"`
	Next     string `json:"next"`
}

// Result 在删除事务日志前落盘，确保进程在恢复后、上报前崩溃也不会丢掉终态。
type Result struct {
	ID      string `json:"id"`
	Status  string `json:"status"`
	Message string `json:"message"`
}

func (m *Manager) ReadResult() (*Result, error) {
	b, e := os.ReadFile(filepath.Join(m.Dir, "final-status.json"))
	if os.IsNotExist(e) {
		return nil, nil
	}
	if e != nil {
		return nil, e
	}
	var r Result
	if e = json.Unmarshal(b, &r); e != nil {
		return nil, e
	}
	return &r, nil
}

// ErrRolledBack 表示升级未成功但旧版已恢复，控制端不得把它覆盖成其他终态。
var ErrRolledBack = errors.New("升级失败，已恢复上一版本")

func syncDirectory(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// validateTarget 将所有版本切换限制在 install-dir/versions，拒绝目录符号链接逃逸。
func (m *Manager) validateTarget(target string) error {
	if !filepath.IsAbs(target) {
		target = filepath.Join(m.Dir, target)
	}
	root, err := filepath.Abs(filepath.Join(m.Dir, "versions"))
	if err != nil {
		return err
	}
	resolved, err := filepath.EvalSymlinks(target)
	if err != nil {
		return err
	}
	resolved, err = filepath.Abs(resolved)
	if err != nil {
		return err
	}
	rel, err := filepath.Rel(root, resolved)
	if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(os.PathSeparator)) || filepath.IsAbs(rel) {
		return fmt.Errorf("版本路径越过安装目录")
	}
	return nil
}

func (m *Manager) report(s, msg string) {
	if m.Report != nil {
		m.Report(s, msg)
	}
}
func atomicJSON(path string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	f, e := os.OpenFile(path+".tmp", os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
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
	if e = os.Rename(path+".tmp", path); e != nil {
		return e
	}
	return syncDirectory(filepath.Dir(path))
}
func (m *Manager) switchTo(target string) error {
	if err := m.validateTarget(target); err != nil {
		return err
	}
	tmp := filepath.Join(m.Dir, "current.next")
	_ = os.Remove(tmp)
	if e := os.Symlink(target, tmp); e != nil {
		return e
	}
	if e := os.Rename(tmp, filepath.Join(m.Dir, "current")); e != nil {
		return e
	}
	return syncDirectory(m.Dir)
}
func (m *Manager) Recover(ctx context.Context) error {
	b, e := os.ReadFile(filepath.Join(m.Dir, "transaction.json"))
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil {
		return e
	}
	var j journal
	if e = json.Unmarshal(b, &j); e != nil {
		return e
	}
	return m.rollback(ctx, j)
}
func (m *Manager) rollback(ctx context.Context, j journal) error {
	m.report("rolling_back", "恢复上一版本")
	if j.Previous == "" {
		return fmt.Errorf("事务缺少上一版本，需要人工恢复")
	}
	if e := m.switchTo(j.Previous); e != nil {
		return e
	}
	if e := m.Service.Restart(ctx); e != nil {
		return e
	}
	if e := m.Service.Healthy(ctx, filepath.Join(m.Dir, "current", "agent")); e != nil {
		return e
	}
	if j.TaskID != "" {
		if e := atomicJSON(filepath.Join(m.Dir, "final-status.json"), Result{ID: j.TaskID, Status: "rolled_back", Message: "旧版本已恢复并通过本地检查"}); e != nil {
			return e
		}
	}
	if e := os.Remove(filepath.Join(m.Dir, "transaction.json")); e != nil {
		return e
	}
	if e := syncDirectory(m.Dir); e != nil {
		return e
	}
	m.report("rolled_back", "已恢复上一版本")
	return nil
}
func (m *Manager) Apply(ctx context.Context, item Manifest) error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("升级仅支持 Linux")
	}
	if m.Query == nil || m.BeforeSwitch == nil || m.ConfirmRemote == nil || item.ID == "" {
		return fmt.Errorf("缺少任务或远程健康检查")
	}
	if e := m.verifyRelease(item); e != nil {
		return e
	}
	if e := ValidateURL(item.URL); e != nil {
		return e
	}
	if e := m.Recover(ctx); e != nil {
		return e
	}
	previous, e := os.Readlink(filepath.Join(m.Dir, "current"))
	if e != nil {
		return fmt.Errorf("必须预先安装 current 符号链接：%w", e)
	}
	if e = m.validateTarget(previous); e != nil {
		return e
	}
	m.report("downloading", "正在下载并校验升级包")
	req, e := http.NewRequestWithContext(ctx, "GET", item.URL, nil)
	if e != nil {
		return e
	}
	client := http.Client{Timeout: 3 * time.Minute, CheckRedirect: func(r *http.Request, via []*http.Request) error {
		if len(via) > 5 || r.URL.Scheme != via[0].URL.Scheme || r.URL.Host != via[0].URL.Host {
			return fmt.Errorf("禁止跨源重定向")
		}
		return nil
	}}
	res, e := client.Do(req)
	if e != nil {
		return e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return fmt.Errorf("下载状态 %d", res.StatusCode)
	}
	data, e := io.ReadAll(io.LimitReader(res.Body, 128*1024*1024+1))
	if e != nil {
		return e
	}
	if len(data) > 128*1024*1024 {
		return fmt.Errorf("包超过大小限制")
	}
	if e = item.VerifyBinary(data); e != nil {
		return e
	}
	if e = m.verifyRelease(item); e != nil {
		return e
	}
	versions := filepath.Join(m.Dir, "versions")
	if e = os.MkdirAll(versions, 0755); e != nil {
		return e
	}
	dest := filepath.Join(versions, item.Version)
	if _, e = os.Lstat(dest); !os.IsNotExist(e) {
		return fmt.Errorf("版本目录已存在或不可访问")
	}
	stage, e := os.MkdirTemp(versions, ".stage-")
	if e != nil {
		return e
	}
	defer os.RemoveAll(stage)
	if e = os.WriteFile(filepath.Join(stage, "agent"), data, 0755); e != nil {
		return e
	}
	f, e := os.OpenFile(filepath.Join(stage, "agent"), os.O_RDWR, 0)
	if e != nil {
		return e
	}
	e = f.Sync()
	_ = f.Close()
	if e != nil {
		return e
	}
	if e = syncDirectory(stage); e != nil {
		return e
	}
	j := journal{TaskID: item.ID, Previous: previous, Next: dest}
	if e = atomicJSON(filepath.Join(m.Dir, "transaction.json"), j); e != nil {
		return e
	}
	// 先持久化恢复点，再由控制端核准窗口。拒绝时旧进程仍在运行。
	if e = m.BeforeSwitch(ctx, item.ID); e != nil {
		return errors.Join(fmt.Errorf("切换未获确认: %w", e), os.Remove(filepath.Join(m.Dir, "transaction.json")), syncDirectory(m.Dir))
	}
	if e = os.Rename(stage, dest); e != nil {
		return e
	}
	if e = syncDirectory(versions); e != nil {
		return e
	}
	if e = m.switchTo(dest); e == nil {
		e = m.Service.Restart(ctx)
	}
	if e == nil {
		m.report("verifying", "检查运行实例、探针、队列及控制端心跳")
		binary := filepath.Join(dest, "agent")
		e = m.Service.Healthy(ctx, binary)
		if e == nil {
			check, stop := context.WithTimeout(ctx, 90*time.Second)
			e = m.confirm(check, item, binary, 3*time.Second)
			stop()
		}
	}
	if e != nil {
		cause := e
		recovery, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if rb := m.rollback(recovery, j); rb != nil {
			return fmt.Errorf("升级失败 %v；回滚失败 %w", cause, rb)
		}
		return fmt.Errorf("%w: %v", ErrRolledBack, cause)
	}
	if item.ID != "" {
		if e = atomicJSON(filepath.Join(m.Dir, "final-status.json"), Result{ID: item.ID, Status: "succeeded", Message: "新版实例、探针、队列与远程心跳确认通过"}); e != nil {
			return e
		}
	}
	if e = os.Remove(filepath.Join(m.Dir, "transaction.json")); e != nil {
		return e
	}
	if e = syncDirectory(m.Dir); e != nil {
		return e
	}
	m.report("succeeded", "升级完成，遥测健康确认通过")
	return nil
}
