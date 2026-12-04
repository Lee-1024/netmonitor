//go:build !linux

package collector

import (
	"context"
	"fmt"
	"log/slog"
)

// WatchAccepts 不在非 Linux 平台伪造接收事件。
func WatchAccepts(context.Context, *slog.Logger, func(AcceptEvent) error) error {
	return fmt.Errorf("accept 追踪仅支持 Linux")
}
