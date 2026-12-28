package collector

import "time"

// ConnectionSummary 是观测窗口摘要，不以缺失 established 推断连接失败。
type ConnectionSummary struct {
	dnsAt              time.Time
	Bytes              *TCPBytes     `json:"tcp_bytes,omitempty"`
	HTTPMethod         string        `json:"http_method,omitempty"`
	HTTPHost           string        `json:"http_host,omitempty"`
	DNSCandidates      []DNSEvidence `json:"dns_candidates,omitempty"`
	Kind               string        `json:"kind"`
	SocketToken        string        `json:"socket_token"`
	Protocol           string        `json:"protocol"`
	Local              string        `json:"local"`
	Remote             string        `json:"remote"`
	FirstNS            uint64        `json:"first_observed_ns"`
	LastNS             uint64        `json:"last_observed_ns"`
	ObservedDurationNS uint64        `json:"observed_duration_ns"`
	ConnectDurationNS  *uint64       `json:"connect_duration_ns,omitempty"`
	Outcome            string        `json:"outcome"`
	Partial            bool          `json:"partial"`
	Initiator          *TCPInitiator `json:"initiator,omitempty"`
	Receiver           *TCPInitiator `json:"receiver,omitempty"`
}
type summaryEntry struct {
	s                    ConnectionSummary
	dnsAt                time.Time
	last                 uint64
	started, established bool
}
type summaryCache struct {
	http    *hostCache
	dns     *DNSCache
	entries map[string]*summaryEntry
	limit   int
	evicted uint64
}

func newSummaryCache(limit int) *summaryCache {
	return &summaryCache{entries: map[string]*summaryEntry{}, limit: limit}
}
func (c *summaryCache) Reset() { c.evicted += uint64(len(c.entries)); clear(c.entries) }

// Apply 由单个状态消费协程调用；乱序旧事件不覆盖新状态，缓存有界。
func (c *summaryCache) Apply(e TCPStateEvent) *ConnectionSummary {
	if e.SocketToken == "" {
		return nil
	}
	entry := c.entries[e.SocketToken]
	if entry != nil && e.KernelNS < entry.last {
		// 跨 CPU 的建立事件可能晚于后续状态。只补当前发起周期内的握手证据。
		if entry.started && e.KernelNS >= entry.s.FirstNS && e.NewState == "established" && entry.s.ConnectDurationNS == nil && e.Remote == entry.s.Remote && e.Local == entry.s.Local {
			duration := e.KernelNS - entry.s.FirstNS
			entry.s.ConnectDurationNS = &duration
			entry.s.Outcome = "established_observed"
			entry.established = true
		}
		return nil
	}
	start := e.OldState == "close" && e.NewState == "syn_sent"
	if entry == nil || start {
		if entry != nil {
			delete(c.entries, e.SocketToken)
			c.evicted++
		}
		if len(c.entries) >= c.limit {
			c.Reset()
		}
		entry = &summaryEntry{s: ConnectionSummary{Kind: "connection_summary", SocketToken: e.SocketToken, Protocol: "tcp", FirstNS: e.KernelNS, Partial: !start, Outcome: "establishment_not_observed"}, started: start}
		c.entries[e.SocketToken] = entry
		if start && c.dns != nil {
			entry.dnsAt = time.Now()
			entry.s.DNSCandidates = c.dns.Candidates(e.Local, e.Remote, entry.dnsAt)
		}
	}
	entry.last = e.KernelNS
	entry.s.LastNS = e.KernelNS
	entry.s.Local = e.Local
	entry.s.Remote = e.Remote
	if e.Initiator != nil {
		copy := *e.Initiator
		entry.s.Initiator = &copy
	}
	if e.Receiver != nil {
		copy := *e.Receiver
		entry.s.Receiver = &copy
	}
	// 离开 established 也证明曾建立，但只有进入时的时间戳能计算握手耗时。
	if (e.NewState == "established" || e.OldState == "established") && !entry.established {
		entry.established = true
		entry.s.Outcome = "established_observed"
		if entry.started && e.NewState == "established" {
			duration := e.KernelNS - entry.s.FirstNS
			entry.s.ConnectDurationNS = &duration
		}
	}
	if e.NewState != "close" {
		return nil
	}
	// DNS 与 TCP 独立消费。关闭时只补查发起时已经有效的解析记录。
	if !entry.dnsAt.IsZero() && len(entry.s.DNSCandidates) == 0 {
		entry.s.DNSCandidates = c.dns.Candidates(e.Local, e.Remote, entry.dnsAt)
	}
	entry.s.dnsAt = entry.dnsAt
	entry.s.ObservedDurationNS = e.KernelNS - entry.s.FirstNS
	if c.http != nil && entry.started {
		entry.s.HTTPHost, entry.s.HTTPMethod = c.http.take(e.Local, e.Remote, entry.s.FirstNS, e.KernelNS)
	}
	entry.s.Bytes = e.Bytes
	delete(c.entries, e.SocketToken)
	result := entry.s
	return &result
}
