// exec_task_test.go 验证外部命令任务的成败与超时。
//
// 采用 Go 标准的 helper-process 模式：让被测子进程重入当前测试二进制，
// 通过 -test.run 定位到 TestHelperProcess 并以环境变量激活，避免依赖 PATH 中的具体程序。
package service

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"testing"
	"time"
)

// TestHelperProcess 不是普通测试：仅当 GO_WANT_HELPER_PROCESS=1 时作为子进程入口执行。
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}

	mode := "ok"
	for i, a := range os.Args {
		if a == "--" && i+1 < len(os.Args) {
			mode = os.Args[i+1]
		}
	}

	switch mode {
	case "ok":
		fmt.Fprintln(os.Stdout, "hello")
		os.Exit(0)
	case "fail":
		fmt.Fprintln(os.Stderr, "boom")
		os.Exit(3)
	case "hang":
		time.Sleep(10 * time.Second)
	default:
		os.Exit(2)
	}
}

// helperSpec 构造一个重入测试二进制的作业定义。
func helperSpec(mode string, timeout time.Duration) JobSpec {
	return JobSpec{
		Name:     "helper",
		Interval: time.Second,
		Timeout:  timeout,
		Command:  os.Args[0],
		Args:     []string{"-test.run=TestHelperProcess", "--", mode},
	}
}

func TestExecTaskSuccess(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	task := NewExecTask(slog.New(slog.NewTextHandler(io.Discard, nil)), helperSpec("ok", 0))
	if err := task.Do(context.Background()); err != nil {
		t.Fatalf("expected success, got %v", err)
	}
}

func TestExecTaskNonZeroExit(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	task := NewExecTask(slog.New(slog.NewTextHandler(io.Discard, nil)), helperSpec("fail", 0))
	err := task.Do(context.Background())
	if err == nil {
		t.Fatal("expected error for non-zero exit, got nil")
	}
	if !strings.Contains(err.Error(), "helper") {
		t.Fatalf("expected error to reference job name, got %v", err)
	}
}

func TestExecTaskTimeoutKillsProcess(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	task := NewExecTask(slog.New(slog.NewTextHandler(io.Discard, nil)), helperSpec("hang", 100*time.Millisecond))

	done := make(chan error, 1)
	go func() { done <- task.Do(context.Background()) }()

	select {
	case err := <-done:
		if err == nil || !strings.Contains(err.Error(), "timed out") {
			t.Fatalf("expected timeout error, got %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("timeout did not kill the hanging process in time")
	}
}

func TestExecTaskRespectsContextCancel(t *testing.T) {
	t.Setenv("GO_WANT_HELPER_PROCESS", "1")
	task := NewExecTask(slog.New(slog.NewTextHandler(io.Discard, nil)), helperSpec("hang", 0))

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- task.Do(ctx) }()

	time.Sleep(100 * time.Millisecond)
	cancel()

	select {
	case err := <-done:
		// 被 ctx 取消会以 exec 错误形式返回，关键是进程已被及时终止而非等到 hang 结束。
		if err == nil {
			t.Fatal("expected error after context cancel, got nil")
		}
		if errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("cancel should not be reported as deadline exceeded: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("context cancel did not kill the process in time")
	}
}
