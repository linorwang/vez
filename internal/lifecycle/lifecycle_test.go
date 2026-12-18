// lifecycle_test.go 验证 run 内核的退出码映射：
// ctx 取消与 svc 正常返回都映射为 0，svc 故障映射为 1。
// 信号监听本身是薄封装（signal.NotifyContext），这里只测与信号解耦的可注入部分。
package lifecycle

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

// stubService 按预定方式结束 Run：blockOnCtx 阻塞到 ctx 取消，
// fail/returnNil 立即返回，用于覆盖不同退出路径。
type stubService struct {
	err   error
	block bool
}

func (s *stubService) Run(ctx context.Context) error {
	if s.block {
		<-ctx.Done()
		return ctx.Err()
	}
	return s.err
}

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

func TestRunReturnsZeroOnContextCancel(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan int, 1)
	go func() { done <- run(ctx, discardLogger(), &stubService{block: true}) }()

	cancel()
	select {
	case code := <-done:
		if code != 0 {
			t.Fatalf("exit code = %d, want 0 on context cancel", code)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("run did not return within 2s after cancel")
	}
}

func TestRunReturnsZeroOnCleanExit(t *testing.T) {
	// svc 不阻塞、返回 nil，即便 ctx 未取消也应干净退出。
	code := run(context.Background(), discardLogger(), &stubService{})
	if code != 0 {
		t.Fatalf("exit code = %d, want 0 on clean exit", code)
	}
}

func TestRunReturnsOneOnServiceError(t *testing.T) {
	wantErr := errors.New("boom")
	code := run(context.Background(), discardLogger(), &stubService{err: wantErr})
	if code != 1 {
		t.Fatalf("exit code = %d, want 1 on service error", code)
	}
}
