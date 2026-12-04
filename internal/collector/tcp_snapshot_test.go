package collector

import (
	"testing"
	"testing/fstest"
)

func TestTCPSnapshot(t *testing.T) {
	root := fstest.MapFS{"net/tcp": {Data: []byte("header\n0: 0100007F:1F90 0200007F:C350 01 0:0 0:0 0 1000 0 12345\n")}, "net/tcp6": {Data: []byte("header\n")}}
	rows, err := ReadTCPSnapshot(root)
	if err != nil || len(rows) != 1 {
		t.Fatalf("%+v %v", rows, err)
	}
	if rows[0].Local != "127.0.0.1:8080" || rows[0].Remote != "127.0.0.2:50000" || rows[0].Inode != "12345" {
		t.Fatalf("错误解析: %+v", rows[0])
	}
}

func TestTCPAddress(t *testing.T) {
	got, err := tcpAddress("00000000000000000000000001000000:01BB")
	if err != nil || got != "[::1]:443" {
		t.Fatalf("%s %v", got, err)
	}
	if _, err := tcpAddress("invalid"); err == nil {
		t.Fatal("非法地址应拒绝")
	}
}
