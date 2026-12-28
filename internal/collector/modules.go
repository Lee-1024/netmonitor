package collector

import (
	"context"
	"errors"
	"os"
	"runtime"
	"sync"

	"github.com/cilium/ebpf"
)

type ModuleStatus struct {
	Target string `json:"target"`
	Status string `json:"status"`
	Impact string `json:"impact,omitempty"`
	Reason string `json:"reason,omitempty"`
}
type Modules struct {
	mu     sync.Mutex
	states map[string]ModuleStatus
}
type modulesKey struct{}

var moduleSpecs = map[string][2]string{
	"process":    {"sched/sched_process_exec + sched_process_exit", "进程执行、退出或身份关联不完整"},
	"tcp_state":  {"tracepoint/sock/inet_sock_set_state", "无法生成 TCP 状态和关闭摘要，统一 TCP 采集停止"},
	"tcp_accept": {"kretprobe/inet_csk_accept", "缺少接收进程证据，统一 TCP 采集停止"},
	"tcp_bytes":  {"tcp_sock.bytes_sent/bytes_received", "关闭摘要无 TCP 字节数"},
	"packet":     {"AF_PACKET/SOCK_DGRAM", "UDP 流、DNS 和 HTTP 预览不可用"},
}

func WithModules(ctx context.Context) (context.Context, *Modules) {
	m := &Modules{states: make(map[string]ModuleStatus)}
	for name, s := range moduleSpecs {
		status := "starting"
		if runtime.GOOS != "linux" {
			status = "unsupported"
		}
		m.states[name] = ModuleStatus{Target: s[0], Status: status, Impact: s[1]}
	}
	return context.WithValue(ctx, modulesKey{}, m), m
}

func setModule(ctx context.Context, name, status, reason string) {
	m, _ := ctx.Value(modulesKey{}).(*Modules)
	if m == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	s := moduleSpecs[name]
	item := ModuleStatus{Target: s[0], Status: status, Reason: reason}
	if status != "active" {
		item.Impact = s[1]
	}
	m.states[name] = item
}

func finishModule(ctx context.Context, name string, err error) {
	status, reason := "stopped", ""
	if err != nil && !errors.Is(err, context.Canceled) {
		switch {
		case errors.Is(err, os.ErrPermission):
			status = "permission_denied"
		case errors.Is(err, ebpf.ErrNotSupported), errors.Is(err, errors.ErrUnsupported), errors.Is(err, os.ErrNotExist):
			status = "unsupported"
		default:
			status = "failed"
		}
		reason = err.Error()
	}
	setModule(ctx, name, status, reason)
}

func (m *Modules) Snapshot() (map[string]ModuleStatus, string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := make(map[string]ModuleStatus, len(m.states))
	overall := "active"
	for name, v := range m.states {
		out[name] = v
		if v.Status == "starting" && overall == "active" {
			overall = "starting"
		}
		if v.Status != "active" && v.Status != "starting" {
			overall = "degraded"
		}
	}
	if out["tcp_state"].Status != "active" {
		out["tcp_bytes"] = ModuleStatus{Target: moduleSpecs["tcp_bytes"][0], Status: "blocked", Reason: "依赖 TCP 状态探针", Impact: moduleSpecs["tcp_bytes"][1]}
	}
	return out, overall
}
