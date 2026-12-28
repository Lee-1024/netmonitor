//go:build linux

package collector

import (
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

// WatchProcesses 使用无需读取内核结构偏移的 helper 捕获执行/退出事件。
// 初期使用 Go 生成 BPF 指令，部署端无需 clang；后续复杂网络探针再使用 C/CO-RE。
func WatchProcesses(ctx context.Context, logger *slog.Logger, emit func(ProcessEvent) error) (result error) {
	defer func() { finishModule(ctx, "process", result) }()
	if err := rlimit.RemoveMemlock(); err != nil {
		return fmt.Errorf("调整 memlock: %w", err)
	}
	events, err := ebpf.NewMap(&ebpf.MapSpec{Name: "nm_proc_events", Type: ebpf.PerfEventArray})
	if err != nil {
		return fmt.Errorf("创建 perf map: %w", err)
	}
	defer events.Close()
	reader, err := perf.NewReader(events, os.Getpagesize()*8)
	if err != nil {
		return fmt.Errorf("创建 perf reader: %w", err)
	}
	defer reader.Close()
	fields := processFields(logger)
	for _, spec := range []struct {
		name string
		kind int32
	}{{"sched_process_exec", 1}, {"sched_process_exit", 2}} {
		prog, err := ebpf.NewProgram(&ebpf.ProgramSpec{Name: "nm_proc", Type: ebpf.TracePoint, License: "GPL", Instructions: processInstructions(events.FD(), spec.kind, fields)})
		if err != nil {
			return fmt.Errorf("加载 %s: %w", spec.name, err)
		}
		defer prog.Close()
		hook, err := link.Tracepoint("sched", spec.name, prog, nil)
		if err != nil {
			return fmt.Errorf("挂载 %s: %w", spec.name, err)
		}
		defer hook.Close()
	}
	setModule(ctx, "process", "active", "")
	if len(fields) == 0 {
		setModule(ctx, "process", "degraded", "缺少 task_struct 字段，仅按存活进程补充身份，退出按线程记录")
	}
	if ready, ok := ctx.Value(processReadyKey{}).(func()); ok {
		ready()
	}
	// 所有退出路径均终止关闭协程；取消时关闭 reader 以解除阻塞读取。
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			_ = reader.Close()
		case <-done:
		}
	}()
	logger.Info("进程事件采集已启动", "events", []string{"exec", "thread_exit", "process_exit"}, "transport", "perf_buffer")
	var lost uint64
	defer func() { logger.Info("进程事件采集已停止", "lost_samples", lost) }()
	for {
		record, err := reader.Read()
		if err != nil {
			if errors.Is(err, perf.ErrClosed) && ctx.Err() != nil {
				return nil
			}
			return fmt.Errorf("读取 perf 事件: %w", err)
		}
		if record.LostSamples > 0 {
			lost += record.LostSamples
			logger.Warn("进程事件丢失", "lost_samples", record.LostSamples, "total_lost", lost)
			continue
		}
		event, err := decodeProcessEvent(record.RawSample, binary.NativeEndian)
		if err != nil {
			return err
		}
		enrichProcess(ctx, &event)
		if err := emit(event); err != nil {
			return fmt.Errorf("输出进程事件: %w", err)
		}
	}
}

// processInstructions 使用 72 字节固定布局；全部栈内存先置零，避免向用户态泄漏未初始化内容。
func processInstructions(fd int, kind int32, fields asm.Instructions) asm.Instructions {
	ins := asm.Instructions{asm.Mov.Reg(asm.R6, asm.R1)}
	for offset := int16(-72); offset < 0; offset += 8 {
		ins = append(ins, asm.StoreImm(asm.RFP, offset, 0, asm.DWord))
	}
	ins = append(ins, asm.StoreImm(asm.RFP, -4, -1, asm.Word),
		asm.FnKtimeGetNs.Call(), asm.StoreMem(asm.RFP, -72, asm.R0, asm.DWord),
		asm.FnGetCurrentPidTgid.Call(), asm.StoreMem(asm.RFP, -64, asm.R0, asm.DWord),
		asm.FnGetCurrentUidGid.Call(), asm.StoreMem(asm.RFP, -56, asm.R0, asm.DWord),
		asm.StoreImm(asm.RFP, -48, int64(kind), asm.DWord),
		asm.Mov.Reg(asm.R1, asm.RFP), asm.Add.Imm(asm.R1, -40), asm.Mov.Imm(asm.R2, 16), asm.FnGetCurrentComm.Call())
	ins = append(ins, fields...)
	return append(ins,
		asm.Mov.Reg(asm.R1, asm.R6).WithSymbol("emit"), asm.LoadMapPtr(asm.R2, fd), asm.LoadImm(asm.R3, 0xffffffff, asm.DWord),
		asm.Mov.Reg(asm.R4, asm.RFP), asm.Add.Imm(asm.R4, -72), asm.Mov.Imm(asm.R5, 72), asm.FnPerfEventOutput.Call(),
		asm.Mov.Imm(asm.R0, 0), asm.Return())
}
