package collector

import "testing"

func TestLocalAndEitherPort(t *testing.T) {
	client := TCPStateEvent{Local: "127.0.0.1:40000", Remote: "127.0.0.1:8089"}
	server := TCPStateEvent{Local: client.Remote, Remote: client.Local}
	f, err := NewTCPFilterWithPorts("", 0, 0, 8089, "")
	if err != nil || !f.Match(client) || !f.Match(server) {
		t.Fatalf("任一端口应匹配两端: %v", err)
	}
	f, err = NewTCPFilterWithPorts("", 0, 8089, 0, "")
	if err != nil || f.Match(client) || !f.Match(server) {
		t.Fatalf("本地端口只应匹配服务端: %v", err)
	}
	f, err = NewTCPFilterWithPorts("", 40000, 8089, 8089, "")
	if err != nil || !f.Match(server) || f.Match(client) {
		t.Fatal("多个条件必须同时满足")
	}
	for _, ports := range [][2]int{{-1, 0}, {0, 65536}} {
		if _, err := NewTCPFilterWithPorts("", 0, ports[0], ports[1], ""); err == nil {
			t.Fatal("非法端口应拒绝")
		}
	}
	f, _ = NewTCPFilterWithPorts("", 0, 0, 8089, "")
	if !f.Match(TCPStateEvent{Local: "[::1]:8089", Remote: "[::1]:40000"}) {
		t.Fatal("IPv6 本地端口匹配失败")
	}
}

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
