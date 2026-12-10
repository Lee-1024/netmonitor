package collector

import (
	"context"
	"io/fs"
	"strconv"
	"strings"

	"netmonitor/internal/identity"
)

type processIdentityKey struct{}

type processIdentityLookup struct {
	root       fs.FS
	host, boot string
}

// WithProcessIdentity 使用宿主机 procfs 补充 TCP 事件的进程身份。
func WithProcessIdentity(ctx context.Context, root fs.FS, host string) context.Context {
	boot, err := fs.ReadFile(root, "sys/kernel/random/boot_id")
	if err != nil || host == "" || strings.TrimSpace(string(boot)) == "" {
		return ctx
	}
	return context.WithValue(ctx, processIdentityKey{}, processIdentityLookup{root, host, strings.TrimSpace(string(boot))})
}

func lookupProcessKey(ctx context.Context, pid uint32, eventNS uint64) string {
	lookup, ok := ctx.Value(processIdentityKey{}).(processIdentityLookup)
	if !ok || pid == 0 {
		return ""
	}
	id := strconv.FormatUint(uint64(pid), 10)
	stat, err := fs.ReadFile(lookup.root, id+"/stat")
	if err != nil || !strings.HasPrefix(string(stat), id+" (") {
		return ""
	}
	// comm 可以包含空格及右括号。右括号之后从 stat 的第 3 字段开始。
	end := strings.LastIndexByte(string(stat), ')')
	fields := strings.Fields(string(stat)[end+1:])
	if end < 0 || len(fields) <= 19 {
		return ""
	}
	ticks, err := strconv.ParseUint(fields[19], 10, 64)
	// amd64/arm64 procfs 使用 100 Hz。保守拒绝同一滴答或更新的进程。
	// 系统休眠使 boottime 超前于事件的 monotonic 时钟，可能使身份缺失。
	if err != nil || ticks >= eventNS/10_000_000 {
		return ""
	}
	return (identity.Process{HostID: lookup.host, BootID: lookup.boot, PID: pid, StartTicks: ticks}).Key()
}
