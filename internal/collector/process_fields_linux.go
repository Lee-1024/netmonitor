package collector

import (
	"github.com/cilium/ebpf/asm"
	"github.com/cilium/ebpf/btf"
	"log/slog"
)

// 从进程组长读取启动时间。所有内核指针只存于临时栈槽，不进入 perf 样本。
func processFields(logger *slog.Logger) asm.Instructions {
	spec, err := btf.LoadKernelSpec()
	if err != nil {
		logger.Warn("process BTF", "error", err)
		return nil
	}
	task, _ := spec.AnyTypesByName("task_struct")
	signal, _ := spec.AnyTypesByName("signal_struct")
	field := commonFieldOffset
	leader := field(task, "group_leader", 8)
	start := field(task, "start_boottime", 8)
	if start < 0 {
		start = field(task, "real_start_time", 8)
	}
	parent := field(task, "real_parent", 8)
	tgid := field(task, "tgid", 4)
	logger.Debug("process BTF fields", "leader", leader, "start", start, "parent", parent, "tgid", tgid)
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
	if sig >= 0 {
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

// 某些发行版的 BTF 含多个同名结构。仅采用所有可用定义都一致的偏移。
func commonFieldOffset(types []btf.Type, name string, size int) int32 {
	var result int32 = -1
	for _, typ := range types {
		s, ok := typ.(*btf.Struct)
		if !ok || s.Size == 0 {
			continue
		}
		off, n, err := btfField(s, name)
		if err != nil {
			continue
		}
		if n != size || off+size > int(s.Size) || (result >= 0 && int(result) != off) {
			return -1
		}
		result = int32(off)
	}
	return result
}
