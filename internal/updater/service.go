package updater

import (
	"context"
	"fmt"
	"os/exec"
	"time"
)

// SystemdService 只管理固定的 Agent 服务。
type SystemdService struct{}

func (SystemdService) Restart(ctx context.Context) error {
	c, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	out, err := exec.CommandContext(c, "systemctl", "restart", "netmonitor-agent").CombinedOutput()
	if err != nil {
		return fmt.Errorf("重启失败：%w：%s", err, out)
	}
	return nil
}
func (SystemdService) Healthy(ctx context.Context, binary string) error {
	c, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(c, binary, "--version").CombinedOutput(); err != nil {
		return fmt.Errorf("版本命令失败：%w：%s", err, out)
	}
	for i := 0; i < 3; i++ {
		if out, err := exec.CommandContext(c, "systemctl", "is-active", "--quiet", "netmonitor-agent").CombinedOutput(); err != nil {
			return fmt.Errorf("服务未就绪：%w：%s", err, out)
		}
		if i < 2 {
			select {
			case <-c.Done():
				return c.Err()
			case <-time.After(time.Second):
			}
		}
	}
	return nil
}
