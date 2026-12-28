package pipeline

import (
	"path/filepath"
	"strings"
)

// 只为可追溯的生命周期边界预留容量，不驱逐已接收事件。
func queuePriority(kind string) int {
	switch kind {
	case "connection_summary", "exec", "process_exit":
		return 0
	default:
		return 1
	}
}

// Glob 已按文件名排序。保留每类内部顺序，旧文件在普通新文件之前。
func queueRank(path string) int {
	if strings.HasPrefix(filepath.Base(path), "p0-") {
		return 0
	}
	return 1
}

// 仅匹配本组件通过 os.CreateTemp 创建的十进制随机后缀。
func isQueueTemp(name string) bool {
	for _, prefix := range []string{".pending-", ".identity-"} {
		if suffix, ok := strings.CutPrefix(name, prefix); ok {
			return len(suffix) > 0 && len(suffix) <= 10 && strings.Trim(suffix, "0123456789") == ""
		}
	}
	return false
}
