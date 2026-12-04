package collector

import (
	"errors"
	"fmt"
	"os"
	"testing"
)

func TestClassifyProbe(t *testing.T) {
	unsupported := errors.New("unsupported")
	for _, tc := range []struct {
		err  error
		want string
	}{
		{nil, "supported"}, {fmt.Errorf("probe: %w", os.ErrPermission), "permission_denied"}, {unsupported, "unsupported"}, {errors.New("resource exhausted"), "error"},
	} {
		if got := classifyProbe(tc.err, unsupported); got.Status != tc.want {
			t.Fatalf("got %s want %s", got.Status, tc.want)
		}
	}
}
