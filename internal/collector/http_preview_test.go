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
