//go:build !linux

package collector

import (
	"context"
	"fmt"
	"log/slog"
)

// WatchConnects 只在 Linux 挂载真实系统调用探针。
func WatchConnects(context.Context, *slog.Logger, func(ConnectEvent) error) error {
	return fmt.Errorf("connect 追踪仅支持 Linux")
}
