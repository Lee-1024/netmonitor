package collector

import (
	"errors"
	"net/netip"
	"testing"
	"time"
)

func TestUDPFlowExpiry(t *testing.T) {
	start := time.Unix(100, 0)
	packet := udpPacket{source: netip.MustParseAddrPort("192.0.2.1:1234"), destination: netip.MustParseAddrPort("192.0.2.2:53"), payload: []byte{1}}
	flows := newUDPFlows(1)
	flows.add(packet, 1, "ns", "outgoing", start)
	flows.add(packet, 1, "ns", "outgoing", start.Add(9*time.Second))
	var emitted []UDPFlow
	emit := func(event UDPFlow) error { emitted = append(emitted, event); return nil }
	if err := flows.flushExpired(start.Add(10*time.Second), emit); err != nil || len(emitted) != 0 {
		t.Fatalf("活跃流不应提前结束: %+v, %v", emitted, err)
	}
	failure := errors.New("写入失败")
	if err := flows.flushExpired(start.Add(19*time.Second), func(UDPFlow) error { return failure }); !errors.Is(err, failure) {
		t.Fatalf("应返回写入错误: %v", err)
	}
	if err := flows.flushExpired(start.Add(19*time.Second), emit); err != nil || len(emitted) != 1 || emitted[0].Datagrams != 2 || emitted[0].PayloadBytes != 2 {
		t.Fatalf("空闲流应保留完整计数: %+v, %v", emitted, err)
	}
	for i := range 30 {
		flows.add(packet, 1, "ns", "outgoing", start.Add(time.Duration(40+i)*time.Second))
	}
	if err := flows.flushExpired(start.Add(70*time.Second), emit); err != nil || len(emitted) != 2 || emitted[1].Datagrams != 30 {
		t.Fatalf("持续活跃的流应定期上报: %+v, %v", emitted, err)
	}
}

func TestUDPIsolation(t *testing.T) {
	f := newUDPFlows(8)
	pkt := udpPacket{source: netip.MustParseAddrPort("[::1]:1"), destination: netip.MustParseAddrPort("[::1]:2")}
	for _, ns := range []string{"net:[1]", "net:[2]"} {
		for _, d := range []string{"incoming", "unknown"} {
			f.add(pkt, 1, ns, d, time.Now())
		}
	}
	if len(f.flows) != 4 {
		t.Fatal("merged namespaces or directions")
	}
	for _, flow := range f.flows {
		if flow.Direction == "unknown" && flow.Outgoing != nil {
			t.Fatal("unknown direction became incoming")
		}
	}
}
