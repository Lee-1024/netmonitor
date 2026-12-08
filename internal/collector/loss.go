package collector

import (
	"context"
	"sync/atomic"
)

// LossCounters 记录本次 Agent 运行期间 perf 报告的丢失样本。
type LossCounters struct {
	TCPState  atomic.Uint64
	TCPAccept atomic.Uint64
}

type lossCountersKey struct{}

func WithLossCounters(ctx context.Context, counters *LossCounters) context.Context {
	return context.WithValue(ctx, lossCountersKey{}, counters)
}
