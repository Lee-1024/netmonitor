//go:build !linux

package collector

import (
	"context"
	"fmt"
	"log/slog"
)

// WatchTCPStates 仅支持 Linux 上真实探针。
func WatchTCPStates(context.Context, *slog.Logger, func(TCPStateEvent) error) error {
	return fmt.Errorf("TCP 状态追踪仅支持 Linux")
}
