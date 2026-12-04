package collector

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// AttachTCPOwners 扫描 FD 关联 socket inode。进程退出或权限不足保留为诊断计数，不伪造归属。
// 此扫描非原子快照，不能用于稳定进程身份或短连接审计。
func AttachTCPOwners(procRoot string, rows []TCPConnection) (int, error) {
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
		pid, err := strconv.Atoi(entry.Name())
		if err != nil || !entry.IsDir() {
			continue
		}
		base := filepath.Join(procRoot, entry.Name())
		fds, err := os.ReadDir(filepath.Join(base, "fd"))
		if err != nil {
			skipped++
			continue
		}
		comm, err := os.ReadFile(filepath.Join(base, "comm"))
		if err != nil {
			skipped++
			continue
		}
		seen := map[string]bool{}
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
			for _, i := range index[inode] {
				rows[i].Owners = append(rows[i].Owners, TCPOwner{PID: pid, Comm: strings.TrimSpace(string(comm))})
			}
		}
	}
	if skipped > 0 {
		return skipped, fmt.Errorf("%d 项进程或 FD 因权限/退出竞争无法读取", skipped)
	}
	return 0, nil
}
