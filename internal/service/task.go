// task.go 定义常驻模式下的任务抽象。
// pool 只负责调度，不关心任务的具体内容，业务通过实现 Task 接口注入。
package service

import "context"

// Task 是 worker 实际执行的最小工作单元。
// Do 必须尊重 ctx：pool 在收尾阶段取消 ctx 后，Do 应尽快返回。
type Task interface {
	Do(ctx context.Context) error
}

// TaskFunc 让普通函数满足 Task 接口，便于用轻量函数构造任务，
// 免去为每种一次性任务都定义一个具名类型。
type TaskFunc func(ctx context.Context) error

// Do 实现 Task 接口。
func (f TaskFunc) Do(ctx context.Context) error {
	return f(ctx)
}
