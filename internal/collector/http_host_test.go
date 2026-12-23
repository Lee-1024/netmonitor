package collector

import "testing"

func TestHostWithoutDNS(t *testing.T) {
	c := newSummaryCache(10)
	c.http = newHostCache()
	e := TCPStateEvent{SocketToken: "x", Local: "10.54.56.88:51234", Remote: "153.3.238.127:80", OldState: "close", NewState: "syn_sent", KernelNS: 100}
	c.Apply(e)
	r := HTTPPreview{Source: e.Local, Destination: e.Remote, Method: "POST", Host: "WWW.Baidu.com:80"}
	c.http.record(r, 120)
	c.http.record(HTTPPreview{Source: e.Local, Destination: e.Remote, Host: "other.test", Method: "GET", reused: true}, 130)
	e.NewState = "close"
	e.KernelNS = 150
	got := c.Apply(e)
	if got.HTTPMethod != "POST" || got.HTTPHost != "www.baidu.com" || len(got.DNSCandidates) != 0 {
		t.Fatal(got)
	}
	c.http.record(r, 120)
	if host, method := c.http.take(e.Local, e.Remote, 160, 180); host != "" || method != "" {
		t.Fatal("reused port")
	}
}

func TestHostLongConnection(t *testing.T) {
	c := newHostCache()
	r := HTTPPreview{Source: "10.54.56.88:34714", Destination: "153.3.238.127:80", Method: "GET", Host: "www.baidu.com"}
	c.record(r, 200)
	c.record(HTTPPreview{Source: "other"}, 84000000000)
	if got, method := c.take(r.Source, r.Destination, 100, 84000000200); got != r.Host || method != "GET" {
		t.Fatal("lost HTTP host after 84s", got)
	}
}
