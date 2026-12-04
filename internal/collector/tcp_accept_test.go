package collector

import (
	"encoding/binary"
	"testing"
)

func TestDecodeTCPAccept(t *testing.T) {
	l := socketLayout{Size: 48, Family: 0, LocalPort: 2, RemotePort: 4, Local4: 8, Remote4: 12, Local6: 16, Remote6: 32}
	raw := make([]byte, 48)
	binary.NativeEndian.PutUint16(raw, 2)
	binary.NativeEndian.PutUint16(raw[2:], 8089)
	binary.BigEndian.PutUint16(raw[4:], 54321)
	copy(raw[8:], []byte{127, 0, 0, 1})
	copy(raw[12:], []byte{10, 0, 0, 2})
	local, remote, err := l.endpoints(raw)
	if err != nil || local != "127.0.0.1:8089" || remote != "10.0.0.2:54321" {
		t.Fatalf("%s %s %v", local, remote, err)
	}
	binary.NativeEndian.PutUint16(raw, 10)
	raw[31] = 1
	raw[47] = 2
	local, remote, err = l.endpoints(raw)
	if err != nil || local != "[::1]:8089" || remote != "[::2]:54321" {
		t.Fatalf("%s %s %v", local, remote, err)
	}
	if _, _, err = l.endpoints(raw[:10]); err == nil {
		t.Fatal("截断应报错")
	}
}
