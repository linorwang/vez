// run_test.go 覆盖 run 子命令的装配逻辑：
// buildServiceOptions 的路径优先级、错误处理与 DTO 映射，以及 logLevelValue 的解析期校验。
// 同包测试可直接访问 runConfigPath 等包内状态，每个用例结束后恢复全局变量与环境变量。
package main

import (
	"context"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"testing"
	"time"

	"vez/internal/service"
)

func discardLogger() *slog.Logger {
	return slog.New(slog.NewTextHandler(io.Discard, nil))
}

// writeConfig 把 content 写入临时目录并返回文件路径。
func writeConfig(t *testing.T, content string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "jobs.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatalf("write config: %v", err)
	}
	return path
}

// resetGlobals 在测试结束后恢复装配相关的全局状态，避免用例间串扰。
func resetGlobals(t *testing.T) {
	t.Helper()
	t.Setenv("VEZ_CONFIG", "")
	runConfigPath = ""
	t.Cleanup(func() { runConfigPath = "" })
}

const validConfig = `{
	"jobs": [
		{"name": "a", "interval": "20ms", "command": "echo", "args": ["hi"], "timeout": "2s", "workdir": "."}
	]
}`

func TestBuildServiceOptionsNoConfigReturnsNil(t *testing.T) {
	resetGlobals(t)

	src, err := buildServiceOptions(discardLogger())
	if err != nil {
		t.Fatalf("expected nil error without config, got %v", err)
	}
	if src != nil {
		t.Fatalf("expected nil source to fall back to heartbeat, got %T", src)
	}
}

func TestBuildServiceOptionsLoadsExplicitPath(t *testing.T) {
	resetGlobals(t)
	runConfigPath = writeConfig(t, validConfig)

	src, err := buildServiceOptions(discardLogger())
	if err != nil {
		t.Fatalf("expected source loaded, got %v", err)
	}
	scheduler, ok := src.(*service.SchedulerSource)
	if !ok {
		t.Fatalf("expected *service.SchedulerSource, got %T", src)
	}

	// 到期应产出 ExecTask，验证装配出的调度来源已持有可正常工作的作业定义。
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	task, err := scheduler.Next(ctx)
	if err != nil {
		t.Fatalf("scheduler did not produce task: %v", err)
	}
	if _, ok := task.(*service.ExecTask); !ok {
		t.Fatalf("expected *service.ExecTask, got %T", task)
	}
}

func TestBuildServiceOptionsEnvFallback(t *testing.T) {
	resetGlobals(t)
	t.Setenv("VEZ_CONFIG", writeConfig(t, validConfig))

	src, err := buildServiceOptions(discardLogger())
	if err != nil {
		t.Fatalf("expected source from VEZ_CONFIG, got %v", err)
	}
	if _, ok := src.(*service.SchedulerSource); !ok {
		t.Fatalf("expected *service.SchedulerSource, got %T", src)
	}
}

func TestBuildServiceOptionsExplicitPathBeatsEnv(t *testing.T) {
	resetGlobals(t)
	// 环境变量指向不存在的文件；显式路径指向合法文件。
	// 若优先级写反，会读取环境变量并报错。
	t.Setenv("VEZ_CONFIG", filepath.Join(t.TempDir(), "env-only.json"))
	runConfigPath = writeConfig(t, validConfig)

	src, err := buildServiceOptions(discardLogger())
	if err != nil {
		t.Fatalf("explicit --config should win over env, got %v", err)
	}
	if src == nil {
		t.Fatal("expected non-nil source")
	}
}

func TestBuildServiceOptionsMissingFileErrors(t *testing.T) {
	resetGlobals(t)
	runConfigPath = filepath.Join(t.TempDir(), "nope.json")

	src, err := buildServiceOptions(discardLogger())
	if err == nil {
		t.Fatal("expected error for missing config file, got nil")
	}
	if src != nil {
		t.Fatalf("expected nil source on error, got %T", src)
	}
}

func TestBuildServiceOptionsInvalidConfigErrors(t *testing.T) {
	resetGlobals(t)
	runConfigPath = writeConfig(t, `{"jobs": [{"name": "bad", "interval": "soon", "command": "echo"}]}`)

	if _, err := buildServiceOptions(discardLogger()); err == nil {
		t.Fatal("expected validation error for bad interval, got nil")
	}
}

func TestLogLevelValueStrictValidation(t *testing.T) {
	t.Run("valid level", func(t *testing.T) {
		var v logLevelValue
		if err := v.Set("DEBUG"); err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if !v.set || v.level != slog.LevelDebug {
			t.Fatalf("level not set correctly: set=%v level=%v", v.set, v.level)
		}
		if v.String() != "DEBUG" {
			t.Fatalf("String() = %q, want DEBUG", v.String())
		}
		if v.Type() != "level" {
			t.Fatalf("Type() = %q, want level", v.Type())
		}
	})

	t.Run("zero value hides default", func(t *testing.T) {
		var v logLevelValue
		if v.String() != "" {
			t.Fatalf("unset value String() = %q, want empty", v.String())
		}
	})

	t.Run("invalid level rejected at parse time", func(t *testing.T) {
		var v logLevelValue
		if err := v.Set("BOGUS"); err == nil {
			t.Fatal("expected parse error for BOGUS, got nil")
		}
		if v.set {
			t.Fatal("set flag must stay false after failed parse")
		}
	})
}
