package collector

import (
	"encoding/binary"
	"encoding/hex"
	"testing"
	"time"

	"golang.org/x/net/bpf"
)

func TestDNSStream(t *testing.T) {
	msg, err := hex.DecodeString("001d123401000001000000000000076578616d706c6503636f6d0000010001")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now()
	for _, enabled := range []bool{false, true} {
		vm, err := bpf.NewVM(packetFilter(enabled, httpPorts{8080: true}))
		if err != nil {
			t.Fatal(err)
		}
		streams := dnsStreams{}
		count := 0
		send := func(seq uint32, flags byte, data []byte) {
			b := make([]byte, 40+len(data))
			b[0], b[9], b[32], b[33] = 0x45, 6, 0x50, flags
			binary.BigEndian.PutUint16(b[2:], uint16(len(b)))
			binary.BigEndian.PutUint16(b[20:], 42000)
			binary.BigEndian.PutUint16(b[22:], 53)
			binary.BigEndian.PutUint32(b[24:], seq)
			copy(b[40:], data)
			if n, err := vm.Run(b); err != nil || n == 0 {
				t.Fatal("filtered DNS", err)
			}
			ok, err := streams.observe(b, 2, now, func(p DNSPacket) error {
				if p.Transport != "tcp" || len(p.Questions) != 1 || p.Questions[0].Name != "example.com." {
					t.Fatal(p)
				}
				count++
				return nil
			})
			if !ok || err != nil {
				t.Fatal(err)
			}
		}
		send(1, 2, nil)
		send(2, 16, msg[:1])
		send(2, 16, msg[:1])
		send(3, 16, append(msg[1:], msg...))
		if count != 2 {
			t.Fatal(count)
		}
		send(700, 16, msg)
		if len(streams) != 0 || count != 2 {
			t.Fatal("gap")
		}
		send(99, 2, nil)
		streams.expire(now.Add(31 * time.Second))
		if len(streams) != 0 {
			t.Fatal("idle stream")
		}
	}
}

func TestDNSProtocolIsolationAndTimeout(t *testing.T) {
	now := time.Now()
	cache := NewDNSCache()
	q := DNSPacket{Transport: "tcp", Source: "192.0.2.1:40000", Destination: "192.0.2.53:53", ObservedAt: now, DNSMessage: DNSMessage{ID: 42, Questions: []DNSQuestion{{Name: "example.org.", Type: 1, Class: 1}}}}
	cache.Observe(q)
	r := q
	r.Source, r.Destination = q.Destination, q.Source
	r.Response = true
	r.Transport = "udp"
	r.Answers = []DNSAnswer{{Name: "example.org.", Type: 1, Value: "192.0.2.9", TTL: 60}}
	cache.Observe(r)
	if len(cache.Candidates(q.Source, "192.0.2.9:80", now)) != 0 || cache.ExpireQueries(now.Add(10*time.Second)) != 1 {
		t.Fatal("transport mismatch")
	}
	r.Transport = "tcp"
	cache.Observe(q)
	cache.Observe(r)
	got := cache.Candidates(q.Source, "192.0.2.9:80", now)
	if len(got) != 1 || got[0].Transport != "tcp" || got[0].Source != "matched_dns" || got[0].Confidence != "client_address" {
		t.Fatal(got)
	}
	q.Questions[0].Name = "shared.org."
	r.Answers[0].Name = q.Questions[0].Name
	cache.Observe(q)
	cache.Observe(r)
	got = cache.Candidates(q.Source, "192.0.2.9:80", now)
	if len(got) != 2 || got[0].Confidence != "shared_address" {
		t.Fatal(got)
	}
}
