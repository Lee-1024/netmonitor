package collector

import (
	"bufio"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"strconv"
	"strings"
)

// TCPConnection 是当前网络命名空间的瞬时连接，不能推断连接发起方向或开始时间。
type TCPConnection struct {
	Namespace string     `json:"network_namespace,omitempty"`
	Kind      string     `json:"kind"`
	Source    string     `json:"source"`
	Local     string     `json:"local"`
	Remote    string     `json:"remote"`
	State     string     `json:"state"`
	Inode     string     `json:"inode"`
	Owners    []TCPOwner `json:"owners"`
}

// TCPOwner 仅表示扫描时持有该 socket 的进程；共享 socket 可对应多个进程。
type TCPOwner struct {
	ProcessKey string `json:"process_key,omitempty"`
	PID        int    `json:"pid"`
	Comm       string `json:"comm"`
}

// ReadTCPSnapshot 解析 proc 网络表；任何畸形行显式报错，避免静默丢弃记录。
func ReadTCPSnapshot(root fs.FS) ([]TCPConnection, error) {
	return readSocketSnapshot(root, "tcp")
}

// ReadUDPSnapshot 返回当前命名空间的 UDP 套接字。
func ReadUDPSnapshot(root fs.FS) ([]TCPConnection, error) {
	return readSocketSnapshot(root, "udp")
}

func readSocketSnapshot(root fs.FS, protocol string) ([]TCPConnection, error) {
	rows := []TCPConnection{}
	for _, name := range []string{"net/" + protocol, "net/" + protocol + "6"} {
		f, err := root.Open(name)
		if err != nil {
			if name == "net/udp6" && errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return nil, fmt.Errorf("打开 %s: %w", name, err)
		}
		scanner := bufio.NewScanner(f)
		line := 0
		for scanner.Scan() {
			line++
			if line == 1 {
				continue
			}
			fields := strings.Fields(scanner.Text())
			if len(fields) == 0 {
				continue
			}
			if len(fields) < 10 {
				f.Close()
				return nil, fmt.Errorf("%s 第 %d 行字段不足", name, line)
			}
			local, e1 := tcpAddress(fields[1])
			remote, e2 := tcpAddress(fields[2])
			if e1 != nil || e2 != nil {
				f.Close()
				return nil, fmt.Errorf("%s 第 %d 行地址非法", name, line)
			}
			states := map[string]string{"01": "established", "02": "syn_sent", "03": "syn_recv", "04": "fin_wait1", "05": "fin_wait2", "06": "time_wait", "07": "close", "08": "close_wait", "09": "last_ack", "0A": "listen", "0B": "closing", "0C": "new_syn_recv"}
			state, ok := states[fields[3]]
			if !ok {
				state = "unknown_" + fields[3]
			}
			if protocol == "udp" {
				state = "bound"
				if _, port, _ := net.SplitHostPort(remote); port != "0" {
					state = "connected"
				}
			}
			rows = append(rows, TCPConnection{Kind: protocol + "_snapshot", Source: "proc_snapshot", Local: local, Remote: remote, State: state, Inode: fields[9], Owners: []TCPOwner{}})
		}
		err = scanner.Err()
		f.Close()
		if err != nil {
			return nil, err
		}
	}
	return rows, nil
}

// proc 地址以本机字节序的 32 位字输出，每个字分别还原，支持 IPv4/IPv6。
func tcpAddress(value string) (string, error) {
	host, port, ok := strings.Cut(value, ":")
	if !ok {
		return "", fmt.Errorf("缺少端口")
	}
	raw, err := hex.DecodeString(host)
	if err != nil || (len(raw) != 4 && len(raw) != 16) {
		return "", fmt.Errorf("非法 IP")
	}
	for i := 0; i < len(raw); i += 4 {
		word := binary.BigEndian.Uint32(raw[i : i+4])
		binary.NativeEndian.PutUint32(raw[i:i+4], word)
	}
	n, err := strconv.ParseUint(port, 16, 16)
	if err != nil {
		return "", err
	}
	return net.JoinHostPort(net.IP(raw).String(), strconv.FormatUint(n, 10)), nil
}
