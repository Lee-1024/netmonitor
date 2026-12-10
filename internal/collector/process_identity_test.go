package collector

import (
	"context"
	"strings"
	"testing"
	"testing/fstest"

	"netmonitor/internal/identity"
)

func TestProcessIdentityRejectsLaterPIDReuse(t *testing.T) {
	root := fstest.MapFS{
		"sys/kernel/random/boot_id": {Data: []byte("boot\n")},
		"42/stat":                   {Data: []byte("42 (name ) part) S" + strings.Repeat(" 0", 18) + " 100 0")},
	}
	ctx := WithProcessIdentity(context.Background(), root, "host")
	want := (identity.Process{HostID: "host", BootID: "boot", PID: 42, StartTicks: 100}).Key()
	if got := lookupProcessKey(ctx, 42, 1_020_000_000); got != want {
		t.Fatalf("进程键不匹配: %s", got)
	}
	if got := lookupProcessKey(ctx, 42, 1_000_000_000); got != "" {
		t.Fatal("同一时钟滴答内的身份存在歧义")
	}
	root["42/stat"].Data = []byte("42 (reused) S" + strings.Repeat(" 0", 18) + " 103 0")
	if got := lookupProcessKey(ctx, 42, 1_020_000_000); got != "" {
		t.Fatal("事件发生后启动的进程不得获得归属")
	}
}
