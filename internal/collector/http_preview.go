package collector

import (
	"bufio"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"golang.org/x/net/bpf"
	"net/http"
	"net/netip"
	"net/url"
	"netmonitor/internal/pipeline"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

type HTTPPreview struct {
	reused           bool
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
	ctx = context.WithValue(ctx, excludedHTTPHostKey{}, httpAuthority(excludeHost))
	ctx = context.WithValue(ctx, hostCacheKey{}, newHostCache())
	return context.WithValue(ctx, httpSinkKey{}, emit)
}

func httpAuthority(host string) string {
	if host == "" {
		return ""
	}
	u := url.URL{Host: host}
	port := u.Port()
	if port == "" {
		port = "80"
	}
	return dnsName(u.Hostname()) + ":" + port
}

type httpPortsKey struct{}
type httpPorts map[uint16]bool

func WithHTTPPorts(ctx context.Context, raw string) (context.Context, error) {
	if strings.TrimSpace(raw) == "" {
		return ctx, nil
	}
	ports := httpPorts{}
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.ParseUint(strings.TrimSpace(part), 10, 16)
		if err != nil || n == 0 {
			return ctx, fmt.Errorf("NETMONITOR_HTTP_PORTS 包含无效端口 %q", part)
		}
		ports[uint16(n)] = true
	}
	return context.WithValue(ctx, httpPortsKey{}, ports), nil
}

// 采集 TCP 和 UDP，协议识别由用户态按连接方向完成。
func httpUDPFilter() []bpf.Instruction {
	return []bpf.Instruction{
		bpf.LoadAbsolute{Off: 0, Size: 1},
		bpf.ALUOpConstant{Op: bpf.ALUOpAnd, Val: 0xf0},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x40, SkipTrue: 3},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x60, SkipFalse: 6},
		bpf.LoadAbsolute{Off: 6, Size: 1},
		bpf.Jump{Skip: 1},
		bpf.LoadAbsolute{Off: 9, Size: 1},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 17, SkipTrue: 1},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 6, SkipFalse: 1},
		bpf.RetConstant{Val: 65575},
		bpf.RetConstant{Val: 0},
	}
}

// 短名单直接在套接字过滤，保留双向 TCP 和全部 UDP。长名单沿用用户态过滤。
func captureFilter(ports httpPorts) []bpf.Instruction {
	if len(ports) == 0 || len(ports) > 128 {
		return httpUDPFilter()
	}
	accept := bpf.RetConstant{Val: 65575}
	reject := bpf.RetConstant{Val: 0}
	program := []bpf.Instruction{
		bpf.LoadAbsolute{Off: 0, Size: 1},
		bpf.ALUOpConstant{Op: bpf.ALUOpAnd, Val: 0xf0},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x40, SkipTrue: 4},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x60, SkipFalse: 8},
		bpf.LoadConstant{Dst: bpf.RegX, Val: 40},
		bpf.LoadAbsolute{Off: 6, Size: 1},
		bpf.Jump{Skip: 2},
		bpf.LoadMemShift{Off: 0},
		bpf.LoadAbsolute{Off: 9, Size: 1},
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 17, SkipFalse: 1}, accept,
		bpf.JumpIf{Cond: bpf.JumpEqual, Val: 6, SkipTrue: 1}, reject,
	}
	for _, off := range []uint32{0, 2} {
		program = append(program, bpf.LoadIndirect{Off: off, Size: 2})
		for port := range ports {
			program = append(program, bpf.JumpIf{Cond: bpf.JumpEqual, Val: uint32(port), SkipFalse: 1}, accept)
		}
	}
	return append(program, reject)
}

type httpKey struct {
	src, dst netip.AddrPort
	iface    int
}
type httpHead struct {
	chunks    *chunkCursor
	remaining int64
	reused    bool
	ack       uint32
	next      uint32
	start     time.Time
	data      []byte
}
type policyKey struct{}
type HTTPPolicy struct {
	SYN, Payload                                    atomic.Uint64
	RequestHeaderLimitHits, ResponseHeaderLimitHits atomic.Uint64
	Failed                                          atomic.Bool
	Desired, Active                                 atomic.Pointer[pipeline.AgentConfig]
}

func WithPolicy(ctx context.Context, p *HTTPPolicy) context.Context {
	return context.WithValue(ctx, policyKey{}, p)
}
func (h *httpTracker) timeout() time.Duration {
	if h.limits.TimeoutSeconds == 0 {
		return 10 * time.Second
	}
	return time.Duration(h.limits.TimeoutSeconds) * time.Second
}
func (h *httpTracker) capacity() int {
	if h.limits.MaxConnections == 0 {
		return 1024
	}
	return h.limits.MaxConnections
}
func (h *httpTracker) headerLimit() int {
	if h.limits.MaxHeaderBytes == 0 {
		return 8192
	}
	return h.limits.MaxHeaderBytes
}

