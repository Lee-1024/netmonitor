//go:build linux

package collector

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"time"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// WatchDNS 被动观察当前网络命名空间，回环仅保留接收副本。
func WatchDNS(ctx context.Context, ready func(), emit func(DNSPacket) error, emitFlow func(UDPFlow) error) error {
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("打开 DNS 采集套接字: %w", err)
	}
	defer unix.Close(fd)
	code, err := bpf.Assemble(udpFilter)
	if err != nil {
		return err
	}
	filter := make([]unix.SockFilter, len(code))
	for i, ins := range code {
		filter[i] = unix.SockFilter{Code: ins.Op, Jt: ins.Jt, Jf: ins.Jf, K: ins.K}
	}
	if err = unix.SetsockoptSockFprog(fd, unix.SOL_SOCKET, unix.SO_ATTACH_FILTER, &unix.SockFprog{Len: uint16(len(filter)), Filter: &filter[0]}); err != nil {
		return fmt.Errorf("设置 DNS 过滤器: %w", err)
	}
	var protocolBytes [2]byte
	binary.BigEndian.PutUint16(protocolBytes[:], unix.ETH_P_ALL)
	protocol := binary.NativeEndian.Uint16(protocolBytes[:])
	if err = unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: protocol}); err != nil {
		return err
	}
	ready()
	flows := newUDPFlows(4096)
	loss, _ := ctx.Value(lossCountersKey{}).(*LossCounters)
	// PACKET_STATISTICS 的计数在读取后清零，逐次累加到心跳计数。
	readDrops := func() {
		if loss == nil {
			return
		}
		stats, err := unix.GetsockoptTpacketStats(fd, unix.SOL_PACKET, unix.PACKET_STATISTICS)
		if err == nil {
			loss.UDPSocketDrops.Add(uint64(stats.Drops))
		}
		loss.UDPSocketStatsAvailable.Store(err == nil)
	}
	readDrops()
	nextFlush := time.Now().Add(time.Second)
	buffer := make([]byte, 65575)
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for ctx.Err() == nil {
		if now := time.Now(); !now.Before(nextFlush) {
			readDrops()
			if err := flows.flushExpired(now, emitFlow); err != nil {
				return err
			}
			nextFlush = now.Add(time.Second)
		}
		available, err := unix.Poll(poll, 250)
		if errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		if available == 0 {
			continue
		}
		n, address, err := unix.Recvfrom(fd, buffer, 0)
		if errors.Is(err, unix.EAGAIN) || errors.Is(err, unix.EINTR) {
			continue
		}
		if err != nil {
			return err
		}
		link, ok := address.(*unix.SockaddrLinklayer)
		if !ok || (link.Hatype == unix.ARPHRD_LOOPBACK && link.Pkttype == unix.PACKET_OUTGOING) {
			continue
		}
		if packet, ok := decodeUDPPacket(buffer[:n]); ok {
			if !flows.add(packet, int(link.Ifindex), link.Pkttype == unix.PACKET_OUTGOING, time.Now()) && loss != nil {
				loss.UDPFlowOverflow.Add(1)
			}
		}
		if event, ok := decodeDNSPacket(buffer[:n]); ok {
			if err := emit(event); err != nil {
				return err
			}
		}
	}
	return nil
}
