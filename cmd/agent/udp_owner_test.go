package main

import (
	"netmonitor/internal/collector"
	"testing"
	"time"
)

func TestNamespaceOwnerEvidence(t *testing.T) {
	now := time.Now()
	out := false
	flow := collector.UDPFlow{Namespace: "net:[1]", Source: "[::1]:42", Destination: "[::1]:43", Direction: "loopback", Outgoing: &out, FirstAt: now, LastAt: now}
	s := udpSnapshotStatus{SampledAt: now, Namespace: "net:[2]", Found: 2, Endpoints: []collector.TCPConnection{
		{Namespace: flow.Namespace, Local: flow.Source, Remote: flow.Destination, State: "connected", Owners: []collector.TCPOwner{{PID: 42}}},
		{Namespace: flow.Namespace, Local: flow.Destination, Remote: flow.Source, State: "connected", Owners: []collector.TCPOwner{{PID: 43}}},
	}}
	addUDPOwnerEvidence(&flow, &s)
	if flow.OwnerSampledAt != nil {
		t.Fatal("namespace mismatch")
	}
	s.Namespace = flow.Namespace
	addUDPOwnerEvidence(&flow, &s)
	if len(flow.SenderCandidates) != 1 || flow.SenderCandidates[0].PID != 42 || len(flow.OwnerCandidates) != 1 || flow.OwnerCandidates[0].PID != 43 {
		t.Fatal(flow)
	}
}
