package main

import (
	"netmonitor/internal/collector"
	"time"
)

// 按网卡保留原始方向。回环只保留接收副本，不把两端相加。
type trafficDelta struct {
	Received        uint64 `json:"rx_bytes"`
	Sent            uint64 `json:"tx_bytes"`
	ReceivedPackets uint64 `json:"rx_packets"`
	SentPackets     uint64 `json:"tx_packets"`
	Loopback        bool   `json:"loopback"`
}
type trafficBucket struct {
	Kind       string                  `json:"kind"`
	From       time.Time               `json:"from"`
	To         time.Time               `json:"to"`
	Interfaces map[string]trafficDelta `json:"interfaces"`
}

func interfaceBucket(prev, current map[string]collector.InterfaceCounters, from, to time.Time) *trafficBucket {
	if from.IsZero() || !to.After(from) || !to.UTC().After(from.UTC()) {
		return nil
	}
	b := &trafficBucket{Kind: "interface_traffic", From: from.UTC(), To: to.UTC(), Interfaces: map[string]trafficDelta{}}
	for name, now := range current {
		old, ok := prev[name]
		if !ok || now[0] < old[0] || now[1] < old[1] || now[6] < old[6] || now[7] < old[7] {
			continue
		}
		d := trafficDelta{Received: now[0] - old[0], ReceivedPackets: now[6] - old[6], Loopback: name == "lo"}
		if !d.Loopback {
			d.Sent = now[1] - old[1]
			d.SentPackets = now[7] - old[7]
		}
		b.Interfaces[name] = d
	}
	if len(b.Interfaces) == 0 {
		return nil
	}
	return b
}
