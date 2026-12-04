package collector

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// ProcessEvent 是最小执行/线程退出事件。PID 是 TGID，不能把线程退出当作整个进程结束。
// KernelNS 为启动以来的单调时间，Comm 是内核短名称，不是可执行文件完整路径。
type ProcessEvent struct {
	Kind     string `json:"kind"`
	KernelNS uint64 `json:"kernel_ns"`
	PID      uint32 `json:"pid"`
	TID      uint32 `json:"tid"`
	UID      uint32 `json:"uid"`
	Comm     string `json:"comm"`
}

func decodeProcessEvent(raw []byte, order binary.ByteOrder) (ProcessEvent, error) {
	if len(raw) < 48 {
		return ProcessEvent{}, fmt.Errorf("进程事件截断: %d < 48", len(raw))
	}
	kinds := map[uint64]string{1: "exec", 2: "thread_exit"}
	kind, ok := kinds[order.Uint64(raw[24:32])]
	if !ok {
		return ProcessEvent{}, fmt.Errorf("未知进程事件类型")
	}
	id := order.Uint64(raw[8:16])
	return ProcessEvent{Kind: kind, KernelNS: order.Uint64(raw[:8]), PID: uint32(id >> 32), TID: uint32(id), UID: uint32(order.Uint64(raw[16:24])), Comm: string(bytes.TrimRight(raw[32:48], "\x00"))}, nil
}
