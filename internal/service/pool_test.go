// pool_test.go 验证 producer/worker 池的编排契约：
// 来源耗尽时排空在途任务、来源故障向上传播、任务错误相互隔离，以及 worker 配置回退。
package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"runtime"
	"sync/atomic"
	"testing"
	"time"
)

// discardLogger 返回丢弃全部输出的 logger，避免测试污染控制台。
func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// scriptSource 按预置脚本依次返回任务，耗尽后返回固定的终结错误。
type scriptSource struct {
	tasks []Task
	final error
	pos   int
}

func (s *scriptSource) Next(context.Context) (Task, error) {
	if s.pos < len(s.tasks) {
		task := s.tasks[s.pos]
		s.pos++
		return task, nil
	}
	return nil, s.final
}

// countingTask 每执行一次就对计数器加一，可选择性返回错误。
func countingTask(executed *atomic.Int32, err error) Task {
	return TaskFunc(func(context.Context) error {
		executed.Add(1)
		return err
	})
}

func TestRunDrainsQueuedTasksOnEOF(t *testing.T) {
	const total = 5
	var executed atomic.Int32
	tasks := make([]Task, total)
	for i := range tasks {
		tasks[i] = countingTask(&executed, nil)
	}
	src := &scriptSource{tasks: tasks, final: io.EOF}

	svc := New(discardLogger(), WithWorkers(2), WithSource(src))
	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("expected nil on source exhaustion, got %v", err)
	}
	if got := executed.Load(); got != total {
		t.Fatalf("expected all %d tasks drained, got %d", total, got)
	}
}

func TestRunPropagatesSourceError(t *testing.T) {
	var executed atomic.Int32
	sentinel := errors.New("source broken")
	src := &scriptSource{
		tasks: []Task{countingTask(&executed, nil)},
		final: sentinel,
	}

	svc := New(discardLogger(), WithWorkers(1), WithSource(src))
	err := svc.Run(context.Background())
	if !errors.Is(err, sentinel) {
		t.Fatalf("expected sentinel source error, got %v", err)
	}
	if executed.Load() != 1 {
		t.Fatalf("expected the task before failure to run once, got %d", executed.Load())
	}
}

func TestTaskErrorsDoNotStopPool(t *testing.T) {
	const total = 3
	var executed atomic.Int32
	taskErr := errors.New("boom")
	src := &scriptSource{
		tasks: []Task{
			countingTask(&executed, nil),
			countingTask(&executed, taskErr),
			countingTask(&executed, nil),
		},
		final: io.EOF,
	}

	svc := New(discardLogger(), WithWorkers(1), WithSource(src))
	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("task errors must not surface as Run error, got %v", err)
	}
	if got := executed.Load(); got != total {
		t.Fatalf("expected all %d tasks to run despite one failure, got %d", total, got)
	}
}

func TestWithWorkersFallsBackToNumCPU(t *testing.T) {
	base := runtime.NumCPU()

	cases := map[string]struct {
		given int
		want  int
	}{
		"zero":     {0, base},
		"negative": {-3, base},
		"explicit": {4, 4},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc := New(discardLogger(), WithWorkers(tc.given))
			if svc.workers != tc.want {
				t.Fatalf("workers = %d, want %d", svc.workers, tc.want)
			}
		})
	}
}

func TestWithQueueSizeFallsBackToDefault(t *testing.T) {
	cases := map[string]struct {
		given int
		want  int
	}{
		"zero":     {0, defaultQueueSize},
		"negative": {-2, defaultQueueSize},
		"explicit": {8, 8},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			svc := New(discardLogger(), WithQueueSize(tc.given))
			if svc.queueSize != tc.want {
				t.Fatalf("queueSize = %d, want %d", svc.queueSize, tc.want)
			}
		})
	}
}

// burstSource 先产出一个阻塞任务占住唯一 worker，随后快速产出剩余任务；
// 全部投完后返回 io.EOF。nextCalls 记录 producer 实际从来源拉取了多少个任务。
type burstSource struct {
	total     int
	gate      chan struct{}
	executed  *atomic.Int32
	nextCalls *atomic.Int32
}

func (s *burstSource) Next(context.Context) (Task, error) {
	n := int(s.nextCalls.Add(1))
	if n > s.total {
		return nil, io.EOF
	}
	if n == 1 {
		// 首个任务阻塞到 gate 关闭，模拟慢任务占住 worker。
		return TaskFunc(func(context.Context) error {
			<-s.gate
			s.executed.Add(1)
			return nil
		}), nil
	}
	return countingTask(s.executed, nil), nil
}

