package collector

import (
	"testing"
	"time"
)

func TestDNSCandidates(t *testing.T) {
	cache := NewDNSCache()
	now := time.Now()
	query := DNSPacket{Source: "192.0.2.2:12345", Destination: "192.0.2.53:53", ObservedAt: now,
		DNSMessage: DNSMessage{ID: 7, Questions: []DNSQuestion{{Name: "Example.com.", Type: 1, Class: 1}}}}
	reply := query
	reply.Source, reply.Destination = query.Destination, query.Source
	reply.Response = true
	reply.Answers = []DNSAnswer{
		{Name: "example.com.", Type: 5, Value: "alias.example.com.", TTL: 10},
		{Name: "alias.example.com.", Type: 1, Value: "192.0.2.9", TTL: 60},
		{Name: "unrelated.example.com.", Type: 1, Value: "192.0.2.10", TTL: 60},
	}
	local, remote := "192.0.2.2:0", "192.0.2.9:443"
	cache.Observe(reply)
	if got := cache.Candidates(local, remote, now); len(got) != 0 {
		t.Fatal("未匹配查询的应答不能用于关联")
	}
	cache.Observe(query)
	cache.Observe(reply)
	got := cache.Candidates(local, remote, now)
	if len(got) != 1 || got[0].Domain != "example.com" || !got[0].ExpiresAt.Equal(now.Add(10*time.Second)) {
		t.Fatalf("CNAME 路径或 TTL 错误: %+v", got)
	}
	if len(cache.Candidates(local, "192.0.2.10:443", now)) != 0 ||
		len(cache.Candidates("192.0.2.3:0", remote, now)) != 0 ||
		len(cache.Candidates(local, remote, now.Add(10*time.Second))) != 0 {
		t.Fatal("无关记录、不同客户端和过期记录均不得关联")
	}
}

func TestStubDNSConnection(t *testing.T) {
	c := newSummaryCache(5)
	c.dns = NewDNSCache()
	q := DNSPacket{Source: "127.0.0.1:59958", Destination: "127.0.0.53:53", ObservedAt: time.Now().Add(-time.Second), DNSMessage: DNSMessage{ID: 62862, Questions: []DNSQuestion{{Name: "www.baidu.com.", Type: 1, Class: 1}}}}
	c.dns.Observe(q)
	e := TCPStateEvent{SocketToken: "one", Local: "10.54.56.88:50123", Remote: "153.3.238.127:443", OldState: "close", NewState: "syn_sent", KernelNS: 1}
	c.Apply(e)
	q.Source, q.Destination = q.Destination, q.Source
	q.Response = true
	q.Answers = []DNSAnswer{{Name: "www.baidu.com.", Type: 5, Value: "www.a.shifen.com.", TTL: 60}, {Name: "www.a.shifen.com.", Type: 1, Value: "153.3.238.127", TTL: 30}}
	c.dns.Observe(q)
	e.NewState = "close"
	e.KernelNS++
	got := c.Apply(e)
	if len(got.DNSCandidates) != 1 || got.DNSCandidates[0].Domain != "www.baidu.com" {
		t.Fatal(got)
	}
	if len(c.dns.Candidates(e.Local, e.Remote, time.Now().Add(time.Minute))) != 0 {
		t.Fatal("expired")
	}
}
