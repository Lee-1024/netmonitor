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

func TestDelayedHostSummary(t *testing.T) {
	hosts := newHostCache()
	queue := make(summaryQueue, 1)
	s := &ConnectionSummary{Local: "10.0.0.1:34714", Remote: "10.0.0.2:80", FirstNS: 100, LastNS: 200}
	if !queue.deferHTTP(s) || queue.deferHTTP(s) {
		t.Fatal("满队列应立即回退")
	}
	hosts.record(HTTPPreview{Source: s.Local, Destination: s.Remote, Host: "example.org", Method: "GET"}, 170)
	close(queue)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	count := 0
	err := queue.flush(ctx, hosts, func(v any) error { count++; return nil })
	if err != nil || count != 1 || s.HTTPHost != "example.org" || s.HTTPMethod != "GET" {
		t.Fatal(count, s, err)
	}
}

func TestDelayedHostEligibility(t *testing.T) {
	q := make(summaryQueue, 4)
	if !q.deferHTTP(&ConnectionSummary{Remote: "10.0.0.1:8080"}) {
		t.Fatal("custom port skipped")
	}
	for _, s := range []ConnectionSummary{{Remote: "10.0.0.1:80", Partial: true}, {Remote: "10.0.0.1:80", HTTPHost: "test"}} {
		if q.deferHTTP(&s) {
			t.Fatal(s)
		}
	}
}

func TestPendingSummaryEmitsWhileRunning(t *testing.T) {
	q := make(summaryQueue, 1)
	s := &ConnectionSummary{Local: "10.0.0.1:47562", Remote: "10.0.0.2:80", FirstNS: 100, LastNS: 200}
	q.deferHTTP(s)
	hosts := newHostCache()
	hosts.record(HTTPPreview{Source: s.Local, Destination: s.Remote, Host: "other.example", Method: "POST"}, 201)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	done := make(chan error, 1)
	sent := make(chan ConnectionSummary, 1)
	go func() { done <- q.flush(ctx, hosts, func(v any) error { sent <- *v.(*ConnectionSummary); return nil }) }()
	defer func() {
		close(q)
		cancel()
		if err := <-done; err != nil {
			t.Error(err)
		}
	}()
	select {
	case got := <-sent:
		if got.HTTPHost != "" || got.HTTPMethod != "" || ctx.Err() != nil {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal("队列未按期发送")
	}
}

func TestLateDNSAfterClose(t *testing.T) {
	cache := NewDNSCache()
	c := newSummaryCache(4)
	c.dns = cache
	e := TCPStateEvent{SocketToken: "a", OldState: "close", NewState: "syn_sent", KernelNS: 1, Local: "10.54.56.88:40200", Remote: "153.3.238.127:80"}
	c.Apply(e)
	e.NewState = "close"
	e.KernelNS++
	s := c.Apply(e)
	q := make(summaryQueue, 1)
	if !q.deferHTTP(s) {
		t.Fatal("not queued")
	}
	packet := DNSPacket{Source: "10.54.56.88:41531", Destination: "10.10.2.10:53", ObservedAt: time.Now().Add(-time.Second), DNSMessage: DNSMessage{ID: 37412, Questions: []DNSQuestion{{Name: "www.baidu.com.", Type: 1, Class: 1}}}}
	cache.Observe(packet)
	packet.Source, packet.Destination = packet.Destination, packet.Source
	packet.Response = true
	packet.Answers = []DNSAnswer{{Name: "www.baidu.com.", Type: 1, TTL: 30, Value: "153.3.238.127"}}
	cache.Observe(packet)
	close(q)
	ctx, cancel := context.WithCancel(WithDNSCache(context.Background(), cache))
	cancel()
	if err := q.flush(ctx, newHostCache(), func(any) error { return nil }); err != nil {
		t.Fatal(err)
	}
	if len(s.DNSCandidates) != 1 || s.DNSCandidates[0].Domain != "www.baidu.com" {
		t.Fatalf("missing delayed DNS: %+v", s)
	}
}
