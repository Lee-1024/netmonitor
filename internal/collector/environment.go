// Package collector 提供环境诊断及后续采集后端的适配基础。
package collector

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"strings"
)

// Capability 表示单项检查结果，不把“文件可读”等同于“内核功能可用”。
type Capability struct {
	Status string `json:"status"`
	Reason string `json:"reason"`
}

// Environment 是可序列化的诊断快照，不包含令牌、机器凭据或完整环境变量。
type Environment struct {
	OS               string     `json:"os"`
	Arch             string     `json:"arch"`
	OSID             string     `json:"os_id"`
	OSVersion        string     `json:"os_version"`
	OSName           string     `json:"os_name"`
	KernelRelease    string     `json:"kernel_release"`
	BTF              Capability `json:"btf"`
	CollectionStatus string     `json:"collection_status"`
	Diagnostics      []string   `json:"diagnostics"`
}

// ProbeEnvironment 仅读取元数据，不执行 os-release 内容，也不根据内核版本猜测 helper 能力。
// root 参数便于使用测试文件系统；实际 Agent 使用 os.DirFS("/")。
func ProbeEnvironment(goos, arch string, root fs.FS) Environment {
	report := Environment{OS: goos, Arch: arch, CollectionStatus: "not_implemented", Diagnostics: []string{}, BTF: Capability{Status: "not_checked", Reason: "尚未检查"}}
	if goos != "linux" {
		report.CollectionStatus = "unsupported_os"
		report.Diagnostics = append(report.Diagnostics, "采集仅支持 Linux；当前仅输出环境诊断")
		return report
	}
	data, err := readMetadata(root, "etc/os-release")
	if errors.Is(err, fs.ErrNotExist) {
		data, err = readMetadata(root, "usr/lib/os-release")
	}
	if err != nil {
		report.Diagnostics = append(report.Diagnostics, fmt.Sprintf("读取发行版信息失败: %v", err))
	} else {
		for _, line := range strings.Split(data, "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#") {
				continue
			}
			key, value, ok := strings.Cut(line, "=")
			if !ok {
				continue
			}
			value = releaseValue(strings.TrimSpace(value))
			switch strings.TrimSpace(key) {
			case "ID":
				report.OSID = value
			case "VERSION_ID":
				report.OSVersion = value
			case "PRETTY_NAME":
				report.OSName = value
			}
		}
	}
	kernel, err := readMetadata(root, "proc/sys/kernel/osrelease")
	if err != nil {
		report.Diagnostics = append(report.Diagnostics, fmt.Sprintf("读取内核版本失败: %v", err))
	} else {
		report.KernelRelease = strings.TrimSpace(kernel)
	}
	file, err := root.Open("sys/kernel/btf/vmlinux")
	switch {
	case err == nil:
		_ = file.Close()
		report.BTF = Capability{Status: "available", Reason: "内核 BTF 文件可打开；尚未验证内容或探针加载"}
	case errors.Is(err, fs.ErrPermission):
		report.BTF = Capability{Status: "permission_denied", Reason: err.Error()}
	case errors.Is(err, fs.ErrNotExist):
		report.BTF = Capability{Status: "unavailable", Reason: "未发现内核 BTF 文件"}
	default:
		report.BTF = Capability{Status: "error", Reason: err.Error()}
	}
	report.Diagnostics = append(report.Diagnostics, "实际网络采集尚未实现；可使用 --probe-ebpf 单独探测 program/map/helper 能力")
	return report
}

// readMetadata 限制读取大小，避免异常挂载或损坏文件导致无界内存增长。
func readMetadata(root fs.FS, path string) (string, error) {
	f, err := root.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	const max = 64 * 1024
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return "", err
	}
	if len(b) > max {
		return "", fmt.Errorf("%s 超过元数据大小限制", path)
	}
	return string(b), nil
}

// releaseValue 仅处理引号及 shell 风格转义；绝不执行变量替换或命令替换。
func releaseValue(value string) string {
	if len(value) < 2 {
		return value
	}
	if value[0] == '\'' && value[len(value)-1] == '\'' {
		return value[1 : len(value)-1]
	}
	if value[0] != '"' || value[len(value)-1] != '"' {
		return value
	}
	value = value[1 : len(value)-1]
	var out strings.Builder
	for i := 0; i < len(value); i++ {
		if value[i] == '\\' && i+1 < len(value) && strings.ContainsRune("\"\\$`", rune(value[i+1])) {
			i++
		}
		out.WriteByte(value[i])
	}
	return out.String()
}
