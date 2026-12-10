package collector

import (
	"encoding/binary"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// TCPStateEvent 来自 sock:inet_sock_set_state，明确表示 TCP 状态，而非 connect 返回值。
// 不包含 PID：状态变化可能发生在与持有进程无关的软中断上下文。
type TCPStateEvent struct {
	Bytes       *TCPBytes     `json:"tcp_bytes,omitempty"`
	Kind        string        `json:"kind"`
	KernelNS    uint64        `json:"kernel_ns"`
	Protocol    string        `json:"protocol"`
	Local       string        `json:"local"`
	Remote      string        `json:"remote"`
	OldState    string        `json:"old_state"`
	NewState    string        `json:"new_state"`
	OwnerStatus string        `json:"owner_status"`
	SocketToken string        `json:"socket_token,omitempty"`
	Initiator   *TCPInitiator `json:"initiator,omitempty"`
	Receiver    *TCPInitiator `json:"receiver,omitempty"`
}

type tcpStateLayout struct {
	Offset map[string]int
	Size   int
}

// parseTCPStateLayout 使用本机 tracefs 字段，拒绝未知尺寸和超大上下文，避免猜测内核布局。
func parseTCPStateLayout(format string) (tcpStateLayout, error) {
	layout := tcpStateLayout{Offset: map[string]int{}}
	required := map[string]int{"oldstate": 4, "newstate": 4, "sport": 2, "dport": 2, "family": 2, "protocol": 1, "saddr": 4, "daddr": 4, "saddr_v6": 16, "daddr_v6": 16}
	re := regexp.MustCompile(`field:([^;]+);\s*offset:(\d+);\s*size:(\d+);`)
	for _, m := range re.FindAllStringSubmatch(format, -1) {
		words := strings.Fields(m[1])
		if len(words) == 0 {
			continue
		}
		name := strings.Split(words[len(words)-1], "[")[0]
		expected, ok := required[name]
		if !ok {
			continue
		}
		offset, _ := strconv.Atoi(m[2])
		size, _ := strconv.Atoi(m[3])
		if size != expected || offset < 0 || offset+size > 256 {
			return layout, fmt.Errorf("TCP tracepoint 字段 %s 布局不支持", name)
		}
		layout.Offset[name] = offset
		if offset+size > layout.Size {
			layout.Size = offset + size
		}
	}
	for name := range required {
		if _, ok := layout.Offset[name]; !ok {
			return layout, fmt.Errorf("TCP tracepoint 缺少字段 %s", name)
		}
	}
	return layout, nil
}

func (l tcpStateLayout) Decode(raw []byte, ts uint64) (TCPStateEvent, error) {
	if len(raw) < l.Size {
		return TCPStateEvent{}, fmt.Errorf("TCP 状态事件截断")
	}
	at := func(name string) []byte { return raw[l.Offset[name]:] }
	if at("protocol")[0] != 6 {
		return TCPStateEvent{}, fmt.Errorf("非 TCP 状态事件")
	}
	family := binary.NativeEndian.Uint16(at("family"))
	var local, remote net.IP
	switch family {
	case 2:
		local = net.IP(at("saddr")[:4])
		remote = net.IP(at("daddr")[:4])
	case 10:
		local = net.IP(at("saddr_v6")[:16])
		remote = net.IP(at("daddr_v6")[:16])
	default:
		return TCPStateEvent{}, fmt.Errorf("不支持的 TCP 地址族 %d", family)
	}
	// tracepoint 已将端口转换为主机字节序，不应再次按网络字节序翻转。
	endpoint := func(ip net.IP, name string) string {
		return net.JoinHostPort(ip.String(), strconv.Itoa(int(binary.NativeEndian.Uint16(at(name)))))
	}
	return TCPStateEvent{Kind: "tcp_state", KernelNS: ts, Protocol: "tcp", Local: endpoint(local, "sport"), Remote: endpoint(remote, "dport"), OldState: tcpStateName(binary.NativeEndian.Uint32(at("oldstate"))), NewState: tcpStateName(binary.NativeEndian.Uint32(at("newstate"))), OwnerStatus: "not_correlated"}, nil
}

func tcpStateName(state uint32) string {
	names := map[uint32]string{1: "established", 2: "syn_sent", 3: "syn_recv", 4: "fin_wait1", 5: "fin_wait2", 6: "time_wait", 7: "close", 8: "close_wait", 9: "last_ack", 10: "listen", 11: "closing", 12: "new_syn_recv"}
	if name, ok := names[state]; ok {
		return name
	}
	return fmt.Sprintf("unknown_%d", state)
}
