package collector

import "testing"

func TestTCPFilter(t *testing.T) {
	f, err := NewTCPFilter("1.2.3.4", 443, "established,close")
	if err != nil {
		t.Fatal(err)
	}
	e := TCPStateEvent{Remote: "1.2.3.4:443", NewState: "established"}
	if !f.Match(e) {
		t.Fatal("应匹配")
	}
	e.NewState = "syn_sent"
	if f.Match(e) {
		t.Fatal("不应匹配状态")
	}
	for _, tc := range []struct {
		ip    string
		port  int
		state string
	}{{"bad", 0, ""}, {"", 65536, ""}, {"", 0, "bad"}} {
		if _, err := NewTCPFilter(tc.ip, tc.port, tc.state); err == nil {
			t.Fatal("非法筛选应失败")
		}
	}
	f, err = NewTCPFilter("::1", 443, "")
	if err != nil || !f.Match(TCPStateEvent{Remote: "[::1]:443"}) {
		t.Fatal("IPv6 匹配失败")
	}
}

func TestSocketToken(t *testing.T) {
	a := socketToken([]byte("session-a"), 42)
	if a == "" || a != socketToken([]byte("session-a"), 42) || a == socketToken([]byte("session-b"), 42) {
		t.Fatal("会话关联标识错误")
	}
	if socketToken([]byte("session-a"), 0) != "" {
		t.Fatal("空指针不应关联")
	}
}
