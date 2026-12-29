package updater

import (
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// 使用测试进程自己的 /proc 条目核对实际文件，不操作机器上的 systemd 服务。
func TestInvocationBinary(t *testing.T) {
	dir := t.TempDir()
	binary, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	const instance = "11111111111111111111111111111111"
	stub := "#!/bin/sh\necho MainPID=" + strconv.Itoa(os.Getpid()) + "\necho ActiveState=active\necho InvocationID=" + instance + "\n"
	path := filepath.Join(dir, "systemctl")
	if err = os.WriteFile(path, []byte(stub), 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir)
	service := SystemdService{}
	if id, err := service.Invocation(t.Context(), binary); err != nil || id != instance {
		t.Fatal(id, err)
	}
	if _, err := service.Invocation(t.Context(), path); err == nil {
		t.Fatal("wrong executable accepted")
	}
}
