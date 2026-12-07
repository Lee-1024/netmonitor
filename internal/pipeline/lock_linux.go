//go:build linux

package pipeline

import (
	"fmt"
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
)

// 内核锁在进程退出时自动释放，锁文件保持不变以避免 inode 竞争。
func acquireLock(dir string) (func() error, error) {
	f, e := os.OpenFile(filepath.Join(dir, ".lock"), os.O_CREATE|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = unix.Flock(int(f.Fd()), unix.LOCK_EX|unix.LOCK_NB); e != nil {
		f.Close()
		return nil, fmt.Errorf("spool locked: %w", e)
	}
	return f.Close, nil
}
