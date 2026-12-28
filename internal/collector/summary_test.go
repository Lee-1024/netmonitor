package collector

import "testing"

func TestConnectionSummary(t *testing.T) {
	c := newSummaryCache(2)
	e := TCPStateEvent{SocketToken: "a", KernelNS: 100, OldState: "close", NewState: "syn_sent", Local: "host:0", Remote: "remote:443", Initiator: &TCPInitiator{PID: 1}}
	if c.Apply(e) != nil {
		t.Fatal("未关闭不应生成摘要")
	}
	e.KernelNS = 120
	e.NewState = "established"
	e.Local = "host:123"
	c.Apply(e)
	e.KernelNS = 200
	e.NewState = "close"
	s := c.Apply(e)
	if s == nil || s.Outcome != "established_observed" || s.ObservedDurationNS != 100 || s.ConnectDurationNS == nil || *s.ConnectDurationNS != 20 || s.Local != "host:123" || s.Initiator == nil {
		t.Fatalf("%+v", s)
	}
	if len(c.entries) != 0 {
		t.Fatal("关闭应释放缓存")
	}
}

func TestPartialSummaryAndBounds(t *testing.T) {
	c := newSummaryCache(1)
	s := c.Apply(TCPStateEvent{SocketToken: "a", KernelNS: 10, NewState: "close"})
	if s == nil || !s.Partial || s.Outcome != "establishment_not_observed" || s.ConnectDurationNS != nil {
		t.Fatalf("%+v", s)
	}
	c.Apply(TCPStateEvent{SocketToken: "a", KernelNS: 20, NewState: "established"})
	c.Apply(TCPStateEvent{SocketToken: "b", KernelNS: 30, NewState: "established"})
	if len(c.entries) > 1 || c.evicted != 1 {
		t.Fatal("容量淘汰错误")
	}
	c.Apply(TCPStateEvent{SocketToken: "b", KernelNS: 25, NewState: "close"})
	if len(c.entries) != 1 {
		t.Fatal("较旧关闭事件不能终结较新记录")
	}
	c.Reset()
	if len(c.entries) != 0 {
		t.Fatal("重置失败")
	}
}

func TestEstablishedOnExitWithoutHandshakeDuration(t *testing.T) {
	c := newSummaryCache(2)
	e := TCPStateEvent{SocketToken: "a", KernelNS: 100, OldState: "close", NewState: "syn_sent"}
	c.Apply(e)
	e.KernelNS = 190
	e.OldState = "established"
	e.NewState = "close"
	got := c.Apply(e)
	if got.Outcome != "established_observed" || got.ConnectDurationNS != nil {
		t.Fatalf("离开 established 不能推算握手耗时: %+v", got)
	}
}

func TestLateEstablishedAndStaleInitiator(t *testing.T) {
	owners := newInitiatorCache(2)
	cache := newSummaryCache(2)
	apply := func(ns uint64, old, next string, pid uint32, remote string) *ConnectionSummary {
		e := TCPStateEvent{SocketToken: "s", Local: "local", Remote: remote, KernelNS: ns, OldState: old, NewState: next}
		if pid > 0 {
			e.Initiator = &TCPInitiator{PID: pid}
		}
		owners.Apply(&e)
		return cache.Apply(e)
	}
	apply(100, "close", "syn_sent", 42, "remote")
	apply(150, "fin_wait1", "fin_wait2", 0, "remote")
	apply(80, "close", "syn_sent", 99, "other")
	apply(90, "syn_sent", "established", 0, "remote")
	apply(110, "syn_sent", "established", 0, "other")
	apply(120, "syn_sent", "established", 0, "remote")
	got := apply(180, "fin_wait2", "close", 0, "remote")
	if got.Initiator == nil || got.Initiator.PID != 42 || got.ConnectDurationNS == nil || *got.ConnectDurationNS != 20 || got.Outcome != "established_observed" || got.ObservedDurationNS != 80 {
		t.Fatal(got)
	}
}
