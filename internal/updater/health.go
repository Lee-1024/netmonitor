package updater

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"time"
)

type Health struct {
	Ready      bool   `json:"ready"`
	Invocation string `json:"invocation_id"`
	Version    string `json:"version"`
	Reason     string `json:"reason"`
}

type HealthQuery func(context.Context, string) (Health, error)

var invocationPattern = regexp.MustCompile("^[0-9a-f]{32}$")

// Invocation 同时检查 systemd 运行实例和实际执行文件，防止 unit 仍指向旧安装。
func (SystemdService) Invocation(ctx context.Context, binary string) (string, error) {
	out, err := exec.CommandContext(ctx, "systemctl", "show", "netmonitor-agent", "--property=MainPID,InvocationID,ActiveState").Output()
	if err != nil {
		return "", err
	}
	fields := map[string]string{}
	for _, line := range strings.Split(string(out), "\n") {
		k, v, _ := strings.Cut(line, "=")
		fields[k] = v
	}
	id := fields["InvocationID"]
	if fields["ActiveState"] != "active" || !invocationPattern.MatchString(id) || !regexp.MustCompile("^[1-9][0-9]*$").MatchString(fields["MainPID"]) {
		return "", fmt.Errorf("无法确认 Agent 运行实例")
	}
	want, err := os.Stat(binary)
	if err != nil {
		return "", err
	}
	running, err := os.Stat("/proc/" + fields["MainPID"] + "/exe")
	if err != nil {
		return "", err
	}
	if !os.SameFile(want, running) {
		return "", fmt.Errorf("Agent 未运行目标文件")
	}
	return id, nil
}

func (m *Manager) confirm(ctx context.Context, item Manifest, binary string, interval time.Duration) error {
	id, err := m.Service.Invocation(ctx, binary)
	if err != nil {
		return err
	}
	if id == "" {
		return fmt.Errorf("缺少运行实例")
	}
	reason := "等待新版心跳"
	for {
		health, err := m.Query(ctx, item.ID)
		if err != nil {
			reason = "控制端健康查询失败"
		} else if health.Invocation != id || health.Version != item.Version {
			reason = "尚未收到当前实例及目标版本心跳"
		} else if health.Ready {
			current, err := m.Service.Invocation(ctx, binary)
			if err != nil {
				return err
			}
			if current != id {
				return fmt.Errorf("验证期间 Agent 已重新启动")
			}
			if err = ctx.Err(); err != nil {
				return err
			}
			return m.ConfirmRemote(ctx, item.ID, id)
		} else {
			reason = health.Reason
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("升级健康确认失败（%s）: %w", reason, ctx.Err())
		case <-time.After(interval):
		}
	}
}
