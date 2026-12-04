package collector

import (
	"io/fs"
	"testing"
	"testing/fstest"
)

func TestProbeEnvironment(t *testing.T) {
	files := fstest.MapFS{
		"etc/os-release":            {Data: []byte("ID=ubuntu\nVERSION_ID=\"20.04\"\nPRETTY_NAME=\"Ubuntu Linux\"\n")},
		"proc/sys/kernel/osrelease": {Data: []byte("5.4.0-test\n")},
		"sys/kernel/btf/vmlinux":    {Data: []byte("btf")},
	}
	report := ProbeEnvironment("linux", "amd64", files)
	if report.OSID != "ubuntu" || report.KernelRelease != "5.4.0-test" || report.BTF.Status != "available" {
		t.Fatalf("错误环境报告: %+v", report)
	}
	if report.CollectionStatus != "not_implemented" {
		t.Fatal("不能将文件存在冒充采集已启用")
	}
	delete(files, "sys/kernel/btf/vmlinux")
	if got := ProbeEnvironment("linux", "amd64", files); got.BTF.Status != "unavailable" {
		t.Fatalf("未识别缺失 BTF: %+v", got)
	}
	if got := ProbeEnvironment("windows", "amd64", files); got.CollectionStatus != "unsupported_os" {
		t.Fatal("非 Linux 必须明确不支持")
	}
}

type deniedFS struct{}

func (deniedFS) Open(string) (fs.File, error) { return nil, fs.ErrPermission }

func TestProbeReportsPermission(t *testing.T) {
	got := ProbeEnvironment("linux", "arm64", deniedFS{})
	if got.BTF.Status != "permission_denied" || len(got.Diagnostics) == 0 {
		t.Fatalf("权限错误不应伪装缺失: %+v", got)
	}
}

func TestOSReleaseIsData(t *testing.T) {
	files := fstest.MapFS{"etc/os-release": {Data: []byte("ID=test\nPRETTY_NAME=\"a \\\"quoted\\\" system\"\nVERSION_ID=$(echo bad)\n")}}
	got := ProbeEnvironment("linux", "amd64", files)
	if got.OSName != "a \"quoted\" system" || got.OSVersion != "$(echo bad)" {
		t.Fatalf("发行版元数据应按文本解析: %+v", got)
	}
}
