package collector

import (
	"encoding/binary"
	"testing"
)

func TestConnectDecode(t *testing.T) {
	b := make([]byte, 96)
	binary.NativeEndian.PutUint64(b[8:], uint64(42)<<32|43)
	binary.NativeEndian.PutUint64(b[24:], 1)
	binary.NativeEndian.PutUint64(b[32:], 7)
	copy(b[48:], "curl")
	binary.NativeEndian.PutUint16(b[64:], 2)
	binary.BigEndian.PutUint16(b[66:], 443)
	copy(b[68:], []byte{1, 2, 3, 4})
	got, err := decodeConnect(b)
	if err != nil || got.Remote != "1.2.3.4:443" || got.PID != 42 || got.FD == nil || *got.FD != 7 {
		t.Fatalf("%+v %v", got, err)
	}
	binary.NativeEndian.PutUint64(b[24:], 2)
	ret := int64(-115)
	binary.NativeEndian.PutUint64(b[32:], uint64(ret))
	got, err = decodeConnect(b)
	if err != nil || got.Status != "in_progress" || got.Remote != "" {
		t.Fatalf("%+v %v", got, err)
	}
	if _, err := decodeConnect(b[:20]); err == nil {
		t.Fatal("截断必须报错")
	}
}

func TestTraceField(t *testing.T) {
	format := "field:int __syscall_nr; offset:8; size:4; signed:1;\nfield:struct sockaddr * uservaddr; offset:24; size:8; signed:0;"
	got, err := traceField(format, "uservaddr")
	if err != nil || got != 24 {
		t.Fatalf("%d %v", got, err)
	}
	if _, err := traceField(format, "missing"); err == nil {
		t.Fatal("缺失字段必须失败")
	}
	if _, err := traceField("field:int fd; offset:16; size:4; signed:1;", "fd"); err == nil {
		t.Fatal("未验证 ABI 应拒绝")
	}
}
