package collector

import (
	"encoding/binary"
	"encoding/json"
	"golang.org/x/net/bpf"
	"strings"
	"testing"
	"time"
)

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
	other := packet(1, 2, "")
	other[23] = 81
	if n, _ := vm.Run(other); n != 0 {
		t.Fatal("port")
	}
	other[9] = 17
	if n, _ := vm.Run(other); n == 0 {
		t.Fatal("UDP")
	}
}

func TestHTTPResponsePreview(t *testing.T) {
	vm, err := bpf.NewVM(httpUDPFilter())
	if err != nil {
		t.Fatal(err)
	}
	var h httpTracker
	now := time.Now()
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
		binary.BigEndian.PutUint32(b[28:], 900)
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
}
