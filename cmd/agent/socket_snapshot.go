package main

import (
	"context"
	"log/slog"
	"os"
	"sync/atomic"

	"netmonitor/internal/collector"
	"netmonitor/internal/pipeline"
)

// 启动时补齐 TCP 存量，后续只刷新监听端点和 UDP 套接字。
func uploadSocketSnapshots(ctx context.Context, logger *slog.Logger, client *pipeline.Client, dropped *atomic.Uint64, initial bool) {
	root := os.DirFS("/proc")
	tcp, err := collector.ReadTCPSnapshot(root)
	if err != nil {
		logger.Warn("读取 TCP 快照失败", "error", err)
	}
	rows := make([]collector.TCPConnection, 0, len(tcp))
	for _, row := range tcp {
		if initial || row.State == "listen" {
			rows = append(rows, row)
		}
	}
	udp, err := collector.ReadUDPSnapshot(root)
	if err != nil {
		logger.Warn("读取 UDP 快照失败", "error", err)
	}
	rows = append(rows, udp...)
	if len(rows) == 0 || ctx.Err() != nil {
		return
	}
	if _, err := collector.AttachTCPOwners("/proc", rows); err != nil {
		logger.Debug("快照进程归属不完整", "error", err)
	}
	for index, row := range rows {
		if ctx.Err() != nil {
			return
		}
		if err := client.Emit(row); err != nil {
			dropped.Add(uint64(len(rows) - index))
			logger.Warn("快照写入队列失败", "error", err, "remaining", len(rows)-index)
			return
		}
	}
}
