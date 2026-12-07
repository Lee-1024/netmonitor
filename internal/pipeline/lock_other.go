//go:build !linux

package pipeline

import (
	"fmt"
	"os"
	"path/filepath"
)

func acquireLock(dir string) (func() error, error) {
	p := filepath.Join(dir, ".lock")
	f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return nil, fmt.Errorf("spool locked; verify owner before removing stale lock: %w", e)
	}
	f.Close()
	return func() error { return os.Remove(p) }, nil
}
