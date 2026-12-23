package collector

import (
	"container/list"
	"net"
	"sync"
)

type hostCacheKey struct{}
type hostRecord struct {
	host, method string
	ns           uint64
	node         *list.Element
}
type hostCache struct {
	mu      sync.Mutex
	entries map[[2]string]hostRecord
	order   list.List
}

func newHostCache() *hostCache { return &hostCache{entries: make(map[[2]string]hostRecord)} }

func (c *hostCache) record(r HTTPPreview, ns uint64) {
	if r.reused {
		return
	}
	host := r.Host
	if name, _, err := net.SplitHostPort(host); err == nil {
		host = name
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	// 以容量限制未匹配记录，活跃连接的 Host 不因连接持续时间失效。
	k := [2]string{r.Source, r.Destination}
	if old, ok := c.entries[k]; ok {
		if old.ns > ns {
			return
		}
		c.order.Remove(old.node)
	} else if len(c.entries) >= 4096 {
		delete(c.entries, c.order.Remove(c.order.Front()).([2]string))
	}
	c.entries[k] = hostRecord{host: dnsName(host), method: r.Method, ns: ns, node: c.order.PushBack(k)}
}

// 仅关联同方向四元组且时间在 TCP 生命周期内的首请求。
func (c *hostCache) take(local, remote string, start, end uint64) (string, string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := [2]string{local, remote}
	v, ok := c.entries[k]
	if !ok || v.ns > end {
		return "", ""
	}
	c.order.Remove(v.node)
	delete(c.entries, k)
	if v.ns < start {
		return "", ""
	}
	return v.host, v.method
}
