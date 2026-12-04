//go:build !linux

package collector

// ProbeFeatures 明确报告非 Linux 不支持，不模拟探测成功。
func ProbeFeatures() FeatureReport {
	return FeatureReport{Checks: map[string]Capability{"platform": {Status: "unsupported", Reason: "实际 eBPF 探测仅支持 Linux"}}, Notes: []string{}}
}
