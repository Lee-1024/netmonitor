package collector

// AcceptEvent 捕获系统调用返回时的接收主体，不依赖异步读取 /proc 猜测进程。
// 本阶段不读取客户端地址：accept 允许传入空地址指针，不能承诺仅靠参数取得端点。
type AcceptEvent struct {
	Kind           string `json:"kind"`
	Syscall        string `json:"syscall"`
	KernelNS       uint64 `json:"kernel_ns"`
	PID            uint32 `json:"pid"`
	TID            uint32 `json:"tid"`
	UID            uint32 `json:"uid"`
	Comm           string `json:"comm"`
	AcceptedFD     *int64 `json:"accepted_fd,omitempty"`
	Return         int64  `json:"return"`
	Status         string `json:"status"`
	ErrorName      string `json:"error_name,omitempty"`
	EndpointStatus string `json:"endpoint_status"`
	Protocol       string `json:"protocol"`
}

func decodeAccept(raw []byte) (AcceptEvent, error) {
	decoded, err := decodeConnect(raw)
	if err != nil {
		return AcceptEvent{}, err
	}
	e := AcceptEvent{Kind: "accept_return", KernelNS: decoded.KernelNS, PID: decoded.PID, TID: decoded.TID, UID: decoded.UID, Comm: decoded.Comm, Status: "accept_failed", ErrorName: decoded.ErrorName, EndpointStatus: "not_collected", Protocol: "unknown"}
	if decoded.Return != nil {
		e.Return = *decoded.Return
		// 非阻塞监听暂时没有待接收连接，并不是一次已接收连接的失败。
		if e.Return == -11 {
			e.Status = "would_block"
		}
		if e.Return >= 0 {
			fd := e.Return
			e.AcceptedFD = &fd
			e.Status = "accepted"
		}
	}
	return e, nil
}
