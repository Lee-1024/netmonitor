package collector

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestRunCollectorsCancelsPeersOnFailure(t *testing.T) {
	expected := errors.New("挂载失败")
	stopped := make(chan struct{})
	err := runCollectors(context.Background(), func(context.Context) error { return expected }, func(ctx context.Context) error { <-ctx.Done(); close(stopped); return nil })
	if !errors.Is(err, expected) {
		t.Fatalf("错误未保留: %v", err)
	}
	select {
	case <-stopped:
	default:
		t.Fatal("退出前必须等待其他探针清理")
	}
}

func TestRunCollectorsWaitsForCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var stopped atomic.Int32
	done := make(chan error, 1)
	go func() {
		done <- runCollectors(ctx, func(c context.Context) error { <-c.Done(); stopped.Add(1); return nil }, func(c context.Context) error { <-c.Done(); stopped.Add(1); return nil })
	}()
	cancel()
	select {
	case err := <-done:
		if err != nil || stopped.Load() != 2 {
			t.Fatalf("退出不完整: %v", err)
		}
	case <-time.After(time.Second):
		t.Fatal("取消未解除阻塞")
	}
}

func TestRunCollectorsUnexpectedStop(t *testing.T) {
	if err := runCollectors(context.Background(), func(context.Context) error { return nil }); err == nil {
		t.Fatal("意外退出不能伪报成功")
	}
}
