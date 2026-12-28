package collector

import (
	"github.com/cilium/ebpf/asm"
	"github.com/cilium/ebpf/btf"
)

// 从进程组长读取启动时间。所有内核指针只存于临时栈槽，不进入 perf 样本。
func processFields() asm.Instructions {
	spec, err := btf.LoadKernelSpec()
	if err != nil {
		return nil
	}
	var task, signal *btf.Struct
	if spec.TypeByName("task_struct", &task) != nil {
		return nil
	}
	field := func(t *btf.Struct, name string, size int) int32 {
		off, n, err := btfField(t, name)
		if err != nil || n != size || off+size > int(t.Size) {
			return -1
		}
		return int32(off)
	}
	leader := field(task, "group_leader", 8)
	start := field(task, "start_boottime", 8)
	if start < 0 {
		start = field(task, "real_start_time", 8)
	}
	parent := field(task, "real_parent", 8)
	tgid := field(task, "tgid", 4)
	if leader < 0 || start < 0 || parent < 0 || tgid < 0 {
		return nil
	}
	ins := asm.Instructions{asm.FnGetCurrentTask.Call(), asm.Mov.Reg(asm.R7, asm.R0)}
	read := func(src asm.Register, off int32, dst int16, size int32) {
		ins = append(ins, asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, int32(dst)), asm.Mov.Imm(asm.R2, size), asm.Mov.Reg(asm.R3, src), asm.Add.Imm(asm.R3, off), asm.FnProbeRead.Call(), asm.JNE.Imm(asm.R0, 0, "emit"))
	}
	ptr := func(src asm.Register, off int32) {
		read(src, off, -80, 8)
		ins = append(ins, asm.LoadMem(asm.R8, asm.RFP, -80, asm.DWord), asm.JEq.Imm(asm.R8, 0, "emit"))
	}
	ptr(asm.R7, leader)
	read(asm.R8, start, -24, 8)
	sig := field(task, "signal", 8)
	if sig >= 0 && spec.TypeByName("signal_struct", &signal) == nil {
		if live := field(signal, "live", 4); live >= 0 {
			ptr(asm.R7, sig)
			read(asm.R8, live, -88, 4)
			ins = append(ins, asm.LoadMem(asm.R9, asm.RFP, -88, asm.Word), asm.StoreMem(asm.RFP, -4, asm.R9, asm.Word))
		}
	}
	ptr(asm.R7, parent)
	ptr(asm.R8, leader)
	read(asm.R8, tgid, -8, 4)
	read(asm.R8, start, -16, 8)
	return ins
}
