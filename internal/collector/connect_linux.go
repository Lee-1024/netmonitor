//go:build linux

package collector

import (
	"context"
	"errors"
	"fmt"
	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/asm"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/perf"
	"github.com/cilium/ebpf/rlimit"
	"log/slog"
	"os"
	"path/filepath"
)

// WatchConnects 采集系统调用边界，先解决短命进程目标地址可见性。
// 不读取易变的 sock 结构，不把 connect 返回等价为完整 TCP 状态机。
func WatchConnects(ctx context.Context, logger *slog.Logger, emit func(ConnectEvent) error) error {
	layouts := make([]map[string]int16, 2)
	for i, name := range []string{"sys_enter_connect", "sys_exit_connect"} {
		var data []byte
		var err error
		for _, root := range []string{"/sys/kernel/tracing", "/sys/kernel/debug/tracing"} {
			data, err = os.ReadFile(filepath.Join(root, "events/syscalls", name, "format"))
			if err == nil {
				break
			}
		}
		if err != nil {
			return fmt.Errorf("读取 %s 格式: %w", name, err)
		}
		names := []string{"fd", "uservaddr", "addrlen"}
		if i == 1 {
			names = []string{"ret"}
		}
		layouts[i] = map[string]int16{}
		for _, field := range names {
			offset, err := traceField(string(data), field)
			if err != nil {
				return fmt.Errorf("%s: %w", name, err)
			}
			layouts[i][field] = offset
		}
	}
	if err := rlimit.RemoveMemlock(); err != nil {
		return fmt.Errorf("调整 memlock: %w", err)
	}
	events, err := ebpf.NewMap(&ebpf.MapSpec{Name: "nm_connect", Type: ebpf.PerfEventArray})
	if err != nil {
		return err
	}
	defer events.Close()
	reader, err := perf.NewReader(events, os.Getpagesize()*8)
	if err != nil {
		return err
	}
	defer reader.Close()
	for i, name := range []string{"sys_enter_connect", "sys_exit_connect"} {
		prog, err := ebpf.NewProgram(&ebpf.ProgramSpec{Name: "nm_connect", Type: ebpf.TracePoint, License: "GPL", Instructions: connectInstructions(events.FD(), i == 0, layouts[i])})
		if err != nil {
			return fmt.Errorf("加载 %s: %w", name, err)
		}
		defer prog.Close()
		hook, err := link.Tracepoint("syscalls", name, prog, nil)
		if err != nil {
			return fmt.Errorf("挂载 %s: %w", name, err)
		}
		defer hook.Close()
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = reader.Close()
		case <-done:
		}
	}()
	logger.Info("connect 实时追踪已启动", "transport", "perf_buffer", "note", "包含 TCP/UDP connect；不包含 accept 或最终异步连接结果")
	var lost uint64
	defer func() { logger.Info("connect 实时追踪已停止", "lost_samples", lost) }()
	for {
		record, err := reader.Read()
		if err != nil {
			if errors.Is(err, perf.ErrClosed) && ctx.Err() != nil {
				return nil
			}
			return err
		}
		if record.LostSamples > 0 {
			lost += record.LostSamples
			logger.Warn("connect 事件丢失", "lost_samples", record.LostSamples, "total_lost", lost)
			continue
		}
		event, err := decodeConnect(record.RawSample)
		if err != nil {
			return err
		}
		if err = emit(event); err != nil {
			return err
		}
	}
}

// 固定布局 96 字节：时间/身份/UID/类型/FD或返回值/读地址状态/comm/sockaddr。
func connectInstructions(fd int, enter bool, offsets map[string]int16) asm.Instructions {
	ins := asm.Instructions{asm.Mov.Reg(asm.R6, asm.R1)}
	for offset := int16(-96); offset < 0; offset += 8 {
		ins = append(ins, asm.StoreImm(asm.RFP, offset, 0, asm.DWord))
	}
	ins = append(ins, asm.FnKtimeGetNs.Call(), asm.StoreMem(asm.RFP, -96, asm.R0, asm.DWord), asm.FnGetCurrentPidTgid.Call(), asm.StoreMem(asm.RFP, -88, asm.R0, asm.DWord), asm.FnGetCurrentUidGid.Call(), asm.StoreMem(asm.RFP, -80, asm.R0, asm.DWord), asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -48), asm.Mov.Imm(asm.R2, 16), asm.FnGetCurrentComm.Call())
	if enter {
		ins = append(ins, asm.StoreImm(asm.RFP, -72, 1, asm.DWord), asm.LoadMem(asm.R0, asm.R6, offsets["fd"], asm.DWord), asm.StoreMem(asm.RFP, -64, asm.R0, asm.DWord),
			// 先只读取地址族；AF_UNSPEC 的合法地址长度可以仅为两个字节。
			asm.StoreImm(asm.RFP, -56, -1, asm.DWord), asm.LoadMem(asm.R7, asm.R6, offsets["addrlen"], asm.DWord), asm.JLT.Imm(asm.R7, 2, "output"),
			asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -32), asm.Mov.Imm(asm.R2, 2), asm.LoadMem(asm.R3, asm.R6, offsets["uservaddr"], asm.DWord), asm.FnProbeRead.Call(), asm.StoreMem(asm.RFP, -56, asm.R0, asm.DWord), asm.JNE.Imm(asm.R0, 0, "output"),
			asm.LoadMem(asm.R0, asm.RFP, -32, asm.Half), asm.JNE.Imm(asm.R0, 2, "ipv6"),
			asm.StoreImm(asm.RFP, -56, -1, asm.DWord), asm.JLT.Imm(asm.R7, 16, "output"),
			asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -32), asm.Mov.Imm(asm.R2, 16), asm.LoadMem(asm.R3, asm.R6, offsets["uservaddr"], asm.DWord), asm.FnProbeRead.Call(), asm.StoreMem(asm.RFP, -56, asm.R0, asm.DWord), asm.Ja.Label("output"),
			// IPv6 sockaddr 至少 28 字节，第二次读取失败仍保留状态，禁止输出伪造地址。
			asm.LoadMem(asm.R0, asm.RFP, -32, asm.Half).WithSymbol("ipv6"), asm.JNE.Imm(asm.R0, 10, "output"), asm.StoreImm(asm.RFP, -56, -1, asm.DWord), asm.JLT.Imm(asm.R7, 28, "output"),
			asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -32), asm.Mov.Imm(asm.R2, 28), asm.LoadMem(asm.R3, asm.R6, offsets["uservaddr"], asm.DWord), asm.FnProbeRead.Call(), asm.StoreMem(asm.RFP, -56, asm.R0, asm.DWord))
	} else {
		ins = append(ins, asm.StoreImm(asm.RFP, -72, 2, asm.DWord), asm.LoadMem(asm.R0, asm.R6, offsets["ret"], asm.DWord), asm.StoreMem(asm.RFP, -64, asm.R0, asm.DWord))
	}
	return append(ins, asm.Mov.Reg(asm.R1, asm.R6).WithSymbol("output"), asm.LoadMapPtr(asm.R2, fd), asm.LoadImm(asm.R3, 0xffffffff, asm.DWord), asm.Mov.Reg(asm.R4, asm.RFP), asm.Add.Imm(asm.R4, -96), asm.Mov.Imm(asm.R5, 96), asm.FnPerfEventOutput.Call(), asm.Mov.Imm(asm.R0, 0), asm.Return())
}
