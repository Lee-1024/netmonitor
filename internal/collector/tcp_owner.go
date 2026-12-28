package collector

// TCPInitiator 是发起 SYN_SENT 时观测到的执行主体，不代表当前唯一 socket 持有者。
// 进程可能退出或传递 FD；这些字段是事件发生时的证据，不用于访问当前 /proc/PID。
type TCPInitiator struct {
	ProcessKey string `json:"process_key,omitempty"`
	PID        uint32 `json:"pid"`
	TID        uint32 `json:"tid"`
	UID        uint32 `json:"uid"`
	Comm       string `json:"comm"`
	ObservedNS uint64 `json:"observed_ns"`
}

type initiatorEntry struct {
	who   TCPInitiator
	since uint64
}
type initiatorCache struct {
	entries map[string]initiatorEntry
	limit   int
}

func newInitiatorCache(limit int) *initiatorCache {
	return &initiatorCache{entries: map[string]initiatorEntry{}, limit: limit}
}
func (c *initiatorCache) Reset() { clear(c.entries) }

// Apply 仅关联同一会话 socket 的后续事件。关闭、重新发起或 perf 丢失时清理。
// 超限直接清空并重新建立证据，宁可未知，也不让资源无界增长。
func (c *initiatorCache) Apply(e *TCPStateEvent) {
	e.OwnerStatus = "not_correlated"
	if e.SocketToken == "" {
		e.Initiator = nil
		return
	}
	if e.OldState == "close" && e.NewState == "syn_sent" {
		if current, ok := c.entries[e.SocketToken]; ok && e.KernelNS < current.since {
			e.Initiator = nil
			return
		}
		delete(c.entries, e.SocketToken)
		if e.Initiator != nil && e.Initiator.PID != 0 {
			if len(c.entries) >= c.limit {
				c.Reset()
			}
			who := *e.Initiator
			who.ObservedNS = e.KernelNS
			c.entries[e.SocketToken] = initiatorEntry{who: who, since: e.KernelNS}
		}
	}
	e.Initiator = nil
	if entry, ok := c.entries[e.SocketToken]; ok && e.KernelNS >= entry.since {
		// 无可靠 socket 销毁通知时限制关联寿命为一小时，长连接之后标为未知。
		if e.KernelNS-entry.since <= uint64(3600)*1_000_000_000 {
			who := entry.who
			e.Initiator = &who
			e.OwnerStatus = "initiator_observed"
		} else {
			delete(c.entries, e.SocketToken)
		}
	}
	if e.NewState == "close" {
		if entry, ok := c.entries[e.SocketToken]; ok && e.KernelNS >= entry.since {
			delete(c.entries, e.SocketToken)
		}
	}
}
