package collector

import "testing"

func TestAcceptFilter(t *testing.T) {
	f := AcceptFilter{PID: 42, Comm: "server"}
	good := AcceptEvent{PID: 42, Comm: "server", Status: "accepted"}
	if !f.Match(good) {
		t.Fatal("应显示目标进程")
	}
	other := good
	other.PID = 43
	if f.Match(other) {
		t.Fatal("应过滤其他 PID")
	}
	other = good
	other.Comm = "other"
	if f.Match(other) {
		t.Fatal("应精确匹配 comm")
	}
	again := good
	again.Status = "would_block"
	again.Return = -11
	if f.Match(again) {
		t.Fatal("默认隐藏 EAGAIN")
	}
	f.IncludeWouldBlock = true
	if !f.Match(again) {
		t.Fatal("显式启用应显示 EAGAIN")
	}
	failed := good
	failed.Status = "accept_failed"
	failed.Return = -24
	if !f.Match(failed) {
		t.Fatal("不能隐藏其他错误")
	}
}
