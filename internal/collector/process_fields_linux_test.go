package collector

import (
	"github.com/cilium/ebpf/btf"
	"testing"
)

func TestDuplicateTaskLayouts(t *testing.T) {
	task := func(offset btf.Bits) *btf.Struct {
		return &btf.Struct{Name: "task_struct", Size: 32, Members: []btf.Member{{Name: "tgid", Type: &btf.Int{Size: 4}, Offset: offset}}}
	}
	types := []btf.Type{task(64), task(64), &btf.Fwd{Name: "task_struct"}}
	if commonFieldOffset(types, "tgid", 4) != 8 {
		t.Fatal("identical definitions")
	}
	if commonFieldOffset(append(types, task(96)), "tgid", 4) != -1 {
		t.Fatal("ambiguous layout")
	}
}
