package collector

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"fmt"
	"net/netip"
	"strings"
)

// TCPFilter 是用户态输出筛选，不降低内核采集量；仅对远端地址/端口及新状态匹配。
type TCPFilter struct {
	remote     netip.Addr
	port       uint16
	localPort  uint16
	eitherPort uint16
	states     map[string]bool
}

func NewTCPFilter(remote string, port int, states string) (TCPFilter, error) {
	return NewTCPFilterWithPorts(remote, port, 0, 0, states)
}

// NewTCPFilterWithPorts 的所有非空条件按 AND 组合，eitherPort 内部按两端 OR 匹配。
func NewTCPFilterWithPorts(remote string, port, localPort, eitherPort int, states string) (TCPFilter, error) {
	f := TCPFilter{states: map[string]bool{}}
	if localPort < 0 || localPort > 65535 || eitherPort < 0 || eitherPort > 65535 {
		return f, fmt.Errorf("local-port 和 port 必须为 0–65535，0 表示不限")
	}
	f.localPort = uint16(localPort)
	f.eitherPort = uint16(eitherPort)
	if remote != "" {
		addr, err := netip.ParseAddr(remote)
		if err != nil {
			return f, fmt.Errorf("remote-ip 必须为 IP 地址: %w", err)
		}
		f.remote = addr.Unmap()
	}
	if port < 0 || port > 65535 {
		return f, fmt.Errorf("remote-port 必须为 0–65535，0 表示不限")
	}
	f.port = uint16(port)
	if states != "" {
		for _, state := range strings.Split(states, ",") {
			state = strings.TrimSpace(state)
			valid := false
			for i := uint32(1); i <= 12; i++ {
				if state == tcpStateName(i) {
					valid = true
					break
				}
			}
			if !valid {
				return f, fmt.Errorf("未知 TCP 状态 %q", state)
			}
			f.states[state] = true
		}
	}
	return f, nil
}

func (f TCPFilter) Match(e TCPStateEvent) bool {
	if len(f.states) > 0 && !f.states[e.NewState] {
		return false
	}
	if !f.remote.IsValid() && f.port == 0 && f.localPort == 0 && f.eitherPort == 0 {
		return true
	}
	endpoint, err := netip.ParseAddrPort(e.Remote)
	if err != nil {
		return false
	}
	if f.localPort != 0 || f.eitherPort != 0 {
		local, err := netip.ParseAddrPort(e.Local)
		if err != nil {
			return false
		}
		if f.localPort != 0 && local.Port() != f.localPort {
			return false
		}
		if f.eitherPort != 0 && local.Port() != f.eitherPort && endpoint.Port() != f.eitherPort {
			return false
		}
	}
	return (!f.remote.IsValid() || endpoint.Addr().Unmap() == f.remote) && (f.port == 0 || endpoint.Port() == f.port)
}

// socketToken 隐藏原始内核指针；标识只在本次采集会话中有意义。
// 指针释放后可能复用，不能当作跨生命周期唯一的 connection_id。
func socketToken(secret []byte, pointer uint64) string {
	if pointer == 0 {
		return ""
	}
	var data [8]byte
	binary.LittleEndian.PutUint64(data[:], pointer)
	mac := hmac.New(sha256.New, secret)
	_, _ = mac.Write(data[:])
	return hex.EncodeToString(mac.Sum(nil))
}
