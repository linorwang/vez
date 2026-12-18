// scheduler_test.go 验证调度来源按间隔产出任务、不同作业互不干扰，并在 ctx 取消时退出。
package service

import (
	"context"
	"errors"
	"testing"
	"time"
)

func TestSchedulerSourceProducesDueJobs(t *testing.T) {
	specs := []JobSpec{
		{Name: "fast", Interval: 20 * time.Millisecond, Command: "echo"},
		{Name: "slow", Interval: 80 * time.Millisecond, Command: "echo"},
	}
	src := NewSchedulerSource(discardLogger(), specs)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	deadline := time.After(250 * time.Millisecond)
	counts := map[string]int{}

	for {
		task, err := src.Next(ctx)
		if err != nil {
			t.Fatalf("did not expect error before cancel, got %v", err)
		}
		// 同包测试可直接读取 ExecTask 的 spec，按作业名分别计数，验证多个 timer 都能被选中。
		execTask, ok := task.(*ExecTask)
		if !ok {
			t.Fatalf("expected *ExecTask, got %T", task)
		}
		counts[execTask.spec.Name]++

		select {
		case <-deadline:
			cancel()
			if counts["fast"] == 0 || counts["slow"] == 0 {
				t.Fatalf("expected both jobs to fire at least once, got %v", counts)
			}
			// fast 间隔更短，到期次数应明显多于 slow。
			if counts["fast"] <= counts["slow"] {
				t.Fatalf("expected fast job to fire more often, got %v", counts)
			}
			return
		default:
		}
	}
}

func TestSchedulerSourceStopsOnCancel(t *testing.T) {
	src := NewSchedulerSource(discardLogger(), []JobSpec{
		{Name: "job", Interval: time.Second, Command: "echo"},
	})

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := src.Next(ctx)
		done <- err
	}()

	cancel()
	select {
	case err := <-done:
		if !errors.Is(err, context.Canceled) {
			t.Fatalf("expected context.Canceled, got %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("scheduler did not return within 2s after cancel")
	}
}

func TestSchedulerSourceCloseBeforeInitIsSafe(t *testing.T) {
	src := NewSchedulerSource(discardLogger(), []JobSpec{
		{Name: "a", Interval: time.Second, Command: "echo"},
	})
	// 首次 Next 之前 timer 尚未建立，Close 必须安全且可重复调用。
	for i := 0; i < 2; i++ {
		if err := src.Close(); err != nil {
			t.Fatalf("Close before init returned error: %v", err)
		}
	}
}

func TestSchedulerSourceCloseIsIdempotentAfterUse(t *testing.T) {
	src := NewSchedulerSource(discardLogger(), []JobSpec{
		{Name: "a", Interval: 20 * time.Millisecond, Command: "echo"},
		{Name: "b", Interval: 20 * time.Millisecond, Command: "echo"},
	})

	// 触发一次到期以建立 timer，再重复 Close，验证幂等且不 panic。
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if _, err := src.Next(ctx); err != nil {
		t.Fatalf("unexpected Next error: %v", err)
	}
	for i := 0; i < 3; i++ {
		if err := src.Close(); err != nil {
			t.Fatalf("repeated Close returned error: %v", err)
		}
	}
}
