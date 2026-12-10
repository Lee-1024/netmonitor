package collector

import (
	"context"
	"crypto/rand"
	"sync"
)

type sessionKey struct{}

// networkSession 只存在于本次统一采集，密钥和接收缓存不会跨运行复用。
type networkSession struct {
	generation uint64
	secret     []byte
	mu         sync.Mutex
	receivers  map[string]TCPAcceptEvent
}

func newNetworkSession() (*networkSession, error) {
	s := &networkSession{secret: make([]byte, 32), receivers: map[string]TCPAcceptEvent{}}
	_, err := rand.Read(s.secret)
	return s, err
}
func sessionFrom(ctx context.Context) (*networkSession, error) {
	if s, ok := ctx.Value(sessionKey{}).(*networkSession); ok {
		return s, nil
	}
	return newNetworkSession()
}
func (s *networkSession) reset() {
	s.mu.Lock()
	defer s.mu.Unlock()
	clear(s.receivers)
	s.generation++
}
func (s *networkSession) lossGeneration() uint64 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.generation
}
func (s *networkSession) accept(e TCPAcceptEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if e.SocketToken == "" {
		return
	}
	if prev, ok := s.receivers[e.SocketToken]; ok && prev.KernelNS > e.KernelNS {
		return
	}
	if len(s.receivers) >= 65536 {
		clear(s.receivers)
	}
	s.receivers[e.SocketToken] = e
}

// state 只补充已到达且时间在前的接收证据，不改写已输出状态；端点不一致时拒绝关联。
func (s *networkSession) state(e *TCPStateEvent) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.receivers[e.SocketToken]
	if !ok || e.KernelNS < a.KernelNS {
		return
	}
	if e.OldState == "close" && e.NewState == "syn_sent" {
		delete(s.receivers, e.SocketToken)
		return
	}
	if e.KernelNS-a.KernelNS <= uint64(3600)*1_000_000_000 && e.Local == a.Local && e.Remote == a.Remote && e.Initiator == nil {
		e.Receiver = &TCPInitiator{ProcessKey: a.ProcessKey, PID: a.PID, TID: a.TID, UID: a.UID, Comm: a.Comm, ObservedNS: a.KernelNS}
		e.OwnerStatus = "receiver_observed"
	}
	if e.NewState == "close" || e.KernelNS-a.KernelNS > uint64(3600)*1_000_000_000 {
		delete(s.receivers, e.SocketToken)
	}
}
