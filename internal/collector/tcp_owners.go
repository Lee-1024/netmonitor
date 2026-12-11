package collector

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"netmonitor/internal/identity"
)

// AttachTCPOwners 扫描 FD 关联 socket inode。进程退出或权限不足保留为诊断计数，不伪造归属。
func AttachTCPOwners(procRoot string, rows []TCPConnection) (int, error) {
	return AttachSocketOwners(context.Background(), procRoot, rows)
}

// AttachSocketOwners 在扫描 FD 前后校验进程启动时间。归属仍是快照证据。
func AttachSocketOwners(ctx context.Context, procRoot string, rows []TCPConnection) (int, error) {
	lookup, _ := ctx.Value(processIdentityKey{}).(processIdentityLookup)
	entries, err := os.ReadDir(procRoot)
	if err != nil {
		return 0, err
	}
	index := map[string][]int{}
	for i, row := range rows {
		if row.Inode != "0" {
			index[row.Inode] = append(index[row.Inode], i)
		}
	}
	skipped := 0
	for _, entry := range entries {
		pid, err := strconv.ParseUint(entry.Name(), 10, 32)
		if err != nil || !entry.IsDir() {
			continue
		}
		base := filepath.Join(procRoot, entry.Name())
		before, err := os.ReadFile(filepath.Join(base, "stat"))
		_, ticks, valid := parseProcessStat(string(before), entry.Name())
		if err != nil || !valid {
			skipped++
			continue
		}
		fds, err := os.ReadDir(filepath.Join(base, "fd"))
		if err != nil {
			skipped++
			continue
		}
		seen := map[string]bool{}
		var matched []int
		for _, fd := range fds {
			target, err := os.Readlink(filepath.Join(base, "fd", fd.Name()))
			if err != nil {
				skipped++
				continue
			}
			if !strings.HasPrefix(target, "socket:[") || !strings.HasSuffix(target, "]") {
				continue
			}
			inode := strings.TrimSuffix(strings.TrimPrefix(target, "socket:["), "]")
			if seen[inode] {
				continue
			}
			seen[inode] = true
			matched = append(matched, index[inode]...)
		}
		if len(matched) == 0 {
			continue
		}
		after, err := os.ReadFile(filepath.Join(base, "stat"))
		comm, finalTicks, valid := parseProcessStat(string(after), entry.Name())
		if err != nil || !valid || finalTicks != ticks {
			skipped++
			continue
		}
		owner := TCPOwner{PID: int(pid), Comm: comm}
		if lookup.host != "" && lookup.boot != "" {
			owner.ProcessKey = (identity.Process{HostID: lookup.host, BootID: lookup.boot, PID: uint32(pid), StartTicks: ticks}).Key()
		}
		for _, i := range matched {
			rows[i].Owners = append(rows[i].Owners, owner)
		}
	}
	if skipped > 0 {
		return skipped, fmt.Errorf("%d 项进程或 FD 因权限/退出竞争无法读取", skipped)
	}
	return 0, nil
}
