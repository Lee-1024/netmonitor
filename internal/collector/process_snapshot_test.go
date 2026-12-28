package collector

import (
	"encoding/binary"
	"fmt"
	"strings"
	"testing"
	"testing/fstest"
)

func TestProcessLifecycleIdentity(t *testing.T) {
	stat := func(pid, parent, ticks int) *fstest.MapFile {
		return &fstest.MapFile{Data: []byte(fmt.Sprintf("%d (test ) worker) S %d%s %d", pid, parent, strings.Repeat(" 0", 17), ticks))}
	}
	root := fstest.MapFS{"sys/kernel/random/boot_id": {Data: []byte("boot")}, "1/stat": stat(1, 0, 10), "42/stat": stat(42, 1, 20)}
	ctx := WithProcessIdentity(t.Context(), root, "host")
	snapshot := func() map[uint32]ProcessSnapshot {
		out := map[uint32]ProcessSnapshot{}
		if err := SnapshotProcesses(ctx, func(p ProcessSnapshot) error { out[p.PID] = p; return nil }); err != nil {
			t.Fatal(err)
		}
		return out
	}
	before := snapshot()
	if len(before) != 2 || before[42].ParentKey == "" || before[42].ParentKey != before[1].ProcessKey {
		t.Fatal(before)
	}
	delete(root, "1/stat")
	if snapshot()[42].ParentKey != "" {
		t.Fatal("missing parent")
	}
	root["1/stat"] = stat(1, 0, 30)
	if snapshot()[42].ParentKey != "" {
		t.Fatal("reused parent")
	}
	root["42/stat"] = stat(42, 1, 40)
	b := make([]byte, 72)
	order := binary.NativeEndian
	order.PutUint64(b[8:], uint64(42)<<32|43)
	order.PutUint64(b[24:], 2)
	order.PutUint64(b[48:], 200_000_000)
	order.PutUint64(b[56:], 100_000_000)
	order.PutUint32(b[64:], 1)
	for _, live := range []uint32{0, 1, 0xffffffff} {
		order.PutUint32(b[68:], live)
		e, err := decodeProcessEvent(b, order)
		if err != nil {
			t.Fatal(err)
		}
		enrichProcess(ctx, &e)
		if e.ProcessKey != before[42].ProcessKey || e.ParentKey != before[1].ProcessKey || e.ProcessKey == snapshot()[42].ProcessKey || (e.Kind == "process_exit") != (live == 0) {
			t.Fatal(e)
		}
	}
}
