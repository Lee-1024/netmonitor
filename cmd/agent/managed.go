package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/url"
	"netmonitor/internal/buildinfo"
	"netmonitor/internal/collector"
	"netmonitor/internal/pipeline"
	"os"
	"reflect"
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
	agentConfig, err := pipeline.LoadAgentConfig(opts.ConfigFile)
	if err != nil {
		return err
	}
	var policy collector.HTTPPolicy
	policy.Desired.Store(&agentConfig)
	var dropped atomic.Uint64
	var udpSnapshot atomic.Pointer[udpSnapshotStatus]
	var dnsActive atomic.Bool
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	ctx, modules := collector.WithModules(ctx)
	features := collector.ProbeFeatures()
	dnsCache := collector.NewDNSCache()
	ctx = collector.WithDNSCache(ctx, dnsCache)
	if runtime.GOOS == "linux" && (runtime.GOARCH == "amd64" || runtime.GOARCH == "arm64") {
		ctx = collector.WithProcessIdentity(ctx, os.DirFS("/proc"), opts.HostID)
	}
	loss := &collector.LossCounters{}
	ctx = collector.WithLossCounters(ctx, loss)
	ctx = collector.WithPolicy(ctx, &policy)
	var requests, responses atomic.Uint64
	excludeHost := ""
	if u, err := url.Parse(opts.ServerURL); err == nil && u.Scheme == "http" {
		excludeHost = u.Host
		logger.Info("HTTP 预览排除管理端 Host", "host", excludeHost)
	}
	{
		ctx = collector.WithHTTPPreview(ctx, excludeHost, func(event collector.HTTPPreview) error {
			if event.Kind == "http_response" {
				responses.Add(1)
			} else {
				requests.Add(1)
			}
			err := client.Emit(event)
			if errors.Is(err, pipeline.ErrCapacity) {
				dropped.Add(1)
				return nil
			}
			return err
		})
	}
	processDone := make(chan struct{})
	go func() {
		defer close(processDone)
		if runtime.GOOS != "linux" {
			return
		}
		err := collector.WatchProcessLifecycle(ctx, logger, func(event any) error {
			err := client.Emit(event)
			if errors.Is(err, pipeline.ErrCapacity) {
				dropped.Add(1)
				return nil
			}
			return err
		})
		if err != nil && ctx.Err() == nil {
			logger.Warn("进程事件采集停止", "error", err)
		}
	}()
	dnsDone := make(chan struct{})
	go func() {
		defer close(dnsDone)
		defer dnsActive.Store(false)
		if runtime.GOOS != "linux" {
			return
		}
		err := collector.WatchDNS(ctx, func() {
			dnsActive.Store(true)
			logger.Info("UDP DNS 采集已启动", "http_preview_active", policy.Active.Load().HTTP.Enabled)
		}, func(event collector.DNSPacket) error {
			dnsCache.Observe(event)
			err := client.Emit(event)
			if errors.Is(err, pipeline.ErrCapacity) {
				dropped.Add(1)
				return nil
			}
			return err
		}, func(event collector.UDPFlow) error {
			addUDPOwnerEvidence(&event, udpSnapshot.Load())
			err := client.Emit(event)
			if errors.Is(err, pipeline.ErrCapacity) {
				dropped.Add(1)
				return nil
			}
			return err
		})
		if err != nil && ctx.Err() == nil {
			logger.Warn("UDP DNS 采集停止", "error", err)
		}
	}()
	results := make(chan error, 4)
	go func() { results <- client.Run(ctx) }()
	go func() {
		defer func() { results <- nil }()
		if runtime.GOOS != "linux" {
			return
		}
		ticker := time.NewTicker(5 * time.Minute)
		defer ticker.Stop()
		status := uploadSocketSnapshots(ctx, logger, client, &dropped, true)
		udpSnapshot.Store(&status)
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				status := uploadSocketSnapshots(ctx, logger, client, &dropped, false)
				udpSnapshot.Store(&status)
			}
		}
	}()
	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		var interfaces interfaceSampler
		var tcp, udp, udp6 protocolSampler
		for {
			poll, stop := context.WithTimeout(ctx, 5*time.Second)
			remote, fetchErr := client.FetchAgentConfig(poll)
			stop()
			current := policy.Desired.Load()
			if fetchErr != nil {
				logger.Warn("拉取配置失败，保留当前配置", "error", fetchErr)
			} else if remote.Version > 0 && remote.Version >= current.Version && !reflect.DeepEqual(remote, *current) {
				if err := pipeline.SaveAgentConfig(opts.ConfigFile, remote); err != nil {
					logger.Error("配置保存失败，保留当前配置", "error", err)
				} else {
					policy.Desired.Store(&remote)
				}
			}
			if policy.Failed.Load() {
				logger.Warn("HTTP 过滤器更新失败，保留上一配置并重试")
			}
			active := policy.Active.Load()
			httpPreview := active != nil && active.HTTP.Enabled && dnsActive.Load()
			states, overall := modules.Snapshot()
			env.CollectionStatus = overall
			meta := map[string]any{"environment": env, "modules": states, "ebpf": features, "collection_mode": "tcp_preview", "dropped_queue_events": dropped.Load(), "dns_capture_active": dnsActive.Load(), "http_preview_active": httpPreview, "limitations": []string{"UDP 含套接字快照和观察到的通信；DNS 支持 UDP/TCP 53，HTTP 预览支持明文 HTTP/1.x，HTTPS/gRPC 尚未接入", "perf 计数不覆盖所有探针输出失败"}}
			if active != nil && dnsActive.Load() {
				meta["config_version"] = active.Version
				meta["http_ports"] = active.HTTP.ParsePorts
				meta["http_config"] = active.HTTP
			}
			meta["http_preview_active"] = httpPreview && dnsActive.Load()
			if httpPreview {
				meta["http_requests_seen"] = requests.Load()
				meta["http_syn_seen"] = policy.SYN.Load()
				meta["http_tracked_payload_packets"] = policy.Payload.Load()
				meta["http_request_header_limit_hits"] = policy.RequestHeaderLimitHits.Load()
				meta["http_response_header_limit_hits"] = policy.ResponseHeaderLimitHits.Load()
				meta["http_responses_seen"] = responses.Load()
			}
			meta["invocation_id"] = os.Getenv("INVOCATION_ID")
			queueErr := client.CheckSpool()
			meta["queue_self_check"] = queueErr == nil
			if queueErr != nil {
				logger.Warn("队列自检失败", "error", queueErr)
			}
			queue := client.QueueStats()
			meta["dns_query_timeouts"] = dnsCache.ExpireQueries(time.Now())
			meta["queued_events"] = queue.Events
			meta["queue_bytes"] = queue.Bytes
			meta["queue_limit_bytes"] = queue.Limit
			meta["queue_priority_drops"] = queue.PriorityDrops
			meta["queue_regular_drops"] = queue.RegularDrops
			meta["tcp_state_lost_samples"] = loss.TCPState.Load()
			meta["udp_flow_overflow_datagrams"] = loss.UDPFlowOverflow.Load()
			if dnsActive.Load() && loss.UDPSocketStatsAvailable.Load() {
				meta["udp_capture_socket_drops"] = loss.UDPSocketDrops.Load()
			}
			meta["tcp_accept_lost_samples"] = loss.TCPAccept.Load()
			if status := udpSnapshot.Load(); status != nil {
				meta["udp_snapshot"] = status
			}
			if runtime.GOOS == "linux" {
				if metrics, err := udp6.sampleUDP6(); err == nil {
					meta["udp6_metrics"] = metrics
				} else if !errors.Is(err, os.ErrNotExist) {
					logger.Debug("读取 IPv6 UDP 计数失败", "error", err)
				}
				if metrics, err := udp.sample("Udp", udpRateFields, "", ""); err != nil {
					logger.Debug("读取 UDP 计数失败", "error", err)
				} else {
					meta["udp_metrics"] = metrics
				}
				if metrics, err := tcp.sample("Tcp", tcpRateFields, "CurrEstab", "established_sockets"); err != nil {
					logger.Debug("读取 TCP 计数失败", "error", err)
				} else {
					meta["tcp_metrics"] = metrics
				}
				if rows, bucket, err := interfaces.sample(); err != nil {
					logger.Debug("读取网卡计数失败", "error", err)
				} else {
					meta["interfaces"] = rows
					if bucket != nil {
						if err := client.Emit(bucket); err != nil {
							dropped.Add(1)
							logger.Warn("流量时间桶入队失败", "error", err)
						}
					}
				}
			}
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
	<-dnsDone
	<-processDone
	for i := 0; i < 3; i++ {
		err := <-results
		if first == nil && !errors.Is(err, context.Canceled) {
			first = err
		}
	}
	if first != nil && parent.Err() == nil && !errors.Is(first, context.Canceled) {
		states, _ := modules.Snapshot()
		env.CollectionStatus = "failed"
		logger.Error("受管采集停止", "modules", states)
		report, stop := context.WithTimeout(parent, 3*time.Second)
		defer stop()
		if err := client.ReportStopped(report, map[string]any{"environment": env, "modules": states, "ebpf": features}); err != nil {
			logger.Warn("采集停止状态上报失败", "error", err)
		}
	}
	if errors.Is(first, context.Canceled) {
		return nil
	}
	return first
}
