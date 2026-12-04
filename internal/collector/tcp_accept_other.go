//go:build !linux

package collector

import (
	"context"
	"fmt"
	"log/slog"
)

// WatchTCPAccepts 仅在 Linux 加载实际 TCP 接收探针。
func WatchTCPAccepts(context.Context, *slog.Logger, func(TCPAcceptEvent) error) error {
	return fmt.Errorf("TCP 接收端点采集仅支持 Linux")
}
