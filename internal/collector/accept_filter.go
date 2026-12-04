package collector

// AcceptFilter 只筛选输出，内核事件仍全部读取并统计丢失。
// Comm 是内核短名称，精确匹配；用户可通过 PID 排除同名进程。
type AcceptFilter struct {
	PID               uint32
	Comm              string
	IncludeWouldBlock bool
}

func (f AcceptFilter) Match(event AcceptEvent) bool {
	if f.PID != 0 && f.PID != event.PID {
		return false
	}
	if f.Comm != "" && f.Comm != event.Comm {
		return false
	}
	return f.IncludeWouldBlock || event.Status != "would_block"
}
