package pipeline

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

func TestSpoolSelfCheck(t *testing.T) {
	dir := t.TempDir()
	o := Options{ServerURL: "https://example.test", TokenFile: filepath.Join(dir, "token"), SpoolDir: filepath.Join(dir, "queue")}
	if err := os.WriteFile(o.TokenFile, []byte("test"), 0600); err != nil {
		t.Fatal(err)
	}
	c, err := New(o, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	if err = c.Emit(map[string]string{"kind": "exec"}); err != nil {
		t.Fatal(err)
	}
	before := c.QueueStats()
	if err = c.CheckSpool(); err != nil || before != c.QueueStats() {
		t.Fatal(err, c.QueueStats())
	}
	if pending, _ := filepath.Glob(filepath.Join(o.SpoolDir, ".pending-*")); len(pending) != 0 {
		t.Fatal(pending)
	}
	c.opts.MaxSpoolBytes = before.Bytes
	if !errors.Is(c.CheckSpool(), ErrCapacity) {
		t.Fatal("full queue accepted")
	}
	c.opts.MaxSpoolBytes = before.Limit
	c.opts.SpoolDir = filepath.Join(dir, "missing")
	if c.CheckSpool() == nil {
		t.Fatal("missing spool accepted")
	}
}
