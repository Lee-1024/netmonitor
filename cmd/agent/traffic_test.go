package main

import (
	"netmonitor/internal/collector"
	"strings"
	"testing"
	"time"
)

func TestInterfaceBucket(t *testing.T) {
	read := func(raw string) map[string]collector.InterfaceCounters {
		c, err := collector.ReadInterfaceCounters(strings.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		return c
	}
	p := read("lo: 100 1 0 0 0 0 0 0 100 1 0 0 0 0 0 0\neth0: 42 1 0 0 0 0 0 0 10 1 0 0 0 0 0 0")
	c := read("lo: 160 2 0 0 0 0 0 0 160 2 0 0 0 0 0 0\neth0: 52 2 0 0 0 0 0 0 40 3 0 0 0 0 0 0")
	a := time.Now()
	b := a.Add(30 * time.Second)
	got := interfaceBucket(p, c, a, b)
	if got == nil || got.Interfaces["lo"] != (trafficDelta{Received: 60, ReceivedPackets: 1, Loopback: true}) || got.Interfaces["eth0"] != (trafficDelta{Received: 10, ReceivedPackets: 1, Sent: 30, SentPackets: 2}) {
		t.Fatal(got)
	}
	if interfaceBucket(c, p, a, b) != nil || interfaceBucket(nil, c, a, b) != nil || interfaceBucket(p, c, b, a) != nil {
		t.Fatal("bad baseline")
	}
}
