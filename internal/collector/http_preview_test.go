package collector

import (
	"encoding/binary"
	"encoding/json"
	"golang.org/x/net/bpf"
	"strings"
	"testing"
	"time"
)

func TestChunkBoundaries(t *testing.T) {
	for _, bad := range []string{"zz\r\n", "1\r\nx!", "0\r\ninvalid\r\n", strings.Repeat("a", 8193), "10000000000000000\r\n"} {
		if _, _, ok := new(chunkCursor).consume([]byte(bad)); ok {
			t.Fatal("accepted malformed chunk")
		}
	}
	for _, partial := range []string{"4\r\nab", "0\r\n", "1\r\na\r"} {
		if _, done, ok := new(chunkCursor).consume([]byte(partial)); done || !ok {
			t.Fatal("partial chunk")
		}
	}
	body := "4000\r\n" + strings.Repeat("x", 16384) + "\r\n2\r\nok\r\n0\r\n\r\nGET"
	for _, split := range []int{1, 6, 8192, len(body) - 4, len(body)} {
		c := new(chunkCursor)
		rest, done, ok := c.consume([]byte(body[:split]))
		if !ok {
			t.Fatal(split)
		}
		if !done {
			rest, done, ok = c.consume([]byte(body[split:]))
		}
		if !ok || !done || string(rest) != "GET" {
			t.Fatal(split)
		}
	}
}

func TestHTTPPreview(t *testing.T) {
	vm, err := bpf.NewVM(httpUDPFilter())
	if err != nil {
		t.Fatal(err)
	}
	packet := func(seq uint32, flags byte, data string) []byte {
		b := make([]byte, 40+len(data))
		b[0] = 69
		b[9] = 6
		b[32] = 80
		b[33] = flags
		binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
		binary.BigEndian.PutUint16(b[22:], 80)
		binary.BigEndian.PutUint32(b[24:], seq)
		copy(b[40:], data)
		return b
	}
	var h httpTracker
	now := time.Now()
	send := func(seq uint32, flags byte, data string) *HTTPPreview {
		b := packet(seq, flags, data)
		if n, _ := vm.Run(b); n == 0 {
			t.Fatal("filtered")
		}
		return h.observe(b, 1, now)
	}
	if send(10, 2, "") != nil || send(11, 16, "PO") != nil || send(11, 16, "PO") != nil {
		t.Fatal("partial")
	}
	got := send(13, 16, "ST /secret?q=secret HTTP/1.1\r\nHost: example.org\r\nCookie: secret\r\nContent-Length: 6\r\n\r\nsecret")
	b, _ := json.Marshal(got)
	if got == nil || got.Method != "POST" || got.Host != "example.org" || strings.Contains(string(b), "secret") {
		t.Fatal(string(b))
	}
	req := "GET / HTTP/1.1\r\nHost: example.org\r\n\r\n"
	if send(13, 16, req) != nil {
		t.Fatal("no SYN")
	}
	send(20, 2, "")
	if send(22, 16, req) != nil {
		t.Fatal("gap")
	}
	send(40, 2, "")
	if send(41, 16, req) == nil {
		t.Fatal("GET")
	}
	h.excludeHost = httpAuthority("127.0.0.1")
	send(60, 2, "")
	if send(61, 16, "POST /api/v1/agent/events HTTP/1.1\r\nHost: 127.0.0.1:80\r\n\r\n") != nil || len(h.responses) > 0 {
		t.Fatal("agent upload captured")
	}
	send(70, 2, "")
	if send(71, 16, "GET / HTTP/1.1\r\nHost: www.baidu.com\r\n\r\n") == nil {
		t.Fatal("unrelated host excluded")
	}
	other := packet(1, 2, "")
	other[23] = 81
	if n, _ := vm.Run(other); n == 0 {
		t.Fatal("port")
	}
	other[9] = 17
	if n, _ := vm.Run(other); n == 0 {
		t.Fatal("UDP")
	}
}

