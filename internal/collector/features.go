package collector

import (
	"errors"
	"os"
)

// FeatureReport 区分基础类型支持与真实挂载成功；本阶段不会挂载采集程序。
type FeatureReport struct {
	Checks map[string]Capability `json:"checks"`
	Notes  []string              `json:"notes"`
}

// classifyProbe 保留原始诊断；权限及资源错误不能冒充“不支持”。
func classifyProbe(err, unsupported error) Capability {
	switch {
	case err == nil:
		return Capability{Status: "supported", Reason: "最小内核能力探测通过；尚未验证实际采集挂载"}
	case errors.Is(err, os.ErrPermission):
		return Capability{Status: "permission_denied", Reason: err.Error()}
	case errors.Is(err, unsupported):
		return Capability{Status: "unsupported", Reason: err.Error()}
	default:
		return Capability{Status: "error", Reason: err.Error()}
	}
}
