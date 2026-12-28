//go:build linux

package collector

import (
	"bytes"
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/asm"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/perf"
	"github.com/cilium/ebpf/rlimit"
	"log/slog"
	"os"
)

// WatchTCPAccepts 在 inet_csk_accept 返回时读 socket，避免 FD 复用和 /proc 查询竞争。
func WatchTCPAccepts(ctx context.Context, logger *slog.Logger, emit func(TCPAcceptEvent) error) (result error) {
	defer func() { finishModule(ctx, "tcp_accept", result) }()
	session, err := sessionFrom(ctx)
	if err != nil {
		return err
	}
	layout, base, ret, err := loadSocketLayout()
	if err != nil {
		return err
	}
	if err = rlimit.RemoveMemlock(); err != nil {
		return err
	}
	events, err := ebpf.NewMap(&ebpf.MapSpec{Name: "nm_tcp_accept", Type: ebpf.PerfEventArray})
	if err != nil {
		return err
	}
	defer events.Close()
	reader, err := perf.NewReader(events, os.Getpagesize()*8)
	if err != nil {
		return err
	}
	defer reader.Close()
	ins := asm.Instructions{asm.Mov.Reg(asm.R6, asm.R1), asm.LoadMem(asm.R7, asm.R6, int16(ret), asm.DWord), asm.JEq.Imm(asm.R7, 0, "exit"), asm.LoadImm(asm.R0, -4095, asm.DWord), asm.JGE.Reg(asm.R7, asm.R0, "exit")}
	for offset := int16(-304); offset < 0; offset += 8 {
		ins = append(ins, asm.StoreImm(asm.RFP, offset, 0, asm.DWord))
	}
	// 额外头部保存新 socket 指针，只用于生成 HMAC，不直接对外输出。
	ins = append(ins, asm.StoreMem(asm.RFP, -304, asm.R7, asm.DWord))
	ins = append(ins, asm.FnKtimeGetNs.Call(), asm.StoreMem(asm.RFP, -296, asm.R0, asm.DWord), asm.FnGetCurrentPidTgid.Call(), asm.StoreMem(asm.RFP, -288, asm.R0, asm.DWord), asm.FnGetCurrentUidGid.Call(), asm.StoreMem(asm.RFP, -280, asm.R0, asm.DWord), asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -272), asm.Mov.Imm(asm.R2, 16), asm.FnGetCurrentComm.Call(), asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -256), asm.Mov.Imm(asm.R2, int32(layout.Size)), asm.Mov.Reg(asm.R3, asm.R7), asm.Add.Imm(asm.R3, int32(base)), asm.FnProbeRead.Call(), asm.JNE.Imm(asm.R0, 0, "exit"), asm.Mov.Reg(asm.R1, asm.R6), asm.LoadMapPtr(asm.R2, events.FD()), asm.LoadImm(asm.R3, 0xffffffff, asm.DWord), asm.Mov.Reg(asm.R4, asm.RFP), asm.Add.Imm(asm.R4, -304), asm.Mov.Imm(asm.R5, int32(layout.Size+48)), asm.FnPerfEventOutput.Call(), asm.Mov.Imm(asm.R0, 0).WithSymbol("exit"), asm.Return())
	prog, err := ebpf.NewProgram(&ebpf.ProgramSpec{Name: "nm_tcp_accept", Type: ebpf.Kprobe, License: "GPL", Instructions: ins})
	if err != nil {
		return fmt.Errorf("加载 TCP accept 探针: %w", err)
	}
	defer prog.Close()
	hook, err := link.Kretprobe("inet_csk_accept", prog, nil)
	if err != nil {
		return fmt.Errorf("挂载 inet_csk_accept: %w", err)
	}
	defer hook.Close()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = reader.Close()
		case <-done:
		}
	}()
	setModule(ctx, "tcp_accept", "active", "")
	logger.Info("TCP 接收端点追踪已启动", "layout_source", "kernel_btf", "note", "内核返回新 socket，尚未关联 syscall FD 或 TCP 状态")
	var lost uint64
	defer func() { logger.Info("TCP 接收端点追踪已停止", "lost_samples", lost) }()
	for {
		record, err := reader.Read()
		if err != nil {
			if errors.Is(err, perf.ErrClosed) && ctx.Err() != nil {
				return nil
			}
			return err
		}
		if record.LostSamples > 0 {
			if counters, ok := ctx.Value(lossCountersKey{}).(*LossCounters); ok {
				counters.TCPAccept.Add(record.LostSamples)
			}
			session.reset()
			lost += record.LostSamples
			logger.Warn("TCP 接收事件丢失", "lost_samples", record.LostSamples, "total_lost", lost)
			continue
		}
		if len(record.RawSample) < 48 {
			return fmt.Errorf("TCP accept 扩展头截断")
		}
		token := socketToken(session.secret, binary.NativeEndian.Uint64(record.RawSample))
		raw := record.RawSample[8:]
		if len(raw) < 40 {
			return fmt.Errorf("TCP accept 事件截断")
		}
		local, remote, err := layout.endpoints(raw[40:])
		if err != nil {
			return err
		}
		id := binary.NativeEndian.Uint64(raw[8:])
		e := TCPAcceptEvent{Kind: "tcp_accept", KernelNS: binary.NativeEndian.Uint64(raw), PID: uint32(id >> 32), TID: uint32(id), UID: uint32(binary.NativeEndian.Uint64(raw[16:])), Comm: string(bytes.TrimRight(raw[24:40], "\x00")), Protocol: "tcp", Local: local, Remote: remote, Status: "socket_accepted"}
		e.SocketToken = token
		e.ProcessKey = lookupProcessKey(ctx, e.PID, e.KernelNS)
		if err = emit(e); err != nil {
			return err
		}
	}
}
