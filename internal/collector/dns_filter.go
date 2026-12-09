package collector

import "golang.org/x/net/bpf"

// dnsFilter 只将 UDP 端口 53 送到用户态。DGRAM 帧从 IP 头开始。
var dnsFilter = []bpf.Instruction{
	bpf.LoadAbsolute{Off: 0, Size: 1},
	bpf.ALUOpConstant{Op: bpf.ALUOpAnd, Val: 0xf0},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x40, SkipFalse: 7},
	bpf.LoadAbsolute{Off: 9, Size: 1},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 17, SkipFalse: 13},
	bpf.LoadMemShift{Off: 0},
	bpf.LoadIndirect{Off: 0, Size: 2},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 53, SkipTrue: 9},
	bpf.LoadIndirect{Off: 2, Size: 2},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 53, SkipTrue: 7, SkipFalse: 8},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x60, SkipFalse: 7},
	bpf.LoadAbsolute{Off: 6, Size: 1},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 17, SkipFalse: 5},
	bpf.LoadAbsolute{Off: 40, Size: 2},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 53, SkipTrue: 2},
	bpf.LoadAbsolute{Off: 42, Size: 2},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 53, SkipFalse: 1},
	bpf.RetConstant{Val: 65575},
	bpf.RetConstant{Val: 0},
}
