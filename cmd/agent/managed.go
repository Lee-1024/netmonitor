package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"netmonitor/internal/buildinfo"
	"netmonitor/internal/collector"
	"netmonitor/internal/pipeline"
	"os"
	"runtime"
	"sync/atomic"
	"time"
)

// runManaged 把真实采集接入持久队列；上传失败不停止采集，磁盘满时计数并限频报告。
func runManaged(parent context.Context, logger *slog.Logger, opts pipeline.Options) error {
	env := collector.ProbeEnvironment(runtime.GOOS, runtime.GOARCH, os.DirFS("/"))
	opts.Version = buildinfo.Version
	opts.Kernel = env.KernelRelease
	client, err := pipeline.New(opts, logger)
	if err != nil {
		return err
	}
	defer client.Close()
	var dropped atomic.Uint64
	// 补充启动前已有连接；来源标记为快照，绝不伪造建立时间或方向。
	if runtime.GOOS == "linux" {
		rows, err := collector.ReadTCPSnapshot(os.DirFS("/proc"))
		if err != nil {
			logger.Warn("启动 TCP 存量读取失败", "error", err)
		} else {
			if _, err = collector.AttachTCPOwners("/proc", rows); err != nil {
				logger.Warn("启动存量归属不完整", "error", err)
			}
			processed := 0
			for i, row := range rows {
				if err = client.Emit(row); err != nil {
					dropped.Add(uint64(len(rows) - i))
					logger.Warn("启动存量上报队列写入失败", "error", err)
					break
				}
				processed++
			}
			logger.Info("启动存量快照已处理", "connections", len(rows), "queued", processed, "dropped", len(rows)-processed, "scope", "当前网络命名空间")
		}
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	loss := &collector.LossCounters{}
	ctx = collector.WithLossCounters(ctx, loss)
	results := make(chan error, 3)
	go func() { results <- client.Run(ctx) }()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			meta := map[string]any{"environment": env, "collection_mode": "tcp_preview", "dropped_queue_events": dropped.Load(), "limitations": []string{"TCP 采集试用；UDP/DNS/HTTP/gRPC 尚未接入", "perf 计数不覆盖所有探针输出失败"}}
			meta["tcp_state_lost_samples"] = loss.TCPState.Load()
			meta["tcp_accept_lost_samples"] = loss.TCPAccept.Load()
			if err := client.Heartbeat(ctx, meta); err != nil && ctx.Err() == nil {
				logger.Warn("心跳上报失败", "error", err)
			}
			select {
			case <-ctx.Done():
				results <- nil
				return
			case <-ticker.C:
			}
		}
	}()
	go func() {
		filter, _ := collector.NewTCPFilter("", 0, "")
		results <- collector.WatchNetwork(ctx, logger, filter, func(event any) error {
			if err := client.Emit(event); err != nil {
				if errors.Is(err, pipeline.ErrCapacity) {
					n := dropped.Add(1)
					if n == 1 || n%1000 == 0 {
						logger.Warn("持久队列已满，采集事件被丢弃", "dropped_total", n)
					}
					return nil
				}
				return fmt.Errorf("持久化采集事件: %w", err)
			}
			return nil
		})
	}()
	first := <-results
	cancel()
	for i := 0; i < 2; i++ {
		err := <-results
		if first == nil && !errors.Is(err, context.Canceled) {
			first = err
		}
	}
	if errors.Is(first, context.Canceled) {
		return nil
	}
	return first
}
