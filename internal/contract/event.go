// Package contract 定义采集端和中央服务共享的数据契约。
package contract

import (
	"fmt"
	"strings"
	"time"
)

// Envelope 是事件公共信封；重试必须保留原 EventID 和 Sequence。
// ReceivedAt 由服务端覆盖写入，不能作为客户端身份凭据。
type Envelope struct {
	SchemaVersion   uint32    `json:"schema_version"`
	EventID         string    `json:"event_id"`
	HostID          string    `json:"host_id"`
	BootID          string    `json:"boot_id"`
	AgentInstanceID string    `json:"agent_instance_id"`
	Sequence        uint64    `json:"sequence"`
	ObservedAt      time.Time `json:"observed_at"`
	ReceivedAt      time.Time `json:"received_at"`
}

// Validate 校验基本结构；认证、去重及序号连续性由接入层分别处理。
// 返回字段名而不返回输入值，便于排查且避免错误日志泄露事件内容。
func (e Envelope) Validate() error {
	if e.SchemaVersion != 1 {
		return fmt.Errorf("不支持的事件版本: %d", e.SchemaVersion)
	}
	fields := []struct{ name, value string }{
		{"event_id", e.EventID}, {"host_id", e.HostID}, {"boot_id", e.BootID}, {"agent_instance_id", e.AgentInstanceID},
	}
	for _, field := range fields {
		if strings.TrimSpace(field.value) == "" {
			return fmt.Errorf("事件字段 %s 不能为空", field.name)
		}
	}
	if e.Sequence == 0 {
		return fmt.Errorf("事件 sequence 必须从 1 开始")
	}
	if e.ObservedAt.IsZero() {
		return fmt.Errorf("事件 observed_at 不能为空")
	}
	return nil
}
