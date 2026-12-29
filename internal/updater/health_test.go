package updater

import (
	"context"
	"errors"
	"testing"
	"time"
)

type restartingService struct {
	fakeService
	calls   int
	restart bool
}

func (s *restartingService) Invocation(context.Context, string) (string, error) {
	s.calls++
	if s.restart && s.calls > 1 {
		return "new", nil
	}
	return "current", nil
}

func TestRemoteConfirmation(t *testing.T) {
	item := Manifest{Version: "v2", ID: "task"}
	for _, reason := range []string{"offline", "old instance", "old version", "probe", "restart", "healthy"} {
		t.Run(reason, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), time.Second)
			defer stop()
			s := &restartingService{restart: reason == "restart"}
			m := Manager{Service: s, ConfirmRemote: func(context.Context, string, string) error { return nil }, Query: func(ctx context.Context, id string) (Health, error) {
				if id != "task" {
					t.Fatal(id)
				}
				h := Health{Ready: true, Invocation: "current", Version: "v2"}
				switch reason {
				case "offline":
					stop()
					return Health{}, errors.New("unavailable")
				case "old instance":
					h.Invocation = "previous"
				case "old version":
					h.Version = "v1"
				case "probe":
					h.Ready = false
					h.Reason = "tcp_state"
				case "healthy":
					return h, nil
				}
				if reason != "healthy" && reason != "restart" {
					stop()
				}
				return h, nil
			}}
			err := m.confirm(ctx, item, "agent", time.Millisecond)
			if (err == nil) != (reason == "healthy") {
				t.Fatal(err)
			}
			if reason != "healthy" && reason != "restart" && s.calls != 1 {
				t.Fatal("unexpected local confirmation")
			}
		})
	}
}
