//go:build linux

package collector

import (
	"context"
	"errors"
	"fmt"
	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/link"
	"github.com/cilium/ebpf/perf"
	"github.com/cilium/ebpf/rlimit"
	"log/slog"
	"os"
)

// WatchAccepts 分别接入 accept/accept4 返回点；进程和新 FD 来自同一个内核事件。
// 此事件包含 Unix socket，未获得 socket 类型前不标注为 TCP。
func WatchAccepts(ctx context.Context, logger *slog.Logger, emit func(AcceptEvent) error) error {
	if err := rlimit.RemoveMemlock(); err != nil {
		return err
	}
	events, err := ebpf.NewMap(&ebpf.MapSpec{Name: "nm_accept", Type: ebpf.PerfEventArray})
	if err != nil {
		return err
	}
	defer events.Close()
	reader, err := perf.NewReader(events, os.Getpagesize()*8)
	if err != nil {
		return err
	}
	defer reader.Close()
	for i, name := range []string{"accept", "accept4"} {
		var data []byte
		for _, root := range []string{"/sys/kernel/tracing", "/sys/kernel/debug/tracing"} {
			data, err = os.ReadFile(root + "/events/syscalls/sys_exit_" + name + "/format")
			if err == nil {
				break
			}
		}
		if err != nil {
			return fmt.Errorf("读取 %s tracepoint: %w", name, err)
		}
		offset, err := traceField(string(data), "ret")
		if err != nil {
			return err
		}
		ins := connectInstructions(events.FD(), false, map[string]int16{"ret": offset})
		// 返回事件未使用 sockaddr 区域，末尾放置来源标签；不要依赖 perf CPU 区分来源。
		// 在最终输出段之前插入常量写入，记录第 88 字节（栈偏移 -8）。
		output := len(ins) - 9
		tagged := append(ins[:output:output], acceptTagInstruction(int64(i+1)))
		tagged = append(tagged, ins[output:]...)
		prog, err := ebpf.NewProgram(&ebpf.ProgramSpec{Name: "nm_accept", Type: ebpf.TracePoint, License: "GPL", Instructions: tagged})
		if err != nil {
			return fmt.Errorf("加载 %s: %w", name, err)
		}
		defer prog.Close()
		hook, err := link.Tracepoint("syscalls", "sys_exit_"+name, prog, nil)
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
	logger.Info("入站接收调用追踪已启动", "note", "记录接收进程和新 FD；端点及 TCP 状态尚未关联")
	var lost uint64
	defer func() { logger.Info("入站接收调用追踪已停止", "lost_samples", lost) }()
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
			logger.Warn("accept 事件丢失", "lost_samples", record.LostSamples, "total_lost", lost)
			continue
		}
		event, err := decodeAccept(record.RawSample)
		if err != nil {
			return err
		}
		event.Syscall = acceptSyscall(record.RawSample)
		if err = emit(event); err != nil {
			return err
		}
	}
}
