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
	"runtime"
)

// WatchTCPStates 动态读取 tracepoint 格式，并在内核过滤非 TCP 事件。
func WatchTCPStates(ctx context.Context, logger *slog.Logger, emit func(TCPStateEvent) error) (result error) {
	defer func() { finishModule(ctx, "tcp_state", result) }()
	var data []byte
	var err error
	for _, root := range []string{"/sys/kernel/tracing", "/sys/kernel/debug/tracing"} {
		data, err = os.ReadFile(root + "/events/sock/inet_sock_set_state/format")
		if err == nil {
			break
		}
	}
	if err != nil {
		return fmt.Errorf("读取 TCP 状态 tracepoint: %w", err)
	}
	layout, err := parseTCPStateLayout(string(data))
	if err != nil {
		return err
	}
	// skaddr 仅在用户态生成会话 HMAC，不把内核地址直接输出到日志。
	socketOffset, err := traceField(string(data), "skaddr")
	if err != nil {
		return fmt.Errorf("读取 socket 关联字段: %w", err)
	}
	if int(socketOffset)+8 > layout.Size {
		return fmt.Errorf("socket 字段超出事件范围")
	}
	session, err := sessionFrom(ctx)
	if err != nil {
		return fmt.Errorf("创建采集会话密钥: %w", err)
	}
	secret := session.secret
	if err = rlimit.RemoveMemlock(); err != nil {
		return err
	}
	events, err := ebpf.NewMap(&ebpf.MapSpec{Name: "nm_tcp_state", Type: ebpf.PerfEventArray})
	if err != nil {
		return err
	}
	defer events.Close()
	reader, err := perf.NewReader(events, os.Getpagesize()*8)
	if err != nil {
		return err
	}
	defer reader.Close()
	// 栈上保存时间戳及最多 256 字节 tracepoint 数据，读取失败时不输出伪造事件。
	ins := asm.Instructions{asm.Mov.Reg(asm.R6, asm.R1), asm.LoadMem(asm.R0, asm.R6, int16(layout.Offset["protocol"]), asm.Byte), asm.JNE.Imm(asm.R0, 6, "exit")}
	for offset := int16(-320); offset < 0; offset += 8 {
		ins = append(ins, asm.StoreImm(asm.RFP, offset, 0, asm.DWord))
	}
	// 前 40 字节为时间、pid_tgid、uid_gid 和 comm；仅 SYN_SENT 时解释为发起者。
	ins = append(ins, asm.FnKtimeGetNs.Call(), asm.StoreMem(asm.RFP, -296, asm.R0, asm.DWord),
		asm.FnGetCurrentPidTgid.Call(), asm.StoreMem(asm.RFP, -288, asm.R0, asm.DWord),
		asm.FnGetCurrentUidGid.Call(), asm.StoreMem(asm.RFP, -280, asm.R0, asm.DWord),
		asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -272), asm.Mov.Imm(asm.R2, 16), asm.FnGetCurrentComm.Call(),
		asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -256), asm.Mov.Imm(asm.R2, int32(layout.Size)), asm.Mov.Reg(asm.R3, asm.R6), asm.FnProbeRead.Call(), asm.JNE.Imm(asm.R0, 0, "exit"))
	byteIns := tcpByteInstructions(layout, socketOffset, logger)
	if len(byteIns) == 0 {
		setModule(ctx, "tcp_bytes", "unavailable", "内核 BTF 或字节字段不可用")
	} else {
		setModule(ctx, "tcp_bytes", "active", "")
	}
	ins = append(ins, byteIns...)
	ins = append(ins, asm.Mov.Reg(asm.R1, asm.R6).WithSymbol("output"), asm.LoadMapPtr(asm.R2, events.FD()), asm.LoadImm(asm.R3, 0xffffffff, asm.DWord), asm.Mov.Reg(asm.R4, asm.RFP), asm.Add.Imm(asm.R4, -320), asm.Mov.Imm(asm.R5, int32(layout.Size+64)), asm.FnPerfEventOutput.Call(), asm.Mov.Imm(asm.R0, 0).WithSymbol("exit"), asm.Return())
	prog, err := ebpf.NewProgram(&ebpf.ProgramSpec{Name: "nm_tcp_state", Type: ebpf.TracePoint, License: "GPL", Instructions: ins})
	if err != nil {
		return fmt.Errorf("加载 TCP 状态探针: %w", err)
	}
	defer prog.Close()
	hook, err := link.Tracepoint("sock", "inet_sock_set_state", prog, nil)
	if err != nil {
		return fmt.Errorf("挂载 TCP 状态探针: %w", err)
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
	setModule(ctx, "tcp_state", "active", "")
	logger.Info("TCP 状态追踪已启动", "note", "主动连接记录 SYN_SENT 执行主体；统一网络模式可补接收证据，不代表唯一 socket 持有者")
	owners := newInitiatorCache(65536)
	var lost uint64
	defer func() { logger.Info("TCP 状态追踪已停止", "lost_samples", lost) }()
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
				counters.TCPState.Add(record.LostSamples)
			}
			session.reset()
			owners.Reset()
			lost += record.LostSamples
			logger.Warn("TCP 状态事件丢失", "lost_samples", record.LostSamples, "total_lost", lost)
			continue
		}
		if len(record.RawSample) < 64 {
			return fmt.Errorf("TCP 状态事件时间戳截断")
		}
		sample := record.RawSample[24:]
		event, err := layout.Decode(sample[40:], binary.NativeEndian.Uint64(sample))
		if err != nil {
			return err
		}
		event.SocketToken = socketToken(secret, binary.NativeEndian.Uint64(sample[40+int(socketOffset):]))
		if event.OldState == "close" && event.NewState == "syn_sent" {
			id := binary.NativeEndian.Uint64(sample[8:16])
			event.Initiator = &TCPInitiator{PID: uint32(id >> 32), TID: uint32(id), UID: uint32(binary.NativeEndian.Uint64(sample[16:24])), Comm: string(bytes.TrimRight(sample[24:40], "\x00"))}
		}
		if event.Initiator != nil && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64") {
			event.Initiator.ProcessKey = lookupProcessKey(ctx, event.Initiator.PID, event.KernelNS)
		}
		event.Bytes = decodeTCPBytes(record.RawSample[:24])
		owners.Apply(&event)
		if err = emit(event); err != nil {
			return err
		}
	}
}
