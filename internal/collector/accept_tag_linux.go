//go:build linux

package collector

import (
	"encoding/binary"
	"github.com/cilium/ebpf/asm"
)

func acceptTagInstruction(tag int64) asm.Instruction {
	return asm.StoreImm(asm.RFP, -8, tag, asm.DWord)
}
func acceptSyscall(raw []byte) string {
	if len(raw) >= 96 && binary.NativeEndian.Uint64(raw[88:]) == 2 {
		return "accept4"
	}
	return "accept"
}
