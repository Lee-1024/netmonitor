//go:build !linux

package collector

import (
	"context"
	"fmt"
	"log/slog"
)

// WatchProcesses 不在非 Linux 平台生成模拟采集记录。
func WatchProcesses(context.Context, *slog.Logger, func(ProcessEvent) error) error {
	return fmt.Errorf("进程事件采集仅支持 Linux")
}