func TestRunBufferedQueueAbsorbsBurstWhileWorkerBusy(t *testing.T) {
	// 1 个 worker、长度 2 的缓冲：首个任务占住 worker 后，
	// producer 应能继续把后续 2 个任务拉进缓冲，而不是被无缓冲 channel 反压。
	const queue = 2
	var executed, nextCalls atomic.Int32
	gate := make(chan struct{})
	src := &burstSource{total: queue + 1, gate: gate, executed: &executed, nextCalls: &nextCalls}

	svc := New(discardLogger(), WithWorkers(1), WithQueueSize(queue), WithSource(src))
	done := make(chan error, 1)
	go func() { done <- svc.Run(context.Background()) }()

	// 等待 producer 把 1 个在途任务 + queue 个缓冲任务全部拉出，再返回 io.EOF。
	deadline := time.After(2 * time.Second)
	for nextCalls.Load() < int32(queue+1) {
		select {
		case <-deadline:
			close(gate)
			t.Fatalf("producer stalled while worker busy: nextCalls=%d, want %d", nextCalls.Load(), queue+1)
		case <-time.After(5 * time.Millisecond):
		}
	}
	// 此时 worker 仍被首个任务占住，已执行的应只有 0 个，证明其余任务都在缓冲里。
	if got := executed.Load(); got != 0 {
		close(gate)
		t.Fatalf("expected no task completed while gate closed, got %d", got)
	}

	close(gate)
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("expected graceful drain, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pool did not stop after gate released")
	}
	if got := executed.Load(); got != int32(queue+1) {
		t.Fatalf("expected all %d tasks executed, got %d", queue+1, got)
	}
}

func TestRunStopsWhenContextCanceled(t *testing.T) {
	// 周期源不会主动耗尽，只能靠 ctx 取消停止，验证默认链路下的收尾。
	svc := New(discardLogger(), WithWorkers(2),
		WithSource(NewPeriodicSource(time.Millisecond, func() Task {
			return TaskFunc(func(context.Context) error { return nil })
		})))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- svc.Run(ctx) }()

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("pool did not stop within 2s after context cancel")
	}
}

// closeTrackingSource 立即耗尽并记录 Close 调用次数，验证 pool 的统一收尾。
type closeTrackingSource struct {
	closed atomic.Int32
}

func (s *closeTrackingSource) Next(context.Context) (Task, error) {
	return nil, io.EOF
}

func (s *closeTrackingSource) Close() error {
	s.closed.Add(1)
	return nil
}

func TestRunClosesSourceOnceOnExit(t *testing.T) {
	src := &closeTrackingSource{}
	svc := New(discardLogger(), WithWorkers(1), WithSource(src))

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("expected clean exit, got %v", err)
	}
	if got := src.closed.Load(); got != 1 {
		t.Fatalf("Close calls = %d, want 1", got)
	}
}

// blockingThenEOFSource 首次产出一个忽略 ctx、阻塞到 gate 关闭的任务，
// 再次调用即耗尽（io.EOF）。用来模拟不合作任务在优雅收尾阶段迟迟不退出。
type blockingThenEOFSource struct {
	gate    chan struct{}
	started bool
}

func (s *blockingThenEOFSource) Next(context.Context) (Task, error) {
	if s.started {
		return nil, io.EOF
	}
	s.started = true
	return TaskFunc(func(context.Context) error {
		<-s.gate
		return nil
	}), nil
}

func TestRunShutdownTimeoutForcesReturn(t *testing.T) {
	gate := make(chan struct{})
	t.Cleanup(func() { close(gate) }) // 测试结束放行，让残留 worker 最终退出。

	svc := New(discardLogger(), WithWorkers(1),
		WithShutdownTimeout(50*time.Millisecond),
		WithSource(&blockingThenEOFSource{gate: gate}))

	start := time.Now()
	err := svc.Run(context.Background())
	if !errors.Is(err, errShutdownTimeout) {
		t.Fatalf("expected errShutdownTimeout, got %v", err)
	}
	// 必须在超时附近返回，而不是等待任务自然结束。
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("Run took %s, shutdown deadline not honored", elapsed)
	}
}

func TestRunShutdownTimeoutAllowsCooperativeDrain(t *testing.T) {
	// 任务很快自行结束，来源随即耗尽；给了充裕的超时也应正常返回 nil。
	src := &scriptSource{
		tasks: []Task{countingTask(new(atomic.Int32), nil)},
		final: io.EOF,
	}
	svc := New(discardLogger(), WithWorkers(1),
		WithShutdownTimeout(time.Second),
		WithSource(src))

	if err := svc.Run(context.Background()); err != nil {
		t.Fatalf("expected clean drain before shutdown timeout, got %v", err)
	}
}

func TestWithShutdownTimeoutNormalizesNegative(t *testing.T) {
	svc := New(discardLogger(), WithShutdownTimeout(-time.Second))
	if svc.shutdownTimeout != 0 {
		t.Fatalf("negative timeout should normalize to 0 (no limit), got %v", svc.shutdownTimeout)
	}
}