type httpTracker struct {
	policy      *HTTPPolicy
	limits      pipeline.HTTPConfig
	ports       httpPorts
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
		if now.Sub(v.start) >= h.timeout() {
			delete(h.responses, k)
		}
	}
	for k, v := range h.pending {
		if now.Sub(v.start) >= h.timeout() {
			delete(h.pending, k)
		}
	}
}
func (h *httpTracker) observe(b []byte, iface int, now time.Time) *HTTPPreview {
	k, t, size, ok := tcpSegment(b, iface)
	if !ok {
		return nil
	}
	seq, flags := binary.BigEndian.Uint32(t[4:]), t[13]
	reverse := httpKey{k.dst, k.src, iface}
	if h.responses[reverse] != nil && flags&2 == 0 {
		if flags&5 != 0 {
			delete(h.pending, reverse)
		}
		return h.response(reverse, seq, flags, t[size:], now)
	}
	if len(h.ports) > 0 && !h.ports[k.dst.Port()] {
		return nil
	}
	if flags&6 != 0 {
		delete(h.responses, k)
	}
	if flags&4 != 0 {
		delete(h.pending, k)
		return nil
	}
	if flags&2 != 0 {
		if flags&16 == 0 && h.policy != nil {
			h.policy.SYN.Add(1)
		}
		delete(h.pending, k)
		if flags&16 != 0 || len(h.pending) >= h.capacity() {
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
	if len(data) > 0 && h.policy != nil {
		h.policy.Payload.Add(1)
	}
	if len(data) == 0 {
		return nil
	}
	if now.Sub(v.start) >= h.timeout() {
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
	if v.chunks != nil {
		rest, done, valid := v.chunks.consume(data)
		if !valid {
			delete(h.pending, k)
			return nil
		}
		v.next += uint32(len(data) - len(rest))
		if !done {
			return nil
		}
		v.chunks = nil
		data = rest
		if len(data) == 0 {
			return nil
		}
	}
	// 只计数跳过固定长度正文，不把正文交给下一次请求的头部解析器。
	if v.remaining > 0 {
		n := min(int64(len(data)), v.remaining)
		v.remaining -= n
		v.next += uint32(n)
		data = data[n:]
		if len(data) == 0 {
			return nil
		}
	}
	if len(v.data) == 0 {
		v.ack = binary.BigEndian.Uint32(t[8:])
	}
	limit := h.headerLimit()
	buffered := len(v.data) + len(data)
	v.next += uint32(len(data))
	v.data = append(v.data, data[:min(len(data), limit-len(v.data))]...)
	if len(v.data) <= 8 || buffered == len(data) {
		valid := false
		for _, method := range []string{"GET ", "POST ", "PUT ", "PATCH ", "HEAD ", "DELETE ", "OPTIONS "} {
			n := min(len(method), len(v.data))
			if string(v.data[:n]) == method[:n] {
				valid = true
				break
			}
		}
		if !valid {
			delete(h.pending, k)
			return nil
		}
	}
	i := bytes.Index(v.data, []byte("\r\n\r\n"))
	if i < 0 && len(v.data) < limit {
		return nil
	}
	delete(h.pending, k)
	if i < 0 {
		if h.policy != nil {
			h.policy.RequestHeaderLimitHits.Add(1)
		}
		return nil
	}
	r, err := http.ReadRequest(bufio.NewReader(bytes.NewReader(v.data[:i+4])))
	if err != nil || r.ProtoMajor != 1 || r.ProtoMinor > 1 || r.Host == "" || len(r.Host) > 255 || !r.URL.IsAbs() && !bytes.HasPrefix([]byte(r.RequestURI), []byte("/")) {
		return nil
	}
	// 按管理端主机和端口排除，保留同机其他业务端口。
	if h.excludeHost != "" && httpAuthority(r.Host) == h.excludeHost {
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
	req.reused = v.reused
	// 未完成的响应仍属于较早的请求。流水线场景保留请求记录，停止后续配对。
	if h.responses[k] != nil {
		return &req
	}
	if flags&16 != 0 && len(h.responses) < h.capacity() {
		if h.responses == nil {
			h.responses = make(map[httpKey]*responseHead)
		}
		h.responses[k] = &responseHead{request: req, start: now, next: v.ack}
	}
	// 不确定下一条消息边界时停止跟踪，直到新 SYN。
	remaining := r.ContentLength - int64(buffered-i-4)
	if flags&1 == 0 && !r.Close && r.Header.Get("Upgrade") == "" {
		next := &httpHead{next: v.next, start: now, reused: true}
		if len(r.TransferEncoding) == 1 && r.TransferEncoding[0] == "chunked" {
			next.chunks = &chunkCursor{}
			rest, done, valid := next.chunks.consume(data[len(data)-(buffered-i-4):])
			if !valid || len(rest) > 0 {
				return &req
			}
			if done {
				next.chunks = nil
			}
		} else if len(r.TransferEncoding) == 0 && remaining >= 0 {
			next.remaining = remaining
		} else {
			return &req
		}
		h.pending[k] = next
	}
	return &req
}

func tcpSegment(b []byte, iface int) (httpKey, []byte, int, bool) {
	if len(b) < 40 {
		return httpKey{}, nil, 0, false
	}
	var src, dst netip.Addr
	var off, end int
	switch b[0] >> 4 {
	case 4:
		if b[9] != 6 || binary.BigEndian.Uint16(b[6:])&0x3fff != 0 {
			return httpKey{}, nil, 0, false
		}
		off, end = int(b[0]&15)*4, int(binary.BigEndian.Uint16(b[2:]))
		src, dst = netip.AddrFrom4([4]byte(b[12:16])), netip.AddrFrom4([4]byte(b[16:20]))
	case 6:
		if b[6] != 6 {
			return httpKey{}, nil, 0, false
		}
		off, end = 40, 40+int(binary.BigEndian.Uint16(b[4:]))
		src, dst = netip.AddrFrom16([16]byte(b[8:24])), netip.AddrFrom16([16]byte(b[24:40]))
	default:
		return httpKey{}, nil, 0, false
	}
	if off < 20 || end > len(b) || end < off+20 {
		return httpKey{}, nil, 0, false
	}
	t := b[off:end]
	size := int(t[12]>>4) * 4
	if size < 20 || size > len(t) {
		return httpKey{}, nil, 0, false
	}
	k := httpKey{netip.AddrPortFrom(src, binary.BigEndian.Uint16(t)), netip.AddrPortFrom(dst, binary.BigEndian.Uint16(t[2:])), iface}
	return k, t, size, true
}