func TestCaptureFilter(t *testing.T) {
	vm, err := bpf.NewVM(captureFilter(httpPorts{80: true, 8081: true}))
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []int{20, 24, 40} {
		b := make([]byte, off+20)
		proto := 9
		b[0] = 64 + byte(off/4)
		if off == 40 {
			b[0] = 96
			proto = 6
		}
		for _, tc := range []struct {
			p        byte
			src, dst uint16
			pass     bool
		}{{6, 30001, 80, true}, {6, 8081, 30001, true}, {6, 30001, 8081, true}, {6, 30001, 8080, false}, {6, 8033, 30001, false}, {17, 5000, 53, true}, {1, 80, 80, false}} {
			b[proto] = tc.p
			binary.BigEndian.PutUint16(b[off:], tc.src)
			binary.BigEndian.PutUint16(b[off+2:], tc.dst)
			n, err := vm.Run(b)
			if err != nil || (n > 0) != tc.pass {
				t.Fatal(off, tc, n, err)
			}
		}
	}
}

func TestCustomHTTPPorts(t *testing.T) {
	for _, bad := range []string{"0", "65536", "80,,8080", "foo"} {
		if _, err := WithHTTPPorts(t.Context(), bad); err == nil {
			t.Fatal(bad)
		}
	}
	ctx, err := WithHTTPPorts(t.Context(), "8080, 3000")
	if err != nil {
		t.Fatal(err)
	}
	vm, err := bpf.NewVM(httpUDPFilter())
	if err != nil {
		t.Fatal(err)
	}
	for _, off := range []int{20, 40} {
		var h httpTracker
		send := func(reverse bool, flags byte, seq uint32, data string) *HTTPPreview {
			b := make([]byte, off+20+len(data))
			if off == 20 {
				b[0], b[9] = 69, 6
				binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
			} else {
				b[0], b[6] = 96, 6
				binary.BigEndian.PutUint16(b[4:], uint16(len(b)-40))
			}
			tcp := b[off:]
			src, dst := uint16(80), uint16(8080)
			if reverse {
				src, dst = dst, src
			}
			binary.BigEndian.PutUint16(tcp, src)
			binary.BigEndian.PutUint16(tcp[2:], dst)
			binary.BigEndian.PutUint32(tcp[4:], seq)
			binary.BigEndian.PutUint32(tcp[8:], 700)
			tcp[12], tcp[13] = 80, flags
			copy(tcp[20:], data)
			if n, _ := vm.Run(b); n == 0 {
				t.Fatal("filtered", off)
			}
			return h.observe(b, 1, time.Now())
		}
		req := "GET / HTTP/1.1\r\nHost: example.org:8080\r\n\r\n"
		h.excludeHost = httpAuthority("example.org:8033")
		h.ports = httpPorts{3000: true}
		send(false, 2, 1, "")
		if send(false, 16, 2, req) != nil {
			t.Fatal("port whitelist ignored")
		}
		h.ports = ctx.Value(httpPortsKey{}).(httpPorts)
		send(false, 2, 1, "")
		if send(false, 16, 2, strings.ReplaceAll(req, "8080", "8033")) != nil {
			t.Fatal("management host captured")
		}
		if off == 20 {
			h.ports = nil
		}
		send(false, 2, 1, "")
		send(true, 18, 699, "")
		a := send(false, 16, 2, req)
		b := send(true, 16, 700, "HTTP/1.1 204 No Content\r\n\r\n")
		if a == nil || b == nil || a.RequestID != b.RequestID || b.Status != 204 || !strings.HasSuffix(a.Destination, ":8080") {
			t.Fatal(off, a, b)
		}
		send(false, 2, 1, "")
		send(false, 16, 2, "\x16\x03\x01")
		if len(h.pending) != 0 {
			t.Fatal("TLS retained")
		}
	}
}

