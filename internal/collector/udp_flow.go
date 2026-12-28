package collector

import (
	"net/netip"
	"time"

	"golang.org/x/net/bpf"
)

// IPv4 和 IPv6 基本头的协议字段分别位于第 9 和第 6 字节。
var udpFilter = []bpf.Instruction{
	bpf.LoadAbsolute{Off: 0, Size: 1},
	bpf.ALUOpConstant{Op: bpf.ALUOpAnd, Val: 0xf0},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x40, SkipTrue: 3},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 0x60, SkipFalse: 5},
	bpf.LoadAbsolute{Off: 6, Size: 1},
	bpf.Jump{Skip: 1},
	bpf.LoadAbsolute{Off: 9, Size: 1},
	bpf.JumpIf{Cond: bpf.JumpEqual, Val: 17, SkipFalse: 1},
	bpf.RetConstant{Val: 65575},
	bpf.RetConstant{Val: 0},
}

type UDPFlow struct {
	Namespace        string     `json:"network_namespace,omitempty"`
	Direction        string     `json:"direction"`
	SenderCandidates []TCPOwner `json:"sender_candidates,omitempty"`
	OwnerCandidates  []TCPOwner `json:"owner_candidates,omitempty"`
	OwnerSampledAt   *time.Time `json:"owner_sampled_at,omitempty"`
	Kind             string     `json:"kind"`
	Source           string     `json:"source"`
	Destination      string     `json:"destination"`
	InterfaceIndex   int        `json:"interface_index"`
	Outgoing         *bool      `json:"outgoing,omitempty"`
	FirstAt          time.Time  `json:"first_at"`
	LastAt           time.Time  `json:"last_at"`
	Datagrams        uint64     `json:"datagrams"`
	PayloadBytes     uint64     `json:"payload_bytes"`
}

type udpFlowKey struct {
	source, destination  netip.AddrPort
	ifindex              int
	namespace, direction string
}

type udpFlows struct {
	flows map[udpFlowKey]*UDPFlow
	limit int
}

func newUDPFlows(limit int) *udpFlows {
	return &udpFlows{flows: make(map[udpFlowKey]*UDPFlow), limit: limit}
}

func (f *udpFlows) add(packet udpPacket, ifindex int, namespace, direction string, at time.Time) bool {
	key := udpFlowKey{packet.source, packet.destination, ifindex, namespace, direction}
	flow := f.flows[key]
	if flow == nil {
		if len(f.flows) >= f.limit {
			return false
		}
		flow = &UDPFlow{Kind: "udp_flow", Source: packet.source.String(), Destination: packet.destination.String(),
			InterfaceIndex: ifindex, Namespace: namespace, Direction: direction, FirstAt: at}
		if direction != "unknown" {
			outgoing := direction == "outgoing"
			flow.Outgoing = &outgoing
		}
		f.flows[key] = flow
	}
	flow.LastAt = at
	flow.Datagrams++
	flow.PayloadBytes += uint64(len(packet.payload))
	return true
}

// flushExpired 结束空闲流，并分段上报持续活跃的流。
func (f *udpFlows) flushExpired(now time.Time, emit func(UDPFlow) error) error {
	for key, flow := range f.flows {
		if now.Sub(flow.LastAt) < 10*time.Second && now.Sub(flow.FirstAt) < 30*time.Second {
			continue
		}
		if err := emit(*flow); err != nil {
			return err
		}
		delete(f.flows, key)
	}
	return nil
}
