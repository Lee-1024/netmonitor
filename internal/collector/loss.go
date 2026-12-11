package collector

import (
	"context"
	"sync/atomic"
)

// LossCounters 记录本次 Agent 运行期间各采集阶段的丢失计数。
type LossCounters struct {
	TCPState                atomic.Uint64
	TCPAccept               atomic.Uint64
	UDPFlowOverflow         atomic.Uint64
	UDPSocketDrops          atomic.Uint64
	UDPSocketStatsAvailable atomic.Bool
}

type lossCountersKey struct{}

func WithLossCounters(ctx context.Context, counters *LossCounters) context.Context {
	return context.WithValue(ctx, lossCountersKey{}, counters)
}
