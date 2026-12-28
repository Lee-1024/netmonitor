package collector

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestModuleLifecycle(t *testing.T) {
	ctx, m := WithModules(t.Context())
	for name := range moduleSpecs {
		setModule(ctx, name, "active", "")
	}
	before, overall := m.Snapshot()
	if overall != "active" {
		t.Fatal(before)
	}
	for _, tc := range []struct {
		err  error
		want string
	}{{os.ErrPermission, "permission_denied"}, {errors.ErrUnsupported, "unsupported"}, {errors.New("verifier"), "failed"}, {nil, "stopped"}} {
		err := tc.err
		if err != nil {
			err = fmt.Errorf("attach: %w", err)
		}
		finishModule(ctx, "tcp_state", err)
		states, overall := m.Snapshot()
		if overall != "degraded" || states["tcp_state"].Status != tc.want || states["tcp_state"].Impact == "" || states["tcp_bytes"].Status != "blocked" || before["tcp_state"].Status != "active" {
			t.Fatal(states)
		}
	}
}
