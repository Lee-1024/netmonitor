package collector

import "testing"

func TestInitiatorCorrelation(t *testing.T) {
	c := newInitiatorCache(2)
	first := TCPStateEvent{SocketToken: "s", KernelNS: 10, OldState: "close", NewState: "syn_sent", Initiator: &TCPInitiator{PID: 42, Comm: "curl"}}
	c.Apply(&first)
	next := TCPStateEvent{SocketToken: "s", KernelNS: 20, NewState: "established"}
	c.Apply(&next)
	if next.Initiator == nil || next.Initiator.PID != 42 || next.OwnerStatus != "initiator_observed" {
		t.Fatalf("%+v", next)
	}
	closed := TCPStateEvent{SocketToken: "s", KernelNS: 30, NewState: "close"}
	c.Apply(&closed)
	reused := TCPStateEvent{SocketToken: "s", KernelNS: 40, NewState: "established"}
	c.Apply(&reused)
	if reused.Initiator != nil {
		t.Fatal("关闭后不得沿用旧进程")
	}
	c.Apply(&first)
	older := TCPStateEvent{SocketToken: "s", KernelNS: 1, NewState: "established"}
	c.Apply(&older)
	if older.Initiator != nil {
		t.Fatal("旧事件不得关联未来发起者")
	}
	c.Reset()
	next.Initiator = nil
	c.Apply(&next)
	if next.Initiator != nil {
		t.Fatal("丢事件后必须清空关联")
	}
}

func TestInitiatorCacheBounded(t *testing.T) {
	c := newInitiatorCache(1)
	for _, key := range []string{"a", "b"} {
		e := TCPStateEvent{SocketToken: key, KernelNS: 1, OldState: "close", NewState: "syn_sent", Initiator: &TCPInitiator{PID: 1}}
		c.Apply(&e)
	}
	if len(c.entries) > 1 {
		t.Fatal("关联缓存必须有界")
	}
}
