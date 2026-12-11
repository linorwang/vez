// Package logging 基于标准库 log/slog 构建统一的日志入口。
package logging

import (
	"log/slog"
	"os"
)

// New 创建一个输出到 stderr 的 JSON 结构化 logger。
// service 用于区分日志来源（例如 "vez" / "vezd"）。
func New(level slog.Level, service string) *slog.Logger {
	handler := slog.NewJSONHandler(os.Stderr, &slog.HandlerOptions{Level: level})
	return slog.New(handler).With(slog.String("service", service))
}
