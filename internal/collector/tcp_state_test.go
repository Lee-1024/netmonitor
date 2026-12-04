package collector

import (
	"encoding/binary"
	"testing"
)

func TestTCPStateDecode(t *testing.T) {
	format := "field:int oldstate; offset:8; size:4; signed:1;\nfield:int newstate; offset:12; size:4; signed:1;\nfield:__u16 sport; offset:16; size:2; signed:0;\nfield:__u16 dport; offset:18; size:2; signed:0;\nfield:__u16 family; offset:20; size:2; signed:0;\nfield:__u8 protocol; offset:22; size:1; signed:0;\nfield:__u8 saddr[4]; offset:24; size:4; signed:0;\nfield:__u8 daddr[4]; offset:28; size:4; signed:0;\nfield:__u8 saddr_v6[16]; offset:32; size:16; signed:0;\nfield:__u8 daddr_v6[16]; offset:48; size:16; signed:0;"
	layout, err := parseTCPStateLayout(format)
	if err != nil {
		t.Fatal(err)
	}
	raw := make([]byte, layout.Size)
	binary.NativeEndian.PutUint32(raw[8:], 2)
	binary.NativeEndian.PutUint32(raw[12:], 1)
	binary.NativeEndian.PutUint16(raw[16:], 1234)
	binary.NativeEndian.PutUint16(raw[18:], 443)
	binary.NativeEndian.PutUint16(raw[20:], 2)
	raw[22] = 6
	copy(raw[24:], []byte{10, 0, 0, 1})
	copy(raw[28:], []byte{1, 2, 3, 4})
	got, err := layout.Decode(raw, 100)
	if err != nil || got.Local != "10.0.0.1:1234" || got.Remote != "1.2.3.4:443" || got.NewState != "established" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := layout.Decode(raw[:10], 0); err == nil {
		t.Fatal("截断应失败")
	}
	if _, err := parseTCPStateLayout("missing"); err == nil {
		t.Fatal("缺失布局应失败")
	}
}
