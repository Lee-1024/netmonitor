package collector

import (
	"encoding/binary"
	"net/netip"
	"time"
)

type DNSPacket struct {
	Kind        string    `json:"kind"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	ObservedAt  time.Time `json:"observed_at"`
	DNSMessage
}

// decodeDNSPacket 处理未分片的 IPv4 和无扩展头的 IPv6 UDP 报文。
func decodeDNSPacket(packet []byte) (DNSPacket, bool) {
	if len(packet) < 20 {
		return DNSPacket{}, false
	}
	var source, destination netip.Addr
	var offset, end int
	switch packet[0] >> 4 {
	case 4:
		offset, end = int(packet[0]&15)*4, int(binary.BigEndian.Uint16(packet[2:4]))
		if offset < 20 || packet[9] != 17 || binary.BigEndian.Uint16(packet[6:8])&0x3fff != 0 {
			return DNSPacket{}, false
		}
		source = netip.AddrFrom4([4]byte(packet[12:16]))
		destination = netip.AddrFrom4([4]byte(packet[16:20]))
	case 6:
		if len(packet) < 40 || packet[6] != 17 {
			return DNSPacket{}, false
		}
		offset, end = 40, 40+int(binary.BigEndian.Uint16(packet[4:6]))
		source = netip.AddrFrom16([16]byte(packet[8:24]))
		destination = netip.AddrFrom16([16]byte(packet[24:40]))
	default:
		return DNSPacket{}, false
	}
	if end > len(packet) || end-offset < 8 {
		return DNSPacket{}, false
	}
	udp := packet[offset:end]
	from, to, length := binary.BigEndian.Uint16(udp), binary.BigEndian.Uint16(udp[2:]), int(binary.BigEndian.Uint16(udp[4:]))
	if (from != 53 && to != 53) || length < 8 || length > len(udp) {
		return DNSPacket{}, false
	}
	message, err := DecodeDNS(udp[8:length])
	if err != nil {
		return DNSPacket{}, false
	}
	return DNSPacket{
		Kind: "dns_packet", Source: netip.AddrPortFrom(source, from).String(),
		Destination: netip.AddrPortFrom(destination, to).String(), ObservedAt: time.Now().UTC(),
		DNSMessage: message,
	}, true
}
