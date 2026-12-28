package collector

import (
	"log/slog"

	"github.com/cilium/ebpf/asm"
	"github.com/cilium/ebpf/btf"
)

func tcpByteInstructions(layout tcpStateLayout, socketOffset int16, logger *slog.Logger) asm.Instructions {
	spec, err := btf.LoadKernelSpec()
	var socket *btf.Struct
	if err == nil {
		err = spec.TypeByName("tcp_sock", &socket)
	}
	if err != nil {
		logger.Warn("TCP 字节计数不可用", "error", err)
		return nil
	}
	sent, sentSize, sentErr := btfField(socket, "bytes_sent")
	received, receivedSize, receivedErr := btfField(socket, "bytes_received")
	if sentErr != nil || receivedErr != nil || sentSize != 8 || receivedSize != 8 || sent+8 > int(socket.Size) || received+8 > int(socket.Size) {
		logger.Warn("当前内核缺少支持的 TCP 字节计数字段")
		return nil
	}
	// CLOSE 状态在 socket 释放之前触发。两次读取均成功才写入有效标记。
	instructions := asm.Instructions{
		asm.LoadMem(asm.R0, asm.R6, int16(layout.Offset["newstate"]), asm.Word),
		asm.JNE.Imm(asm.R0, 7, "output"),
		asm.LoadMem(asm.R7, asm.R6, socketOffset, asm.DWord),
		asm.JEq.Imm(asm.R7, 0, "output"),
	}
	for _, field := range []struct{ stack, offset int32 }{{-320, int32(sent)}, {-312, int32(received)}} {
		instructions = append(instructions,
			asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, field.stack),
			asm.Mov.Imm(asm.R2, 8), asm.Mov.Reg(asm.R3, asm.R7), asm.Add.Imm(asm.R3, field.offset),
			asm.FnProbeRead.Call(), asm.JNE.Imm(asm.R0, 0, "output"),
		)
	}
	instructions = append(instructions, asm.StoreImm(asm.RFP, -304, 1, asm.Word))
	if off, size, err := btfField(socket, "total_retrans"); err == nil && size == 4 && off+4 <= int(socket.Size) {
		instructions = append(instructions, asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -300),
			asm.Mov.Imm(asm.R2, 4), asm.Mov.Reg(asm.R3, asm.R7), asm.Add.Imm(asm.R3, int32(off)),
			asm.FnProbeRead.Call(), asm.JNE.Imm(asm.R0, 0, "output"), asm.StoreImm(asm.RFP, -304, 3, asm.Word))
	}
	return instructions
}
