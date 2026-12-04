package collector

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
)

// ConnectEvent 描述 connect 系统调用，不保证 socket 是 TCP（UDP 也可以 connect）。
// enter 与 return 通过 PID/TID 对照，不在用户态强行关联，避免跨 CPU 到达乱序误配。
type ConnectEvent struct {
	Kind          string `json:"kind"`
	KernelNS      uint64 `json:"kernel_ns"`
	PID           uint32 `json:"pid"`
	TID           uint32 `json:"tid"`
	UID           uint32 `json:"uid"`
	Comm          string `json:"comm"`
	FD            *int64 `json:"fd,omitempty"`
	Remote        string `json:"remote,omitempty"`
	Return        *int64 `json:"return,omitempty"`
	Status        string `json:"status"`
	AddressFamily string `json:"address_family,omitempty"`
	ErrorName     string `json:"error_name,omitempty"`
	Protocol      string `json:"protocol"`
}

func decodeConnect(raw []byte) (ConnectEvent, error) {
	if len(raw) < 96 {
		return ConnectEvent{}, fmt.Errorf("connect 事件截断: %d", len(raw))
	}
	order := binary.NativeEndian
	id := order.Uint64(raw[8:16])
	value := int64(order.Uint64(raw[32:40]))
	e := ConnectEvent{KernelNS: order.Uint64(raw), PID: uint32(id >> 32), TID: uint32(id), UID: uint32(order.Uint64(raw[16:])), Comm: string(bytes.TrimRight(raw[48:64], "\x00"))}
	// connect 的地址族不能确定 TCP/UDP；未采集 socket 类型时保持 unknown。
	e.Protocol = "unknown"
	switch order.Uint64(raw[24:]) {
	case 1:
		e.Kind = "connect_enter"
		e.FD = &value
		e.Status = "attempt"
		if int64(order.Uint64(raw[40:])) != 0 {
			e.Status = "address_read_failed"
			return e, nil
		}
		addr := raw[64:96]
		family := order.Uint16(addr)
		e.AddressFamily = fmt.Sprintf("AF_%d", family)
		port := strconv.Itoa(int(binary.BigEndian.Uint16(addr[2:4])))
		switch family {
		case 0:
			e.AddressFamily = "AF_UNSPEC"
			e.Status = "disconnect_attempt"
		case 1:
			e.AddressFamily = "AF_UNIX"
			e.Status = "non_ip_address"
		case 2:
			e.AddressFamily = "AF_INET"
			e.Remote = net.JoinHostPort(net.IP(addr[4:8]).String(), port)
		case 10:
			e.AddressFamily = "AF_INET6"
			host := net.IP(addr[8:24]).String()
			if scope := order.Uint32(addr[24:28]); scope != 0 {
				host += "%" + strconv.FormatUint(uint64(scope), 10)
			}
			e.Remote = net.JoinHostPort(host, port)
		default:
			e.Status = "non_ip_address"
		}
	case 2:
		e.Kind = "connect_return"
		e.Return = &value
		if value < 0 {
			// 数值对应当前已验证的 Linux amd64/arm64 errno ABI，不使用宿主 Windows errno。
			names := map[int64]string{1: "EPERM", 2: "ENOENT", 4: "EINTR", 9: "EBADF", 11: "EAGAIN", 13: "EACCES", 14: "EFAULT", 22: "EINVAL", 88: "ENOTSOCK", 97: "EAFNOSUPPORT", 98: "EADDRINUSE", 99: "EADDRNOTAVAIL", 101: "ENETUNREACH", 104: "ECONNRESET", 106: "EISCONN", 110: "ETIMEDOUT", 111: "ECONNREFUSED", 113: "EHOSTUNREACH", 114: "EALREADY", 115: "EINPROGRESS"}
			e.ErrorName = names[-value]
			if e.ErrorName == "" {
				e.ErrorName = fmt.Sprintf("ERRNO_%d", -value)
			}
		}
		switch value {
		case 0:
			e.Status = "syscall_succeeded"
		case -115:
			e.Status = "in_progress"
		case -114:
			e.Status = "already_in_progress"
		default:
			e.Status = "syscall_failed"
		}
	default:
		return e, fmt.Errorf("未知 connect 事件类型")
	}
	return e, nil
}

// traceField 从目标主机 tracefs 元数据读取偏移，仅接受已实现的 64 位参数布局。
func traceField(format, name string) (int16, error) {
	re := regexp.MustCompile(`field:([^;]+);\s*offset:(\d+);\s*size:(\d+);`)
	for _, m := range re.FindAllStringSubmatch(format, -1) {
		fields := strings.Fields(m[1])
		if len(fields) == 0 || strings.TrimLeft(fields[len(fields)-1], "*") != name {
			continue
		}
		offset, _ := strconv.Atoi(m[2])
		size, _ := strconv.Atoi(m[3])
		if size != 8 || offset < 0 || offset > 256 {
			return 0, fmt.Errorf("字段 %s 布局不支持: offset=%d size=%d", name, offset, size)
		}
		return int16(offset), nil
	}
	return 0, fmt.Errorf("tracepoint 缺少字段 %s", name)
}
