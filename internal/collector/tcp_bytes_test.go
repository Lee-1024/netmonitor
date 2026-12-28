package collector

import (
	"encoding/binary"
	"testing"
)

func TestTCPByteAvailability(t *testing.T) {
	var sample [24]byte
	if decodeTCPBytes(sample[:]) != nil {
		t.Fatal("无有效标记不能返回零字节")
	}
	binary.NativeEndian.PutUint64(sample[8:], 4096)
	binary.NativeEndian.PutUint64(sample[16:], 1)
	counters := decodeTCPBytes(sample[:])
	if counters == nil || counters.Sent != 0 || counters.Received != 4096 {
		t.Fatalf("计数解码错误: %+v", counters)
	}
	cache := newSummaryCache(1)
	summary := cache.Apply(TCPStateEvent{SocketToken: "socket", NewState: "close", Bytes: counters})
	if summary == nil || summary.Bytes == nil || summary.Bytes.Received != 4096 {
		t.Fatalf("连接摘要缺少计数: %+v", summary)
	}
}

func TestRetransmitAvailability(t *testing.T) {
	var b [24]byte
	binary.NativeEndian.PutUint32(b[16:], 1)
	if decodeTCPBytes(b[:]).RetransmittedSegments != nil {
		t.Fatal("unknown retransmits")
	}
	binary.NativeEndian.PutUint32(b[16:], 3)
	for _, n := range []uint32{0, 42} {
		binary.NativeEndian.PutUint32(b[20:], n)
		if v := decodeTCPBytes(b[:]).RetransmittedSegments; v == nil || *v != n {
			t.Fatal(v)
		}
	}
}
