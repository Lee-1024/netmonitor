package collector

import (
	"encoding/binary"
	"encoding/hex"
	"testing"

	"golang.org/x/net/bpf"
)

func TestDNSPacketFilterAndDecode(t *testing.T) {
	message, err := hex.DecodeString("123401000001000000000000076578616d706c6503636f6d0000010001")
	if err != nil {
		t.Fatal(err)
	}
	filter, err := bpf.NewVM(dnsFilter)
	if err != nil {
		t.Fatal(err)
	}
	for _, header := range []int{24, 40} {
		packet := make([]byte, header+8+len(message))
		if header == 24 {
			packet[0], packet[9] = 0x46, 17
			binary.BigEndian.PutUint16(packet[2:], uint16(len(packet)))
		} else {
			packet[0], packet[6] = 0x60, 17
			binary.BigEndian.PutUint16(packet[4:], uint16(len(packet)-40))
		}
		binary.BigEndian.PutUint16(packet[header:], 12345)
		binary.BigEndian.PutUint16(packet[header+2:], 53)
		binary.BigEndian.PutUint16(packet[header+4:], uint16(len(packet)-header))
		copy(packet[header+8:], message)
		if n, err := filter.Run(packet); err != nil || n == 0 {
			t.Fatalf("DNS 应通过过滤: %d %v", n, err)
		}
		if event, ok := decodeDNSPacket(packet); !ok || event.ID != 0x1234 || event.Response {
			t.Fatalf("DNS 查询解码失败: %+v", event)
		}
		binary.BigEndian.PutUint16(packet[header+2:], 123)
		if n, err := filter.Run(packet); err != nil || n != 0 {
			t.Fatalf("非 DNS 应被过滤: %d %v", n, err)
		}
	}
}
