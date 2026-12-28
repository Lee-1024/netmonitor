package main

import (
	"slices"
	"time"

	"netmonitor/internal/collector"
)

// UDP 归属使用最近快照中的唯一已连接套接字，只作为候选证据。
func addUDPOwnerEvidence(flow *collector.UDPFlow, snapshot *udpSnapshotStatus) {
	if snapshot == nil || flow.Namespace == "" || flow.Namespace != snapshot.Namespace || flow.Outgoing == nil || snapshot.ReadFailed || snapshot.Found != len(snapshot.Endpoints) ||
		snapshot.SampledAt.Before(flow.LastAt) || snapshot.SampledAt.Sub(flow.FirstAt) > 30*time.Second {
		return
	}
	local, remote := flow.Destination, flow.Source
	if *flow.Outgoing {
		local, remote = remote, local
	}
	flow.OwnerCandidates = udpOwners(snapshot, local, remote)
	if flow.Direction == "loopback" {
		flow.SenderCandidates = udpOwners(snapshot, remote, local)
	}
	if len(flow.OwnerCandidates)+len(flow.SenderCandidates) > 0 {
		at := snapshot.SampledAt
		flow.OwnerSampledAt = &at
	}
}

func udpOwners(snapshot *udpSnapshotStatus, local, remote string) []collector.TCPOwner {
	var match *collector.TCPConnection
	for i := range snapshot.Endpoints {
		row := &snapshot.Endpoints[i]
		if row.Namespace != snapshot.Namespace || row.State != "connected" || row.Local != local || row.Remote != remote {
			continue
		}
		if match != nil {
			return nil
		}
		match = row
	}
	if match == nil {
		return nil
	}
	return slices.Clone(match.Owners)
}
