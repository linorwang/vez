// exec_task.go 实现执行外部命令的 Task。
//
// 子进程的生命周期绑定到传入 context：进程退出信号或单任务超时都会取消 context，
// exec.CommandContext 随之终止子进程；WaitDelay 兜底处理被 kill 后仍不退出的情况。
// 命令输出与退出状态以结构化日志记录，退出码非 0 视为任务失败并返回错误。
package service

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os/exec"
	"time"
)

// killWaitDelay 是 context 取消后等待子进程（含其残留句柄）退出的兜底时长。
const killWaitDelay = 5 * time.Second

// ExecTask 启动一个外部命令并等待其结束。
type ExecTask struct {
	log  *slog.Logger
	spec JobSpec
}

// NewExecTask 根据作业定义构造一个可执行任务。
func NewExecTask(log *slog.Logger, spec JobSpec) *ExecTask {
	return &ExecTask{log: log, spec: spec}
}

// Do 实现 Task 接口。
func (t *ExecTask) Do(ctx context.Context) error {
	spec := t.spec

	// 声明了单任务超时时派生独立 context；否则直接复用进程级 ctx。
	runCtx := ctx
	if spec.Timeout > 0 {
		var cancel context.CancelFunc
		runCtx, cancel = context.WithTimeout(ctx, spec.Timeout)
		defer cancel()
	}

	cmd := exec.CommandContext(runCtx, spec.Command, spec.Args...)
	cmd.Dir = spec.WorkDir
	// 取消后先终止，若 killWaitDelay 内仍未退出则强制清理，避免僵尸子进程拖住 worker。
	cmd.WaitDelay = killWaitDelay

	start := time.Now()
	t.log.Info("job starting",
		slog.String("job", spec.Name),
		slog.String("command", spec.Command),
		slog.Any("args", spec.Args),
	)

	output, err := cmd.CombinedOutput()
	elapsed := time.Since(start)

	// 区分超时与普通失败，让日志能直接看出失败类型。
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		t.log.Error("job timed out",
			slog.String("job", spec.Name),
			slog.Duration("elapsed", elapsed),
			slog.Duration("timeout", spec.Timeout),
			slog.String("output", string(output)),
		)
		return fmt.Errorf("job %q timed out after %s", spec.Name, spec.Timeout)
	}
	if err != nil {
		t.log.Error("job failed",
			slog.String("job", spec.Name),
			slog.Duration("elapsed", elapsed),
			slog.Any("err", err),
			slog.String("output", string(output)),
		)
		return fmt.Errorf("job %q: %w", spec.Name, err)
	}

	t.log.Info("job finished",
		slog.String("job", spec.Name),
		slog.Duration("elapsed", elapsed),
		slog.String("output", string(output)),
	)
	return nil
}
