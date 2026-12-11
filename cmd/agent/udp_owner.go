package main

import (
	"slices"
	"time"

	"netmonitor/internal/collector"
)

// UDP 归属使用最近快照中的唯一已连接套接字，只作为候选证据。
func addUDPOwnerEvidence(flow *collector.UDPFlow, snapshot *udpSnapshotStatus) {
	if snapshot == nil || snapshot.ReadFailed || snapshot.Found != len(snapshot.Endpoints) ||
		snapshot.SampledAt.Before(flow.LastAt) || snapshot.SampledAt.Sub(flow.FirstAt) > 30*time.Second {
		return
	}
	local, remote := flow.Destination, flow.Source
	if flow.Outgoing {
		local, remote = remote, local
	}
	var match *collector.TCPConnection
	for i := range snapshot.Endpoints {
		row := &snapshot.Endpoints[i]
		if row.State != "connected" || row.Local != local || row.Remote != remote {
			continue
		}
		if match != nil {
			return
		}
		match = row
	}
	if match != nil && len(match.Owners) > 0 {
		flow.OwnerCandidates = slices.Clone(match.Owners)
		at := snapshot.SampledAt
		flow.OwnerSampledAt = &at
	}
}
