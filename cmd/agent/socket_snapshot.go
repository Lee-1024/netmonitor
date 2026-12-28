package main

import (
	"context"
	"log/slog"
	"os"
	"sync/atomic"
	"time"

	"netmonitor/internal/collector"
	"netmonitor/internal/pipeline"
)

type udpSnapshotStatus struct {
	Namespace  string                    `json:"network_namespace,omitempty"`
	SampledAt  time.Time                 `json:"sampled_at"`
	Found      int                       `json:"found"`
	Queued     int                       `json:"queued"`
	ReadFailed bool                      `json:"read_failed"`
	Endpoints  []collector.TCPConnection `json:"endpoints,omitempty"`
}

// 启动时补齐 TCP 存量，后续只刷新监听端点和 UDP 套接字。
func uploadSocketSnapshots(ctx context.Context, logger *slog.Logger, client *pipeline.Client, dropped *atomic.Uint64, initial bool) udpSnapshotStatus {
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
	namespace, _ := os.Readlink("/proc/self/ns/net")
	for i := range udp {
		udp[i].Namespace = namespace
	}
	status := udpSnapshotStatus{Namespace: namespace, SampledAt: time.Now().UTC(), Found: len(udp), ReadFailed: err != nil}
	if err != nil {
		logger.Warn("读取 UDP 快照失败", "error", err)
	}
	rows = append(udp, rows...)
	if len(rows) == 0 || ctx.Err() != nil {
		return status
	}
	if _, err := collector.AttachSocketOwners(ctx, "/proc", rows); err != nil {
		logger.Debug("快照进程归属不完整", "error", err)
	}
	// 心跳携带有界的最新快照，历史事件仍通过持久队列上报。
	for _, row := range rows[:min(status.Found, 128)] {
		row.Owners = row.Owners[:min(len(row.Owners), 8)]
		status.Endpoints = append(status.Endpoints, row)
	}
	for index, row := range rows {
		if ctx.Err() != nil {
			return status
		}
		if err := client.Emit(row); err != nil {
			dropped.Add(uint64(len(rows) - index))
			logger.Warn("快照写入队列失败", "error", err, "remaining", len(rows)-index)
			return status
		}
		if row.Kind == "udp_snapshot" {
			status.Queued++
		}
	}
	return status
}
