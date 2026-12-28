//go:build linux

package collector

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"netmonitor/internal/pipeline"
	"os"
	"time"

	"golang.org/x/net/bpf"
	"golang.org/x/sys/unix"
)

// WatchDNS 被动观察当前网络命名空间，回环仅保留接收副本。
func WatchDNS(ctx context.Context, ready func(), emit func(DNSPacket) error, emitFlow func(UDPFlow) error) (result error) {
	defer func() { finishModule(ctx, "packet", result) }()
	fd, err := unix.Socket(unix.AF_PACKET, unix.SOCK_DGRAM|unix.SOCK_CLOEXEC|unix.SOCK_NONBLOCK, 0)
	if err != nil {
		return fmt.Errorf("打开 DNS 采集套接字: %w", err)
	}
	defer unix.Close(fd)
	emitHTTP, _ := ctx.Value(httpSinkKey{}).(func(HTTPPreview) error)
	policy, _ := ctx.Value(policyKey{}).(*HTTPPolicy)
	var tracker httpTracker
	enabled := emitHTTP != nil
	apply := func(cfg *pipeline.AgentConfig) error {
		program := packetFilter(false, nil)
		next := httpTracker{policy: policy}
		active := emitHTTP != nil && (cfg == nil || cfg.HTTP.Enabled)
		if active {
			next.ports, _ = ctx.Value(httpPortsKey{}).(httpPorts)
			next.excludeHost, _ = ctx.Value(excludedHTTPHostKey{}).(string)
			if cfg != nil {
				next.limits = cfg.HTTP
				next.ports = httpPorts{}
				for _, port := range cfg.HTTP.ParsePorts {
					next.ports[port] = true
				}
			}
			program = packetFilter(true, next.ports)
		}
		code, err := bpf.Assemble(program)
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
		tracker = next
		enabled = active
		if policy != nil {
			policy.Active.Store(cfg)
		}
		return nil
	}
	var initial *pipeline.AgentConfig
	if policy != nil {
		initial = policy.Desired.Load()
	}
	if err := apply(initial); err != nil {
		return err
	}
	var protocolBytes [2]byte
	binary.BigEndian.PutUint16(protocolBytes[:], unix.ETH_P_ALL)
	protocol := binary.NativeEndian.Uint16(protocolBytes[:])
	if err = unix.Bind(fd, &unix.SockaddrLinklayer{Protocol: protocol}); err != nil {
		return err
	}
	setModule(ctx, "packet", "active", "")
	ready()
	namespace, _ := os.Readlink("/proc/thread-self/ns/net")
	streams := make(dnsStreams)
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
	// 使用内核收包时间，避免前一条事件落盘等待导致 DNS 应答时间晚于 TCP 发起。
	var control []byte
	if unix.SetsockoptInt(fd, unix.SOL_SOCKET, unix.SO_TIMESTAMPNS, 1) == nil {
		control = make([]byte, unix.CmsgSpace(16))
	}
	poll := []unix.PollFd{{Fd: int32(fd), Events: unix.POLLIN}}
	for ctx.Err() == nil {
		if now := time.Now(); !now.Before(nextFlush) {
			readDrops()
			if policy != nil {
				if cfg := policy.Desired.Load(); cfg != policy.Active.Load() {
					if err := apply(cfg); err != nil {
						policy.Failed.Store(true)
					} else {
						policy.Failed.Store(false)
					}
				}
			}
			tracker.expire(now)
			streams.expire(now)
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
		n, oobn, _, address, err := unix.Recvmsg(fd, buffer, control, 0)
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
		if n >= 40 && ((buffer[0]>>4 == 4 && buffer[9] == 6) || (buffer[0]>>4 == 6 && buffer[6] == 6)) {
			now := time.Now()
			received := packetTime(control[:oobn], now)
			_, err = streams.observe(buffer[:n], int(link.Ifindex), received, emit)
			if err != nil {
				return err
			}
			if !enabled {
				continue
			}
			// 将内核报文时间映射到本地单调时钟，避免把队列落盘等待计入响应耗时。
			if delay := now.Sub(received); delay >= 0 && delay < 10*time.Second {
				now = now.Add(-delay)
			}
			if request := tracker.observe(buffer[:n], int(link.Ifindex), now); request != nil {
				var stamp unix.Timespec
				if hosts, ok := ctx.Value(hostCacheKey{}).(*hostCache); request.Kind == "http_request" && ok && unix.ClockGettime(unix.CLOCK_MONOTONIC, &stamp) == nil {
					delay := time.Since(now)
					if delay >= 0 && delay < 10*time.Second && stamp.Nano() > int64(delay) {
						hosts.record(*request, uint64(stamp.Nano()-int64(delay)))
					}
				}
				if err := emitHTTP(*request); err != nil {
					return err
				}
			}
			continue
		}
		if packet, ok := decodeUDPPacket(buffer[:n]); ok {
			if !flows.add(packet, int(link.Ifindex), namespace, udpDirection(link), time.Now()) && loss != nil {
				loss.UDPFlowOverflow.Add(1)
			}
		}
		if event, ok := decodeDNSPacket(buffer[:n]); ok {
			event.ObservedAt = packetTime(control[:oobn], event.ObservedAt)
			if err := emit(event); err != nil {
				return err
			}
		}
	}
	return nil
}

func udpDirection(link *unix.SockaddrLinklayer) string {
	if link.Hatype == unix.ARPHRD_LOOPBACK {
		return "loopback"
	}
	switch link.Pkttype {
	case unix.PACKET_OUTGOING:
		return "outgoing"
	case unix.PACKET_HOST, unix.PACKET_BROADCAST, unix.PACKET_MULTICAST:
		return "incoming"
	default:
		return "unknown"
	}
}

// packetTime 优先使用内核记录的收包时间。
func packetTime(control []byte, fallback time.Time) time.Time {
	if messages, err := unix.ParseSocketControlMessage(control); err == nil {
		for _, m := range messages {
			if m.Header.Level == unix.SOL_SOCKET && m.Header.Type == unix.SCM_TIMESTAMPNS && len(m.Data) == 16 {
				return time.Unix(int64(binary.NativeEndian.Uint64(m.Data)), int64(binary.NativeEndian.Uint64(m.Data[8:]))).UTC()
			}
		}
	}
	return fallback
}
