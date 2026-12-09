package collector

import (
	"encoding/hex"
	"testing"
)

func TestDecodeDNSCompressedAnswer(t *testing.T) {
	// A 查询的应答使用指针引用问题区的域名。
	wire, err := hex.DecodeString("123481800001000100000000076578616d706c6503636f6d0000010001c00c000100010000003c0004c0000201")
	if err != nil {
		t.Fatal(err)
	}
	event, err := DecodeDNS(wire)
	if err != nil {
		t.Fatal(err)
	}
	if !event.Response || event.ID != 0x1234 || len(event.Questions) != 1 || event.Questions[0].Name != "example.com." || len(event.Answers) != 1 || event.Answers[0].Value != "192.0.2.1" || event.Answers[0].TTL != 60 {
		t.Fatalf("%+v", event)
	}
	if _, err := DecodeDNS(wire[:len(wire)-1]); err == nil {
		t.Fatal("截短数据应返回错误")
	}
}
