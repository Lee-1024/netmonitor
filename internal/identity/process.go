// Package identity 定义可跨重启追溯的实体身份。
package identity

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
)

// Process 使用主机、启动批次和启动时间隔离 PID 重用。
// StartTicks 是进程相对于内核启动时刻的时钟滴答数，不是墙钟时间。
type Process struct {
	HostID     string
	BootID     string
	PID        uint32
	StartTicks uint64
}

// Key 返回稳定身份键。字段序列化格式属于持久化契约，修改需迁移历史数据。
func (p Process) Key() string {
	// 此结构仅含字符串和整数，JSON 编码不会失败。
	data, _ := json.Marshal(p)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
