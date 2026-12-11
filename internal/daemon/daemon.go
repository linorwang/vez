// Package daemon 管理常驻进程的生命周期：
// 把系统信号转换为 context 取消，并驱动 Service 优雅退出。
package daemon

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
)

// Service 是常驻业务逻辑需要实现的接口。
// Run 必须在 ctx 被取消后尽快收尾并返回；返回 nil 表示正常退出。
type Service interface {
	Run(ctx context.Context) error
}

// Run 启动 svc 并阻塞直到收到终止信号或 svc 自行退出。
// 返回值是进程退出码，供 main 直接交给 os.Exit。
func Run(log *slog.Logger, svc Service) int {
	// Windows 上 os.Interrupt 对应 Ctrl+C/Ctrl+Break；
	// SIGTERM 在 Linux/macOS 上由 systemd、kill 等触发。
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Info("daemon starting")
	err := svc.Run(ctx)

	if err == nil || errors.Is(err, context.Canceled) {
		log.Info("daemon stopped")
		return 0
	}

	log.Error("daemon stopped with error", slog.Any("err", err))
	return 1
}
