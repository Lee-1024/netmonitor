package collector

import (
	"encoding/binary"
	"testing"
)

func TestDecodeProcessEvent(t *testing.T) {
	b := make([]byte, 48)
	binary.LittleEndian.PutUint64(b, 123)
	binary.LittleEndian.PutUint64(b[8:], uint64(42)<<32|43)
	binary.LittleEndian.PutUint64(b[16:], 1000)
	binary.LittleEndian.PutUint64(b[24:], 1)
	copy(b[32:], "curl")
	got, err := decodeProcessEvent(b, binary.LittleEndian)
	if err != nil || got.PID != 42 || got.TID != 43 || got.Comm != "curl" || got.Kind != "exec" {
		t.Fatalf("decode: %+v %v", got, err)
	}
	if _, err := decodeProcessEvent(b[:10], binary.LittleEndian); err == nil {
		t.Fatal("截断事件应失败")
	}
	b[24] = 99
	if _, err := decodeProcessEvent(b, binary.LittleEndian); err == nil {
		t.Fatal("未知事件类型应失败")
	}
}
