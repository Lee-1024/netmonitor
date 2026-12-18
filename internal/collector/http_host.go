package collector

import (
	"net"
	"sync"
	"time"
)

type hostCacheKey struct{}
type hostRecord struct {
	host string
	ns   uint64
}
type hostCache struct {
	mu      sync.Mutex
	entries map[[2]string]hostRecord
	sweep   uint64
}

func newHostCache() *hostCache { return &hostCache{entries: make(map[[2]string]hostRecord)} }

const hostLifetime = uint64(time.Minute)

func (c *hostCache) record(r HTTPPreview, ns uint64) {
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if ns >= c.sweep {
		for k, v := range c.entries {
			if ns > v.ns+hostLifetime {
				delete(c.entries, k)
			}
		}
		c.sweep = ns + uint64(time.Second)
	}
	if len(c.entries) < 4096 {
		c.entries[[2]string{r.Source, r.Destination}] = hostRecord{dnsName(host), ns}
	}
}

// 仅关联同方向四元组且时间在 TCP 生命周期内的首请求。
func (c *hostCache) take(local, remote string, start, end uint64) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := [2]string{local, remote}
	v, ok := c.entries[k]
	if !ok || v.ns > end {
		return ""
	}
	delete(c.entries, k)
	if v.ns < start || end-v.ns > hostLifetime {
		return ""
	}
	return v.host
}