func TestHTTPPreviewKeepAliveParsesSecondRequest(t *testing.T) {
	h := httpTracker{}
	now := time.Now()
	packet := func(seq uint32, data string) []byte {
		b := make([]byte, 40+len(data))
		b[0], b[9], b[32], b[33] = 69, 6, 80, 16
		binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
		binary.BigEndian.PutUint16(b[22:], 80)
		binary.BigEndian.PutUint32(b[24:], seq)
		copy(b[40:], data)
		return b
	}
	first := "GET /one HTTP/1.1\r\nHost: example.org\r\n\r\n"
	h.observe(func() []byte { b := packet(1, ""); b[33] = 2; return b }(), 1, now)
	a := h.observe(packet(2, first), 1, now)
	second := "GET /two HTTP/1.1\r\nHost: example.org\r\n\r\n"
	b := h.observe(packet(2+uint32(len(first)), second), 1, now)
	if a == nil || b == nil || a.RequestID == b.RequestID || !b.reused || len(h.responses) != 1 {
		t.Fatalf("keep-alive requests were not separated: %+v %+v", a, b)
	}
}

func TestHTTPResponsePreview(t *testing.T) {
	vm, err := bpf.NewVM(httpUDPFilter())
	if err != nil {
		t.Fatal(err)
	}
	var h httpTracker
	now := time.Now()
	ack := uint32(900)
	send := func(reverse bool, seq uint32, flags byte, data string) *HTTPPreview {
		b := make([]byte, 40+len(data))
		b[0] = 69
		b[9] = 6
		b[32] = 80
		b[33] = flags
		b[12], b[16], b[21], b[23] = 1, 2, 99, 80
		if reverse {
			b[12], b[16], b[21], b[23] = 2, 1, 80, 99
		}
		binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
		binary.BigEndian.PutUint32(b[24:], seq)
		binary.BigEndian.PutUint32(b[28:], ack)
		copy(b[40:], data)
		if n, _ := vm.Run(b); n == 0 {
			t.Fatal("filtered")
		}
		return h.observe(b, 1, now)
	}
	start := func() *HTTPPreview {
		send(false, 1, 2, "")
		return send(false, 2, 16, "GET / HTTP/1.1\r\nHost: example.org\r\n\r\n")
	}
	h.excludeHost = "127.0.0.1"
	send(false, 1, 2, "")
	send(true, 899, 18, "")
	send(false, 2, 16, "")
	first := send(false, 2, 24, "GET / HTTP/1.1\r\nHost: www.baidu.com\r\nUser-Agent: curl\r\nAccept: */*\r\n\r\n")
	now = now.Add(14 * time.Millisecond)
	send(true, 900, 16, "")
	answer := send(true, 900, 24, "HTTP/1.1 200 OK\r\nContent-Length: 1008\r\n\r\n"+strings.Repeat("x", 1008))
	if first == nil || answer == nil || answer.Status != 200 || answer.RequestID != first.RequestID || answer.Host != "www.baidu.com" {
		t.Fatal(first, answer)
	}
	req := start()
	now = now.Add(15 * time.Millisecond)
	part := "HTTP/1.1 100 Continue\r\n\r\nHTTP/1.1 40"
	if send(true, 900, 16, part) != nil || send(true, 900, 16, part) != nil {
		t.Fatal("partial")
	}
	now = now.Add(time.Millisecond)
	res := send(true, 900+uint32(len(part)), 16, "4 Not Found\r\nSet-Cookie: secret\r\n\r\nsecret")
	raw, _ := json.Marshal(res)
	if req == nil || res == nil || res.Status != 404 || res.Kind != "http_response" || res.RequestID == "" || res.RequestID != req.RequestID || res.HeaderDurationNS == nil || *res.HeaderDurationNS != 16000000 || strings.Contains(string(raw), "secret") {
		t.Fatal(string(raw))
	}
	full := "HTTP/1.1 200 OK\r\n\r\n"
	get := "GET / HTTP/1.1\r\nHost: example.org\r\n\r\n"
	start()
	reply := "HTTP/1.1 200 OK\r\nContent-Length: 19\r\n\r\n"
	send(true, 900, 16, reply)
	if send(true, 900+uint32(len(reply)), 16, full) != nil {
		t.Fatal("response body interpreted as second status")
	}
	send(false, 1, 2, "")
	post := "POST / HTTP/1.1\r\nHost: example.org\r\nContent-Length: 37\r\n\r\n"
	a := send(false, 2, 16, post)
	if len(get) != 37 || send(false, 2+uint32(len(post)), 16, get) != nil {
		t.Fatal("request body interpreted as GET", len(get))
	}
	empty := "HTTP/1.1 204 No Content\r\n\r\n"
	if response := send(true, 900, 16, empty); a == nil || response == nil || response.RequestID != a.RequestID {
		t.Fatal("POST response mismatch")
	}
	ack += uint32(len(empty))
	b := send(false, 2+uint32(len(post)+len(get)), 16, get)
	if b == nil || b.RequestID == a.RequestID {
		t.Fatal("missing subsequent GET")
	}
	if response := send(true, ack, 16, full); response == nil || response.RequestID != b.RequestID {
		t.Fatal("GET response mismatch")
	}
	ack = 900
	chunked := "POST / HTTP/1.1\r\nHost: example.org\r\nTransfer-Encoding: chunked\r\n\r\n"
	for _, split := range []int{0, 1, 7, 42} {
		send(false, 1, 2, "")
		body := "25;x=y\r\n" + get + "\r\n0\r\nX-Test: ok\r\n\r\n"
		first := send(false, 2, 16, chunked+body[:split])
		if first == nil {
			t.Fatal("no chunked POST")
		}
		for j := split; j < len(body); j++ {
			if send(false, 2+uint32(len(chunked)+j), 16, body[j:j+1]) != nil {
				t.Fatal("body emitted")
			}
		}
		if reply := send(true, 900, 16, empty); reply == nil || reply.RequestID != first.RequestID {
			t.Fatal("chunked response")
		}
		ack += uint32(len(empty))
		next := send(false, 2+uint32(len(chunked)+len(body)), 16, get)
		if next == nil || !next.reused || next.Method != "GET" {
			t.Fatalf("lost GET at split %d", split)
		}
		if reply := send(true, ack, 16, full); reply == nil || reply.RequestID != next.RequestID {
			t.Fatal("wrong GET response")
		}
		ack = 900
	}
	a = start()
	send(false, 2+uint32(len(get)), 16, get)
	if response := send(true, 900, 16, full); response == nil || response.RequestID != a.RequestID {
		t.Fatal("pipelined request overwrote first ID")
	}
	if send(true, 900, 16, full) != nil {
		t.Fatal("duplicate")
	}
	start()
	if send(true, 901, 16, full) != nil {
		t.Fatal("gap")
	}
	start()
	now = now.Add(11 * time.Second)
	if send(true, 900, 16, full) != nil {
		t.Fatal("expired")
	}
	start()
	send(false, 80, 2, "")
	if send(true, 900, 16, full) != nil {
		t.Fatal("reuse")
	}
	h.policy = &HTTPPolicy{}
	send(false, 1, 2, "")
	send(false, 2, 16, "GET / HTTP/1.1\r\nHost: "+strings.Repeat("a", 8192))
	if h.policy.RequestHeaderLimitHits.Load() != 1 || len(h.pending) != 0 {
		t.Fatal("request header limit")
	}
	start()
	if send(true, 900, 17, "HTTP/1.1 200 OK\r\n") != nil || len(h.responses) != 0 {
		t.Fatal("truncated FIN")
	}
	start()
	if send(true, 900, 16, "HTTP/1.1 200 OK\r\nX: "+strings.Repeat("a", 8192)+"\r\n\r\n") != nil || len(h.responses) != 0 {
		t.Fatal("oversized")
	}
	start()
	zero := send(true, 900, 16, full)
	if zero == nil || zero.HeaderDurationNS == nil || *zero.HeaderDurationNS != 0 || zero.Status != 200 {
		t.Fatal("zero duration", zero)
	}
	if h.policy.ResponseHeaderLimitHits.Load() != 1 || h.policy.RequestHeaderLimitHits.Load() != 1 {
		t.Fatal("only oversized headers should count")
	}
}
