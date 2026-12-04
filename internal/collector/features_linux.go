//go:build linux

package collector

import (
	"github.com/cilium/ebpf"
	"github.com/cilium/ebpf/asm"
	"github.com/cilium/ebpf/features"
	"github.com/cilium/ebpf/rlimit"
)

// ProbeFeatures 临时创建最小 BPF 对象进行探测，由库关闭对象，不固定或挂载程序。
// 旧内核需要放宽本进程 memlock 限制；失败仍逐项探测，保留实际错误。
func ProbeFeatures() FeatureReport {
	report := FeatureReport{Checks: map[string]Capability{}, Notes: []string{"探测会创建临时 BPF 对象，不挂载采集程序；通过不代表完整采集可用"}}
	if err := rlimit.RemoveMemlock(); err != nil {
		report.Notes = append(report.Notes, "调整本进程 memlock 失败: "+err.Error())
	}
	for _, item := range []struct {
		name string
		kind ebpf.ProgramType
	}{{"program_kprobe", ebpf.Kprobe}, {"program_tracepoint", ebpf.TracePoint}, {"program_socket_filter", ebpf.SocketFilter}} {
		report.Checks[item.name] = classifyProbe(features.HaveProgramType(item.kind), ebpf.ErrNotSupported)
	}
	for _, item := range []struct {
		name string
		kind ebpf.MapType
	}{{"map_hash", ebpf.Hash}, {"map_perf_event_array", ebpf.PerfEventArray}, {"map_ringbuf", ebpf.RingBuf}} {
		report.Checks[item.name] = classifyProbe(features.HaveMapType(item.kind), ebpf.ErrNotSupported)
	}
	for _, item := range []struct {
		name string
		fn   asm.BuiltinFunc
	}{{"helper_get_current_pid_tgid", asm.FnGetCurrentPidTgid}, {"helper_perf_event_output", asm.FnPerfEventOutput}, {"helper_probe_read", asm.FnProbeRead}} {
		report.Checks[item.name] = classifyProbe(features.HaveProgramHelper(ebpf.Kprobe, item.fn), ebpf.ErrNotSupported)
	}
	return report
}
