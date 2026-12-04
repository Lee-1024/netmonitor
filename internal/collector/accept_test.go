package collector

import (
	"encoding/binary"
	"testing"
)

func TestDecodeAccept(t *testing.T) {
	raw := make([]byte, 96)
	binary.NativeEndian.PutUint64(raw[8:], uint64(12)<<32|13)
	binary.NativeEndian.PutUint64(raw[24:], 2)
	binary.NativeEndian.PutUint64(raw[32:], 8)
	copy(raw[48:], "server")
	e, err := decodeAccept(raw)
	if err != nil || e.Status != "accepted" || e.AcceptedFD == nil || *e.AcceptedFD != 8 || e.PID != 12 {
		t.Fatalf("%+v %v", e, err)
	}
	value := int64(-11)
	binary.NativeEndian.PutUint64(raw[32:], uint64(value))
	e, err = decodeAccept(raw)
	if err != nil || e.Status != "accept_failed" || e.AcceptedFD != nil || e.ErrorName != "EAGAIN" {
		t.Fatalf("%+v %v", e, err)
	}
}
