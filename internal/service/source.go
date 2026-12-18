// source.go 定义任务来源抽象与内置的周期性来源。
// pool 只依赖 Source 接口，未来接入真实来源（队列、HTTP、管道等）时无需改动调度逻辑。
package service

import (
	"context"
	"log/slog"
	"time"
)

// defaultHeartbeatInterval 是内置心跳来源的默认周期。
const defaultHeartbeatInterval = 10 * time.Second

// Source 负责产出任务。
//
// Next 阻塞直到产出下一个任务：
//   - 返回 (task, nil) 表示成功产出一个任务；
//   - 返回 io.EOF（标准库哨兵错误）表示来源已正常耗尽，pool 会把在途任务排空后优雅停止；
//   - 返回其他错误表示来源故障，pool 记录日志后停止；
//   - ctx 被取消时应返回 ctx.Err()，由 pool 统一走收尾流程。
//
// 来源若持有需要显式释放的资源（如 time.Timer），可额外实现 io.Closer；
// pool 在 producer 退出后会统一调用一次 Close，未实现该接口的来源无需处理。
type Source interface {
	Next(ctx context.Context) (Task, error)
}

// PeriodicSource 按固定间隔周期性地产出任务，是 run 模式的默认来源，
// 用来在没有真实业务来源时维持可观测的心跳并验证整条调度链路。
type PeriodicSource struct {
	interval time.Duration
	newTask  func() Task
}

// NewPeriodicSource 创建周期来源。interval 非正时回退到默认周期，
// 避免 time.Timer 非正间隔立即到期而形成忙等；newTask 不能为 nil。
func NewPeriodicSource(interval time.Duration, newTask func() Task) *PeriodicSource {
	if interval <= 0 {
		interval = defaultHeartbeatInterval
	}
	return &PeriodicSource{interval: interval, newTask: newTask}
}

// Next 实现 Source 接口：等待一个周期或 ctx 取消。
func (s *PeriodicSource) Next(ctx context.Context) (Task, error) {
	timer := time.NewTimer(s.interval)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-timer.C:
		return s.newTask(), nil
	}
}

// newHeartbeatSource 构造默认心跳来源：每个周期产出一条记录心跳日志的任务。
func newHeartbeatSource(log *slog.Logger, interval time.Duration) Source {
	return NewPeriodicSource(interval, func() Task {
		return TaskFunc(func(context.Context) error {
			log.Info("service heartbeat")
			return nil
		})
	})
}
