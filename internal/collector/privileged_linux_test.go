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
	events := make(chan ProcessEvent, 128)
	done := make(chan error, 1)
	go func() {
		done <- WatchProcesses(ctx, slog.Default(), func(e ProcessEvent) error {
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
	seen := map[uint32]map[string]bool{}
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
			seen[uint32(cmd.Process.Pid)] = map[string]bool{}
		case e := <-events:
			if pair := seen[e.PID]; pair != nil && e.PID == e.TID {
				pair[e.Kind] = true
				if pair["exec"] && pair["thread_exit"] {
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
