package collector

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"golang.org/x/net/bpf"
	"net/http"
	"net/netip"
	"net/url"
	"time"
)

type HTTPPreview struct {
	RequestID        string    `json:"request_id"`
	Status           int       `json:"status,omitempty"`
	HeaderDurationNS *int64    `json:"header_duration_ns,omitempty"`
	Kind             string    `json:"kind"`
	Method           string    `json:"method"`
	Host             string    `json:"host"`
	Source           string    `json:"source"`
	Destination      string    `json:"destination"`
	ObservedAt       time.Time `json:"observed_at"`
}
type httpSinkKey struct{}
type excludedHTTPHostKey struct{}

func WithHTTPPreview(ctx context.Context, excludeHost string, emit func(HTTPPreview) error) context.Context {
	ctx = context.WithValue(ctx, excludedHTTPHostKey{}, dnsName(excludeHost))
	ctx = context.WithValue(ctx, hostCacheKey{}, newHostCache())
	return context.WithValue(ctx, httpSinkKey{}, emit)
}

// 保留 UDP，额外放行 IPv4 TCP 源或目的端口 80。IPv6 仅放行 UDP。
func httpUDPFilter() []bpf.Instruction {
	return []bpf.Instruction{
		bpf.LoadAbsolute{Off: 0, Size: 1},
		bpf.ALUOpConstant{Op: bpf.ALUOpAnd, Val: 0xf0},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x40, SkipTrue: 3},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x60, SkipFalse: 11},
		bpf.LoadAbsolute{Off: 6, Size: 1},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 17, SkipTrue: 8, SkipFalse: 9},
		bpf.LoadAbsolute{Off: 9, Size: 1},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 17, SkipTrue: 6},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 6, SkipFalse: 6},
		bpf.LoadMemShift{Off: 0},
		bpf.LoadIndirect{Off: 0, Size: 2},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 80, SkipTrue: 2},
		bpf.LoadIndirect{Off: 2, Size: 2},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 80, SkipFalse: 1},
		bpf.RetConstant{Val: 65575},
		bpf.RetConstant{Val: 0},
	}
}

type httpKey struct {
	src, dst netip.AddrPort
	iface    int
}
type httpHead struct {
	ack   uint32
	next  uint32
	start time.Time
	data  []byte
}
type httpTracker struct {
	excludeHost string
	responses   map[httpKey]*responseHead
	pending     map[httpKey]*httpHead
	sweep       time.Time
}

func (h *httpTracker) expire(now time.Time) {
	if now.Before(h.sweep) {
		return
	}
	h.sweep = now.Add(time.Second)
	for k, v := range h.responses {
		if now.Sub(v.start) >= 10*time.Second {
			delete(h.responses, k)
		}
	}
	for k, v := range h.pending {
		if now.Sub(v.start) >= 10*time.Second {
			delete(h.pending, k)
		}
	}
}
func (h *httpTracker) observe(b []byte, iface int, now time.Time) *HTTPPreview {
	if len(b) < 40 || b[0]>>4 != 4 || b[9] != 6 || binary.BigEndian.Uint16(b[6:])&0x3fff != 0 {
		return nil
	}
	off, end := int(b[0]&15)*4, int(binary.BigEndian.Uint16(b[2:]))
	if off < 20 || end > len(b) || end < off+20 {
		return nil
	}
	t := b[off:end]
	size := int(t[12]>>4) * 4
	if size < 20 || size > len(t) {
		return nil
	}
	k := httpKey{netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[12:16])), binary.BigEndian.Uint16(t)), netip.AddrPortFrom(netip.AddrFrom4([4]byte(b[16:20])), binary.BigEndian.Uint16(t[2:])), iface}
	seq, flags := binary.BigEndian.Uint32(t[4:]), t[13]
	if k.dst.Port() != 80 {
		if k.src.Port() != 80 {
			return nil
		}
		return h.response(httpKey{k.dst, k.src, iface}, seq, flags, t[size:], now)
	}
	if flags&6 != 0 {
		delete(h.responses, k)
	}
	if flags&4 != 0 {
		delete(h.pending, k)
		return nil
	}
	if flags&2 != 0 {
		delete(h.pending, k)
		if flags&16 != 0 || len(h.pending) >= 1024 {
			return nil
		}
		if h.pending == nil {
			h.pending = make(map[httpKey]*httpHead)
		}
		seq++
		h.pending[k] = &httpHead{next: seq, start: now}
	}
	v := h.pending[k]
	if v == nil {
		return nil
	}
	if flags&1 != 0 {
		defer delete(h.pending, k)
	}
	data := t[size:]
	if len(data) == 0 {
		return nil
	}
	if now.Sub(v.start) >= 10*time.Second {
		delete(h.pending, k)
		return nil
	}
	if seq != v.next {
		delta := int32(v.next - seq)
		if delta >= int32(len(data)) && int(delta) <= len(v.data) && bytes.Equal(v.data[len(v.data)-int(delta):][:len(data)], data) {
			return nil
		}
		delete(h.pending, k)
		return nil
	}
	if len(v.data) == 0 {
		v.ack = binary.BigEndian.Uint32(t[8:])
	}
	const limit = 8192
	v.next += uint32(len(data))
	v.data = append(v.data, data[:min(len(data), limit-len(v.data))]...)
	i := bytes.Index(v.data, []byte("\r\n\r\n"))
	if i < 0 && len(v.data) < limit {
		return nil
	}
	if i < 0 {
		return nil
	}
	r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(v.data[:i+4])))
	if err != nil || r.ProtoMajor != 1 || r.ProtoMinor > 1 || r.Host == "" || len(r.Host) > 255 || !r.URL.IsAbs() && !bytes.HasPrefix([]byte(r.RequestURI), []byte("/")) {
		return nil
	}
	// 管理端也使用明文 80 时，仅排除此 Host，避免递归采集上传请求。
	if h.excludeHost != "" && dnsName((&url.URL{Host: r.Host}).Hostname()) == h.excludeHost {
		return nil
	}
	switch r.Method {
	case "GET", "POST", "PUT", "PATCH", "HEAD", "DELETE", "OPTIONS":
	default:
		return nil
	}
	var id [16]byte
	rand.Read(id[:])
	req := HTTPPreview{Kind: "http_request", Method: r.Method, Host: r.Host, Source: k.src.String(), Destination: k.dst.String(), ObservedAt: now.UTC(), RequestID: hex.EncodeToString(id[:])}
	if flags&16 != 0 && len(h.responses) < 1024 {
		if h.responses == nil {
			h.responses = make(map[httpKey]*responseHead)
		}
		h.responses[k] = &responseHead{request: req, start: now, next: v.ack}
	}
	// Keep-alive connections may carry another request. Reset only the
	// completed request buffer and preserve the next TCP sequence number.
	v.data = nil
	v.start = now
	if flags&1 != 0 {
		delete(h.pending, k)
	}
	return &req
}
