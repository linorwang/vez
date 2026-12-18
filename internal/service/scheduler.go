// scheduler.go 实现基于固定间隔的任务来源。
//
// 每个 JobSpec 持有独立的 time.Timer，SchedulerSource 用 reflect.Select 在单次
// Next 调用里同时等待所有 timer 与 ctx.Done，避免为每个作业各起一个 goroutine；
// 哪个作业到期就产出对应的外部命令任务（见 exec_task.go）。
package service

import (
	"context"
	"log/slog"
	"reflect"
	"sync"
	"time"
)

// JobSpec 是 service 侧的作业定义，时长字段已在装配处解析为 time.Duration。
type JobSpec struct {
	// Name 是作业唯一标识，写入日志与任务上下文，便于区分输出来源。
	Name string
	// Interval 是两次运行之间的固定间隔，必须为正。
	Interval time.Duration
	// Timeout 是单次执行上限；0 表示不单独限时。
	Timeout time.Duration
	// Command 是要启动的可执行文件。
	Command string
	// Args 是命令参数。
	Args []string
	// WorkDir 是子进程工作目录，空串表示继承当前进程目录。
	WorkDir string
}

// SchedulerSource 按各自间隔周期性地产出作业任务。
type SchedulerSource struct {
	log   *slog.Logger
	specs []JobSpec

	timers []*time.Timer
	cases  []reflect.SelectCase
	ready  bool

	closeOnce sync.Once
}

// NewSchedulerSource 创建调度来源。specs 应由装配处完成校验（非空、间隔为正）。
func NewSchedulerSource(log *slog.Logger, specs []JobSpec) *SchedulerSource {
	return &SchedulerSource{log: log, specs: specs}
}

// init 在首次 Next 时按每个作业的间隔建立 timer，并追加 ctx.Done 分支。
func (s *SchedulerSource) init(ctx context.Context) {
	s.timers = make([]*time.Timer, len(s.specs))
	s.cases = make([]reflect.SelectCase, len(s.specs)+1)

	for i, spec := range s.specs {
		// 首次到期时间为一个间隔之后，与 PeriodicSource 的心跳节奏保持一致。
		t := time.NewTimer(spec.Interval)
		s.timers[i] = t
		s.cases[i] = reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(t.C)}
	}
	// 末位固定为 ctx.Done，使收尾能从同一次 Select 中返回。
	s.cases[len(s.specs)] = reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(ctx.Done())}
	s.ready = true
}

// Next 实现 Source 接口：阻塞直到某个作业到期或 ctx 取消。
func (s *SchedulerSource) Next(ctx context.Context) (Task, error) {
	if !s.ready {
		s.init(ctx)
	}

	chosen, _, _ := reflect.Select(s.cases)
	// 末位分支是 ctx.Done。
	if chosen == len(s.specs) {
		s.Close()
		return nil, ctx.Err()
	}

	spec := s.specs[chosen]
	// 重置该作业的 timer 以安排下一轮，然后产出本次任务。
	s.timers[chosen].Reset(spec.Interval)

	s.log.Info("job due", slog.String("job", spec.Name))
	return NewExecTask(s.log, spec), nil
}

// Close 释放来源持有的全部 timer，实现 io.Closer。
// 幂等：无论被 Next 的 ctx 分支还是 pool 的统一收尾调用多少次，实际只清理一次；
// 在首次 Next 之前调用也安全（此时尚未建立 timer）。
func (s *SchedulerSource) Close() error {
	s.closeOnce.Do(func() {
		for _, t := range s.timers {
			if t != nil {
				t.Stop()
			}
		}
	})
	return nil
}
