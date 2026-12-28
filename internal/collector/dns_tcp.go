package collector

import (
	"encoding/binary"
	"time"

	"golang.org/x/net/bpf"
)

// HTTP 白名单不改变 DNS 监听范围。
func packetFilter(enabled bool, ports httpPorts) []bpf.Instruction {
	if !enabled {
		return captureFilter(httpPorts{53: true})
	}
	if len(ports) == 0 || ports[53] {
		return captureFilter(ports)
	}
	all := httpPorts{53: true}
	for p := range ports {
		all[p] = true
	}
	return captureFilter(all)
}

type dnsStream struct {
	next uint32
	last time.Time
	buf  []byte
}
type dnsStreams map[httpKey]*dnsStream

func (streams dnsStreams) expire(now time.Time) {
	for k, s := range streams {
		if now.Sub(s.last) >= 30*time.Second {
			delete(streams, k)
		}
	}
}

// 只从握手开始读取长度前缀，缺段后不猜测下一个消息边界。
func (streams dnsStreams) observe(raw []byte, iface int, at time.Time, emit func(DNSPacket) error) (bool, error) {
	k, t, size, ok := tcpSegment(raw, iface)
	if !ok || k.src.Port() != 53 && k.dst.Port() != 53 {
		return false, nil
	}
	seq, flags := binary.BigEndian.Uint32(t[4:]), t[13]
	reverse := httpKey{k.dst, k.src, iface}
	if flags&4 != 0 {
		delete(streams, k)
		delete(streams, reverse)
		return true, nil
	}
	if flags&2 != 0 {
		if flags&16 == 0 {
			delete(streams, reverse)
		}
		delete(streams, k)
		if len(streams) >= 256 {
			return true, nil
		}
		seq++
		streams[k] = &dnsStream{next: seq, last: at}
	}
	s := streams[k]
	if s == nil {
		return true, nil
	}
	if flags&1 != 0 {
		defer delete(streams, k)
	}
	data := t[size:]
	if len(data) == 0 {
		return true, nil
	}
	if seq != s.next {
		if int32(s.next-seq) >= int32(len(data)) {
			return true, nil
		}
		delete(streams, k)
		return true, nil
	}
	s.last = at
	s.next += uint32(len(data))
	s.buf = append(s.buf, data...)
	for len(s.buf) >= 2 {
		n := int(binary.BigEndian.Uint16(s.buf))
		if n < 12 {
			delete(streams, k)
			return true, nil
		}
		if len(s.buf) < n+2 {
			break
		}
		msg, err := DecodeDNS(s.buf[2 : n+2])
		if err == nil {
			packet := DNSPacket{Kind: "dns_packet", Transport: "tcp", Source: k.src.String(), Destination: k.dst.String(), ObservedAt: at.UTC(), DNSMessage: msg}
			if err := emit(packet); err != nil {
				return true, err
			}
		}
		s.buf = s.buf[n+2:]
	}
	if len(s.buf) == 0 {
		s.buf = nil
	}
	return true, nil
}
