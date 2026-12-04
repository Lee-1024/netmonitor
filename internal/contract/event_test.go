package contract

import (
	"testing"
	"time"
)

func TestEnvelopeValidation(t *testing.T) {
	good := Envelope{SchemaVersion: 1, EventID: "e", HostID: "h", BootID: "b", AgentInstanceID: "a", Sequence: 1, ObservedAt: time.Unix(1, 0)}
	if err := good.Validate(); err != nil {
		t.Fatal(err)
	}
	cases := []Envelope{good, good, good, good, good, good, good}
	cases[0].SchemaVersion = 2
	cases[1].EventID = " "
	cases[2].HostID = ""
	cases[3].BootID = ""
	cases[4].AgentInstanceID = ""
	cases[5].Sequence = 0
	cases[6].ObservedAt = time.Time{}
	for i, v := range cases {
		if v.Validate() == nil {
			t.Errorf("用例 %d 未拒绝非法事件", i)
		}
	}
}
