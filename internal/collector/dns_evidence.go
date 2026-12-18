package collector

import (
	"context"
	"net/netip"
	"sort"
	"strings"
	"sync"
	"time"
)

type DNSEvidence struct {
	Domain     string    `json:"domain"`
	Resolver   string    `json:"resolver"`
	ExpiresAt  time.Time `json:"expires_at"`
	ObservedAt time.Time `json:"observed_at"`
}

type dnsQueryKey struct {
	client, resolver netip.AddrPort
	id               uint16
	name             string
	typ              uint16
}

type dnsAddressKey struct{ client, remote netip.Addr }

// DNSCache keeps evidence scoped to the observed client address.
type DNSCache struct {
	mu        sync.Mutex
	pending   map[dnsQueryKey]time.Time
	addresses map[dnsAddressKey]map[string]DNSEvidence
}

type dnsCacheKey struct{}

func WithDNSCache(ctx context.Context, cache *DNSCache) context.Context {
	return context.WithValue(ctx, dnsCacheKey{}, cache)
}

func NewDNSCache() *DNSCache {
	return &DNSCache{pending: make(map[dnsQueryKey]time.Time), addresses: make(map[dnsAddressKey]map[string]DNSEvidence)}
}

func dnsName(name string) string { return strings.TrimSuffix(strings.ToLower(name), ".") }

func (c *DNSCache) Observe(packet DNSPacket) {
	if len(packet.Questions) != 1 || packet.ObservedAt.IsZero() {
		return
	}
	q := packet.Questions[0]
	if q.Class != 1 || (q.Type != 1 && q.Type != 28) {
		return
	}
	client, clientErr := netip.ParseAddrPort(packet.Source)
	resolver, resolverErr := netip.ParseAddrPort(packet.Destination)
	if clientErr != nil || resolverErr != nil {
		return
	}
	if packet.Response {
		client, resolver = resolver, client
	}
	if resolver.Port() != 53 {
		return
	}
	key := dnsQueryKey{client, resolver, packet.ID, dnsName(q.Name), q.Type}
	c.mu.Lock()
	defer c.mu.Unlock()
	if !packet.Response {
		if len(c.pending) >= 8192 {
			for k, at := range c.pending {
				if packet.ObservedAt.Sub(at) >= 10*time.Second {
					delete(c.pending, k)
				}
			}
			if len(c.pending) >= 8192 {
				return
			}
		}
		c.pending[key] = packet.ObservedAt
		return
	}
	sent, matched := c.pending[key]
	if !matched || packet.ObservedAt.Before(sent) {
		return
	}
	delete(c.pending, key)
	if packet.ObservedAt.Sub(sent) >= 10*time.Second || packet.Truncated || packet.RCode != 0 {
		return
	}
	c.recordAnswers(packet, key)
}

func (c *DNSCache) recordAnswers(packet DNSPacket, key dnsQueryKey) {
	name, ttl := key.name, uint32(^uint32(0))
	// 限制别名链长度，规范化域名后逐跳取最短 TTL。
	for range 16 {
		next := ""
		for _, answer := range packet.Answers {
			if dnsName(answer.Name) != name {
				continue
			}
			if answer.Type == 5 {
				next, ttl = dnsName(answer.Value), min(ttl, answer.TTL)
				break
			}
		}
		if next != "" {
			name = next
			continue
		}
		for _, answer := range packet.Answers {
			if dnsName(answer.Name) != name || answer.Type != key.typ {
				continue
			}
			address, err := netip.ParseAddr(answer.Value)
			lifetime := min(ttl, answer.TTL)
			if err != nil || lifetime == 0 {
				continue
			}
			c.record(dnsAddressKey{key.client.Addr().Unmap(), address.Unmap()}, DNSEvidence{
				Domain: key.name, Resolver: key.resolver.String(), ObservedAt: packet.ObservedAt,
				ExpiresAt: packet.ObservedAt.Add(time.Duration(lifetime) * time.Second),
			})
		}
		return
	}
}

func (c *DNSCache) record(key dnsAddressKey, evidence DNSEvidence) {
	current := c.addresses[key]
	if current == nil {
		if len(c.addresses) >= 4096 {
			for address, candidates := range c.addresses {
				removeExpiredDNS(candidates, evidence.ObservedAt)
				if len(candidates) == 0 {
					delete(c.addresses, address)
				}
			}
			if len(c.addresses) >= 4096 {
				return
			}
		}
		current = make(map[string]DNSEvidence)
		c.addresses[key] = current
	}
	removeExpiredDNS(current, evidence.ObservedAt)
	previous, found := current[evidence.Domain]
	if (!found && len(current) < 16) || (found && !evidence.ObservedAt.Before(previous.ObservedAt)) {
		current[evidence.Domain] = evidence
	}
}

func removeExpiredDNS(entries map[string]DNSEvidence, now time.Time) {
	for key, evidence := range entries {
		if !now.Before(evidence.ExpiresAt) {
			delete(entries, key)
		}
	}
}

func (c *DNSCache) Candidates(local, remote string, at time.Time) []DNSEvidence {
	client, clientErr := netip.ParseAddrPort(local)
	peer, peerErr := netip.ParseAddrPort(remote)
	if clientErr != nil || peerErr != nil {
		return nil
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	var result []DNSEvidence
	for _, evidence := range c.addresses[dnsAddressKey{client.Addr().Unmap(), peer.Addr().Unmap()}] {
		if !at.Before(evidence.ObservedAt) && at.Before(evidence.ExpiresAt) {
			result = append(result, evidence)
		}
	}
	// 本地 stub 的客户端是回环地址，外连则使用网卡地址。仅在没有直接证据时查本机 stub。
	if len(result) == 0 && !client.Addr().Unmap().IsLoopback() {
		for _, evidence := range c.addresses[dnsAddressKey{netip.MustParseAddr("127.0.0.1"), peer.Addr().Unmap()}] {
			if evidence.Resolver == "127.0.0.53:53" && !at.Before(evidence.ObservedAt) && at.Before(evidence.ExpiresAt) {
				result = append(result, evidence)
			}
		}
	}
	sort.Slice(result, func(i, j int) bool { return result[i].Domain < result[j].Domain })
	return result
}
