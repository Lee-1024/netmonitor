package collector

import (
	"bytes"
	"encoding/binary"
	"fmt"
)

// ProcessEvent 记录执行和退出。仅在内核确认存活线程数为零时标记 process_exit。
// KernelNS 为启动以来的单调时间，Comm 是内核短名称，不是可执行文件完整路径。
type ProcessEvent struct {
	ProcessRef
	startNS, parentNS uint64
	Kind              string `json:"kind"`
	KernelNS          uint64 `json:"kernel_ns"`
	PID               uint32 `json:"pid"`
	TID               uint32 `json:"tid"`
	UID               uint32 `json:"uid"`
	Comm              string `json:"comm"`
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
	event := ProcessEvent{Kind: kind, KernelNS: order.Uint64(raw[:8]), PID: uint32(id >> 32), TID: uint32(id), UID: uint32(order.Uint64(raw[16:24])), Comm: string(bytes.TrimRight(raw[32:48], "\x00"))}
	if len(raw) >= 72 {
		event.startNS = order.Uint64(raw[48:56])
		event.parentNS = order.Uint64(raw[56:64])
		event.ParentPID = order.Uint32(raw[64:68])
		if kind == "thread_exit" && order.Uint32(raw[68:72]) == 0 {
			event.Kind = "process_exit"
		}
	}
	return event, nil
}
