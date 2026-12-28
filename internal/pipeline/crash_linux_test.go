package pipeline

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"
)

func TestQueueCrashRecovery(t *testing.T) {
	opts := func(root, url string) Options {
		return Options{ServerURL: url, AllowInsecure: true, TokenFile: filepath.Join(root, "test.token"), SpoolDir: filepath.Join(root, "spool"), HostID: "crash-test"}
	}
	if root := os.Getenv("NETMONITOR_TEST_CHILD_ROOT"); root != "" {
		c, err := New(opts(root, os.Getenv("NETMONITOR_TEST_SERVER")), nil)
		if err != nil {
			t.Fatal(err)
		}
		if err = c.Emit(map[string]string{"kind": "connection_summary"}); err != nil {
			t.Fatal(err)
		}
		// 模拟第二条记录尚未完成原子重命名。
		f, err := os.CreateTemp(c.opts.SpoolDir, ".pending-")
		if err != nil {
			t.Fatal(err)
		}
		if _, err = f.WriteString("{"); err != nil {
			t.Fatal(err)
		}
		if err = f.Sync(); err != nil {
			t.Fatal(err)
		}
		t.Fatal(c.send(t.Context()))
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "test.token"), []byte("test-only"), 0600); err != nil {
		t.Fatal(err)
	}
	attempts := make(chan []byte, 2)
	release := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Error(err)
		}
		attempts <- body
		<-release
		io.WriteString(w, `{"accepted":1}`)
	}))
	defer srv.Close()
	var released bool
	defer func() {
		if !released {
			close(release)
		}
	}()
	ctx, cancel := context.WithTimeout(t.Context(), 15*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, os.Args[0], "-test.run=^TestQueueCrashRecovery$")
	cmd.Env = append(os.Environ(), "NETMONITOR_TEST_CHILD_ROOT="+root, "NETMONITOR_TEST_SERVER="+srv.URL)
	cmd.Stderr = os.Stderr
	cmd.Stdout = os.Stdout
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	var first []byte
	select {
	case first = <-attempts:
	case <-ctx.Done():
		_ = cmd.Wait()
		t.Fatal("upload timeout")
	}
	if err := cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	if err := cmd.Wait(); err == nil {
		t.Fatal("expected SIGKILL")
	}
	close(release)
	released = true
	c, err := New(opts(root, srv.URL), nil)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	pending, _ := filepath.Glob(filepath.Join(c.opts.SpoolDir, ".pending-*"))
	if len(pending) != 0 || c.QueueStats().Events != 1 {
		t.Fatal(pending, c.QueueStats())
	}
	if err := c.send(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case second := <-attempts:
		if !bytes.Equal(first, second) || c.QueueStats().Events != 0 {
			t.Fatal("replay mismatch")
		}
	case <-ctx.Done():
		t.Fatal("retry timeout")
	}
}
