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
	if err != nil {
		return ""
	}
	_, ticks, valid := parseProcessStat(string(stat), id)
	if !valid || ticks >= eventNS/10_000_000 {
		return ""
	}
	return (identity.Process{HostID: lookup.host, BootID: lookup.boot, PID: pid, StartTicks: ticks}).Key()
}

func parseProcessStat(stat, id string) (string, uint64, bool) {
	prefix := id + " ("
	if !strings.HasPrefix(stat, prefix) {
		return "", 0, false
	}
	// comm 可以包含空格及右括号。右括号之后从 stat 的第 3 字段开始。
	end := strings.LastIndexByte(stat, ')')
	if end < len(prefix) {
		return "", 0, false
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) <= 19 {
		return "", 0, false
	}
	ticks, err := strconv.ParseUint(fields[19], 10, 64)
	return stat[len(prefix):end], ticks, err == nil
}
