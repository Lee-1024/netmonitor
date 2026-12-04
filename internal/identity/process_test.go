package identity

import "testing"

func TestProcessKeySeparatesIdentity(t *testing.T) {
	a := Process{HostID: "h", BootID: "b", PID: 42, StartTicks: 100}
	variants := []Process{a, a, a, a}
	variants[0].HostID = "other"
	variants[1].BootID = "other"
	variants[2].PID++
	variants[3].StartTicks++
	for _, b := range variants {
		if a.Key() == b.Key() {
			t.Fatal("不同进程身份不应生成相同键")
		}
	}
	if a.Key() != a.Key() {
		t.Fatal("身份键必须稳定")
	}
}
