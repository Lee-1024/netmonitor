package collector

import (
	"encoding/binary"
	"net/netip"
	"time"
)

type DNSPacket struct {
	Transport   string    `json:"transport"`
	Kind        string    `json:"kind"`
	Source      string    `json:"source"`
	Destination string    `json:"destination"`
	ObservedAt  time.Time `json:"observed_at"`
	DNSMessage
}

type udpPacket struct {
	source, destination netip.AddrPort
	payload             []byte
}

// decodeUDPPacket 处理未分片的 IPv4 和无扩展头的 IPv6 UDP 报文。
func decodeUDPPacket(packet []byte) (udpPacket, bool) {
	if len(packet) < 20 {
		return udpPacket{}, false
	}
	var source, destination netip.Addr
	var offset, end int
	switch packet[0] >> 4 {
	case 4:
		offset, end = int(packet[0]&15)*4, int(binary.BigEndian.Uint16(packet[2:4]))
		if offset < 20 || packet[9] != 17 || binary.BigEndian.Uint16(packet[6:8])&0x3fff != 0 {
			return udpPacket{}, false
		}
		source = netip.AddrFrom4([4]byte(packet[12:16]))
		destination = netip.AddrFrom4([4]byte(packet[16:20]))
	case 6:
		if len(packet) < 40 || packet[6] != 17 {
			return udpPacket{}, false
		}
		offset, end = 40, 40+int(binary.BigEndian.Uint16(packet[4:6]))
		source = netip.AddrFrom16([16]byte(packet[8:24]))
		destination = netip.AddrFrom16([16]byte(packet[24:40]))
	default:
		return udpPacket{}, false
	}
	if end > len(packet) || end-offset < 8 {
		return udpPacket{}, false
	}
	udp := packet[offset:end]
	from, to, length := binary.BigEndian.Uint16(udp), binary.BigEndian.Uint16(udp[2:]), int(binary.BigEndian.Uint16(udp[4:]))
	if length < 8 || length > len(udp) {
		return udpPacket{}, false
	}
	return udpPacket{netip.AddrPortFrom(source, from), netip.AddrPortFrom(destination, to), udp[8:length]}, true
}
func decodeDNSPacket(packet []byte) (DNSPacket, bool) {
	datagram, ok := decodeUDPPacket(packet)
	if !ok || (datagram.source.Port() != 53 && datagram.destination.Port() != 53) {
		return DNSPacket{}, false
	}
	message, err := DecodeDNS(datagram.payload)
	if err != nil {
		return DNSPacket{}, false
	}
	return DNSPacket{
		Kind: "dns_packet", Transport: "udp", Source: datagram.source.String(),
		Destination: datagram.destination.String(), ObservedAt: time.Now().UTC(),
		DNSMessage: message,
	}, true
}
