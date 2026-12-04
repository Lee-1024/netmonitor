// Package logging 提供统一 JSON 日志，供 Agent、服务端和更新器使用。
package logging

import (
	"fmt"
	"io"
	"log/slog"
	"strings"
)

// New 创建带组件标识的结构化日志器，由调用方注入输出（生产建议 stderr）。
// 不修改全局日志器，便于测试隔离与多个组件共存。
// 调用方不得写入密码、令牌、请求正文或未经脱敏的命令行。
func New(w io.Writer, level, component string) (*slog.Logger, error) {
	if w == nil {
		return nil, fmt.Errorf("日志输出不能为空")
	}
	if strings.TrimSpace(component) == "" {
		return nil, fmt.Errorf("日志组件名不能为空")
	}
	var severity slog.Level
	if err := severity.UnmarshalText([]byte(strings.ToUpper(strings.TrimSpace(level)))); err != nil {
		return nil, fmt.Errorf("无效日志级别: %w", err)
	}
	handler := slog.NewJSONHandler(w, &slog.HandlerOptions{Level: severity})
	return slog.New(handler).With("component", component), nil
}
