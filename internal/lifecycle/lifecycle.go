// Package lifecycle 管理常驻进程的生命周期：
// 把系统信号转换为 context 取消，并驱动 Service 优雅退出。
// 进程本身以前台方式运行，托管职责交给外部服务管理器
// （Linux systemd / Windows 服务管理器），不自行做 daemon 化。
package lifecycle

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

	return run(ctx, log, svc)
}

// run 用给定 ctx 驱动 svc 并把结果映射为退出码，是与信号监听解耦的可测内核：
// 测试只需传入可自行取消的 context，不必向进程发送真实信号。
func run(ctx context.Context, log *slog.Logger, svc Service) int {
	log.Info("resident mode starting")
	err := svc.Run(ctx)

	if err == nil || errors.Is(err, context.Canceled) {
		log.Info("process stopped")
		return 0
	}

	log.Error("process stopped with error", slog.Any("err", err))
	return 1
}
