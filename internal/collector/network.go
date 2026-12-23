package collector

import (
	"context"
	"fmt"
	"log/slog"
	"net/netip"
	"sync"
	"time"
)

// runCollectors 将多个阻塞采集器作为一组管理：一个失败，取消其余并等待资源释放。
// 结果通道容量等于任务数，避免失败收尾时 goroutine 卡在结果发送上。
func runCollectors(parent context.Context, collectors ...func(context.Context) error) error {
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	results := make(chan error, len(collectors))
	for _, collect := range collectors {
		go func(run func(context.Context) error) {
			err := run(ctx)
			if err == nil && ctx.Err() == nil {
				err = fmt.Errorf("采集器意外停止")
			}
			results <- err
		}(collect)
	}
	var first error
	for range collectors {
		err := <-results
		if err != nil && first == nil {
			first = err
			cancel()
		}
	}
	return first
}

// WatchNetwork 同时采集 TCP 状态和 TCP 接收，输出仍保持各自观测语义。
// 并发回调通过锁串行化，确保 JSON 行不交错；不承诺跨 CPU/探针时间排序。
func WatchNetwork(ctx context.Context, logger *slog.Logger, filter TCPFilter, emit func(any) error) error {
	session, err := newNetworkSession()
	if err != nil {
		return fmt.Errorf("创建网络会话: %w", err)
	}
	ctx = context.WithValue(ctx, sessionKey{}, session)
	var mu sync.Mutex
	var emitted uint64
	summaries := newSummaryCache(65536)
	summaries.http, _ = ctx.Value(hostCacheKey{}).(*hostCache)
	summaries.dns, _ = ctx.Value(dnsCacheKey{}).(*DNSCache)
	var pending summaryQueue
	ports, _ := ctx.Value(httpPortsKey{}).(httpPorts)
	if summaries.http != nil || summaries.dns != nil {
		pending = make(summaryQueue, 1024)
	}
	var generation uint64
	send := func(event any) error {
		mu.Lock()
		defer mu.Unlock()
		if err := emit(event); err != nil {
			return err
		}
		emitted++
		return nil
	}
	logger.Info("启动统一 TCP 观测", "modules", []string{"tcp_state", "tcp_accept"}, "note", "两个模块全部必需；会话内关联接收证据并输出关闭摘要，不代表完整审计")
	defer func() {
		logger.Info("统一 TCP 观测已停止", "emitted", emitted, "summary_discarded", summaries.evicted, "summary_open", len(summaries.entries))
	}()
	return runCollectors(ctx,
		func(c context.Context) error {
			if pending != nil {
				defer close(pending)
			}
			err := WatchTCPStates(c, logger, func(event TCPStateEvent) error {
				if current := session.lossGeneration(); current != generation {
					summaries.Reset()
					generation = current
				}
				session.state(&event)
				summary := summaries.Apply(event)
				if !filter.Match(event) {
					return nil
				}
				if err := send(event); err != nil {
					return err
				}
				if summary != nil {
					// 写入关闭事件期间，独立的抓包协程可能刚补齐首请求。
					if summaries.http != nil && !summary.Partial && summary.HTTPHost == "" {
						summary.HTTPHost, summary.HTTPMethod = summaries.http.take(summary.Local, summary.Remote, summary.FirstNS, summary.LastNS)
					}
					peer, _ := netip.ParseAddrPort(summary.Remote)
					if (summaries.http != nil && (len(ports) == 0 || ports[peer.Port()]) || len(summary.DNSCandidates) == 0) && pending.deferHTTP(summary) {
						return nil
					}
					return send(summary)
				}
				return nil
			})
			if err != nil {
				return fmt.Errorf("tcp_state: %w", err)
			}
			return nil
		},
		func(c context.Context) error {
			return pending.flush(c, summaries.http, send)
		},
		func(c context.Context) error {
			err := WatchTCPAccepts(c, logger, func(event TCPAcceptEvent) error {
				session.accept(event)
				if !filter.Match(TCPStateEvent{Local: event.Local, Remote: event.Remote}) {
					return nil
				}
				return send(event)
			})
			if err != nil {
				return fmt.Errorf("tcp_accept: %w", err)
			}
			return nil
		},
	)
}

type pendingSummary struct {
	summary  *ConnectionSummary
	deadline time.Time
}
type summaryQueue chan pendingSummary

// 队列满时直接发送，避免阻塞 TCP 采集。
func (q summaryQueue) deferHTTP(s *ConnectionSummary) bool {
	if q == nil || s.Partial || s.HTTPHost != "" {
		return false
	}
	select {
	case q <- pendingSummary{s, time.Now().Add(250 * time.Millisecond)}:
		return true
	default:
		return false
	}
}

func (q summaryQueue) flush(ctx context.Context, hosts *hostCache, send func(any) error) error {
	if q != nil {
		dns, _ := ctx.Value(dnsCacheKey{}).(*DNSCache)
		for item := range q {
			if wait := time.Until(item.deadline); wait > 0 && ctx.Err() == nil {
				timer := time.NewTimer(wait)
				select {
				case <-timer.C:
				case <-ctx.Done():
					timer.Stop()
				}
			}
			s := item.summary
			if hosts != nil {
				s.HTTPHost, s.HTTPMethod = hosts.take(s.Local, s.Remote, s.FirstNS, s.LastNS)
			}
			if dns != nil && len(s.DNSCandidates) == 0 && !s.dnsAt.IsZero() {
				s.DNSCandidates = dns.Candidates(s.Local, s.Remote, s.dnsAt)
			}
			if err := send(s); err != nil {
				return err
			}
		}
	}
	// 由 TCP 生产者返回原始错误，避免将队列正常关闭报告为采集故障。
	<-ctx.Done()
	return nil
}
