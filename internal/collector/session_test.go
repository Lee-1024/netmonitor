package collector

import "testing"

func TestReceiverEvidence(t *testing.T) {
	s := &networkSession{receivers: map[string]TCPAcceptEvent{}}
	a := TCPAcceptEvent{SocketToken: "s", KernelNS: 10, PID: 42, Comm: "server", Local: "a", Remote: "b"}
	s.accept(a)
	e := TCPStateEvent{SocketToken: "s", KernelNS: 20, Local: "a", Remote: "b", NewState: "close_wait"}
	s.state(&e)
	if e.Receiver == nil || e.Receiver.PID != 42 || e.OwnerStatus != "receiver_observed" {
		t.Fatalf("%+v", e)
	}
	e.Receiver = nil
	e.KernelNS = 5
	s.state(&e)
	if e.Receiver != nil {
		t.Fatal("不追溯关联到接收前")
	}
	e.KernelNS = 30
	e.NewState = "close"
	s.state(&e)
	e.Receiver = nil
	e.KernelNS = 40
	s.state(&e)
	if e.Receiver != nil {
		t.Fatal("关闭后应清理")
	}
	s.accept(a)
	s.reset()
	e.Receiver = nil
	s.state(&e)
	if e.Receiver != nil {
		t.Fatal("丢失后应清理")
	}
}
