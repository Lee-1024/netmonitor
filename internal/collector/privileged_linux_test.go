package collector

import (
	"context"
	"log/slog"
	"os"
	"os/exec"
	"testing"
	"time"
)

func TestPrivilegedProcessLifecycle(t *testing.T) {
	if os.Getenv("NETMONITOR_PRIVILEGED") != "1" {
		t.Skip("requires dedicated Linux runner")
	}
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	ctx = WithProcessIdentity(ctx, os.DirFS("/proc"), "privileged-test")
	lookup, ok := ctx.Value(processIdentityKey{}).(processIdentityLookup)
	if !ok {
		t.Fatal("missing boot ID")
	}
	parent, ok := lookup.read(uint32(os.Getpid()))
	if !ok {
		t.Fatal("missing test process")
	}
	events := make(chan ProcessEvent, 128)
	done := make(chan error, 1)
	go func() {
		done <- WatchProcesses(ctx, slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})), func(e ProcessEvent) error {
			if e.Comm == "true" {
				select {
				case events <- e:
				case <-ctx.Done():
				}
			}
			return nil
		})
	}()
	tick := time.NewTicker(200 * time.Millisecond)
	defer tick.Stop()
	seen := map[uint32]map[string]string{}
	for {
		select {
		case err := <-done:
			t.Fatalf("collector stopped before exec and exit: %v", err)
		case <-ctx.Done():
			t.Fatal("no matching exec and exit")
		case <-tick.C:
			cmd := exec.CommandContext(ctx, "/bin/true")
			if err := cmd.Run(); err != nil {
				t.Fatal(err)
			}
			seen[uint32(cmd.Process.Pid)] = map[string]string{}
		case e := <-events:
			if pair := seen[e.PID]; pair != nil && e.PID == e.TID {
				if e.ProcessKey == "" || e.ParentKey != parent.ProcessKey {
					t.Fatalf("invalid process identity: %+v", e)
				}
				pair[e.Kind] = e.ProcessKey
				if pair["exec"] != "" && pair["exec"] == pair["process_exit"] {
					cancel()
					if err := <-done; err != nil {
						t.Fatal(err)
					}
					return
				}
			}
		}
	}
}
