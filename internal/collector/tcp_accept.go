package collector

import (
	"encoding/binary"
	"fmt"
	"net"
	"strconv"
)

// TCPAcceptEvent 表示 TCP 内核接收函数返回了新 socket，早于 syscall 安装 FD。
// 不保证随后 accept 系统调用一定成功，也不将 PID 当作永久进程身份。
type TCPAcceptEvent struct {
	ProcessKey  string `json:"process_key,omitempty"`
	SocketToken string `json:"socket_token,omitempty"`
	Kind        string `json:"kind"`
	KernelNS    uint64 `json:"kernel_ns"`
	PID         uint32 `json:"pid"`
	TID         uint32 `json:"tid"`
	UID         uint32 `json:"uid"`
	Comm        string `json:"comm"`
	Protocol    string `json:"protocol"`
	Local       string `json:"local"`
	Remote      string `json:"remote"`
	Status      string `json:"status"`
}

type socketLayout struct{ Size, Family, LocalPort, RemotePort, Local4, Remote4, Local6, Remote6 int }

func (l socketLayout) endpoints(raw []byte) (string, string, error) {
	if len(raw) < l.Size {
		return "", "", fmt.Errorf("socket 数据截断")
	}
	var local, remote net.IP
	switch binary.NativeEndian.Uint16(raw[l.Family:]) {
	case 2:
		local = net.IP(raw[l.Local4 : l.Local4+4])
		remote = net.IP(raw[l.Remote4 : l.Remote4+4])
	case 10:
		local = net.IP(raw[l.Local6 : l.Local6+16])
		remote = net.IP(raw[l.Remote6 : l.Remote6+16])
	default:
		return "", "", fmt.Errorf("不支持的 socket 地址族")
	}
	// skc_num 为主机序，skc_dport 为网络序，两者不可使用同一种解码。
	return net.JoinHostPort(local.String(), strconv.Itoa(int(binary.NativeEndian.Uint16(raw[l.LocalPort:])))), net.JoinHostPort(remote.String(), strconv.Itoa(int(binary.BigEndian.Uint16(raw[l.RemotePort:])))), nil
}
