package collector

import (
	"context"
	"fmt"
	"io/fs"
	"log/slog"
	"strconv"
	"strings"

	"netmonitor/internal/identity"
)

type ProcessSnapshot struct {
	Kind string `json:"kind"`
	PID  uint32 `json:"pid"`
	Comm string `json:"comm"`
	ProcessRef
}

type ProcessRef struct {
	StartTicks uint64 `json:"start_ticks,omitempty"`
	ProcessKey string `json:"process_key,omitempty"`
	ParentPID  uint32 `json:"parent_pid,omitempty"`
	ParentKey  string `json:"parent_key,omitempty"`
}

func (l processIdentityLookup) key(pid uint32, ticks uint64) string {
	return (identity.Process{HostID: l.host, BootID: l.boot, PID: pid, StartTicks: ticks}).Key()
}

func (l processIdentityLookup) read(pid uint32) (ProcessSnapshot, bool) {
	id := strconv.FormatUint(uint64(pid), 10)
	raw, err := fs.ReadFile(l.root, id+"/stat")
	if err != nil {
		return ProcessSnapshot{}, false
	}
	stat := string(raw)
	comm, ticks, ok := parseProcessStat(stat, id)
	if !ok {
		return ProcessSnapshot{}, false
	}
	fields := strings.Fields(stat[strings.LastIndexByte(stat, ')')+1:])
	parent, err := strconv.ParseUint(fields[1], 10, 32)
	if err != nil {
		return ProcessSnapshot{}, false
	}
	return ProcessSnapshot{Kind: "process_snapshot", PID: pid, Comm: comm, ProcessRef: ProcessRef{StartTicks: ticks, ProcessKey: l.key(pid, ticks), ParentPID: uint32(parent)}}, true
}

// 父进程必须仍存在且早于子进程。相同滴答无法排除 PID 重用，只保留 PPID。
func (l processIdentityLookup) parent(ref *ProcessRef) {
	if ref.ParentPID == 0 {
		return
	}
	if p, ok := l.read(ref.ParentPID); ok && p.StartTicks < ref.StartTicks {
		ref.ParentKey = p.ProcessKey
	}
}

func SnapshotProcesses(ctx context.Context, emit func(ProcessSnapshot) error) error {
	l, ok := ctx.Value(processIdentityKey{}).(processIdentityLookup)
	if !ok {
		return fmt.Errorf("缺少进程启动身份")
	}
	entries, err := fs.ReadDir(l.root, ".")
	if err != nil {
		return err
	}
	for _, e := range entries {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		n, err := strconv.ParseUint(e.Name(), 10, 32)
		if err != nil || n == 0 || !e.IsDir() {
			continue
		}
		p, ok := l.read(uint32(n))
		if !ok {
			continue
		}
		l.parent(&p.ProcessRef)
		if err := emit(p); err != nil {
			return err
		}
	}
	return nil
}

func enrichProcess(ctx context.Context, e *ProcessEvent) {
	l, ok := ctx.Value(processIdentityKey{}).(processIdentityLookup)
	if !ok {
		return
	}
	if e.startNS != 0 {
		e.StartTicks = e.startNS / 10_000_000
		e.ProcessKey = l.key(e.PID, e.StartTicks)
		if e.ParentPID != 0 && e.parentNS != 0 && e.parentNS <= e.startNS {
			e.ParentKey = l.key(e.ParentPID, e.parentNS/10_000_000)
		}
		return
	}
	if p, ok := l.read(e.PID); ok && p.StartTicks < e.KernelNS/10_000_000 {
		e.ProcessRef = p.ProcessRef
		l.parent(&e.ProcessRef)
	}
}

type processReadyKey struct{}

// WatchProcessLifecycle 先挂载监听，再并发读取启动快照，避免遍历 /proc 阻塞 perf 读取。
func WatchProcessLifecycle(ctx context.Context, logger *slog.Logger, emit func(any) error) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	ready := make(chan struct{})
	done := make(chan error, 1)
	ctx = context.WithValue(ctx, processReadyKey{}, func() { close(ready) })
	go func() { done <- WatchProcesses(ctx, logger, func(e ProcessEvent) error { return emit(e) }) }()
	var watchErr error
	select {
	case <-ready:
	case watchErr = <-done:
		done = nil
	}
	if err := SnapshotProcesses(ctx, func(p ProcessSnapshot) error { return emit(p) }); err != nil {
		cancel()
		if done != nil {
			<-done
		}
		setModule(ctx, "process", "failed", err.Error())
		return err
	}
	if done != nil {
		return <-done
	}
	return watchErr
}
