// Package service 是常驻业务逻辑的落点。
//
// 当前实现为一个 producer/worker 任务池：单个 producer 从 Source 拉取任务并写入
// 有界缓冲 channel，固定数量的 worker 从同一 channel 消费。缓冲让 worker 全部忙时
// producer 仍能继续从来源拉取任务，避免调度循环被队头阻塞；缓冲占满后投递自然反压，
// 任务既不丢失也不会无界堆积。所有 goroutine 都绑定传入的 context，ctx 取消后
// producer 停止投递、关闭 channel，worker 把在途任务排空后退出。
package service

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"runtime"
	"sync"
	"time"
)

// errShutdownTimeout 表示优雅收尾超过 WithShutdownTimeout 设定的上限，
// 仍有在途任务未退出，pool 只能放弃等待让进程结束。
var errShutdownTimeout = errors.New("graceful shutdown timed out")

// defaultQueueSize 是任务 channel 的默认缓冲长度。
// 取一个与 worker 数无关的固定常量，保证零配置下也能吸收短时突发、
// 不让慢任务立刻反压到调度循环；占满后仍会自然反压，不会无界占用内存。
const defaultQueueSize = 128

// Service 持有任务来源、worker 数量、队列缓冲长度与收尾超时，依赖均通过构造函数和 Option 显式注入。
type Service struct {
	log             *slog.Logger
	source          Source
	workers         int
	queueSize       int
	shutdownTimeout time.Duration
}

// Option 以 functional option 方式配置 Service 的可选依赖，避免巨型 config struct。
type Option func(*Service)

// WithWorkers 设置消费任务的 worker goroutine 数量。
// 传入非正值时回退到默认值 runtime.NumCPU()，而非静默使用非法值。
func WithWorkers(n int) Option {
	return func(s *Service) {
		s.workers = n
	}
}

// WithQueueSize 设置任务 channel 的缓冲长度。
// 缓冲内的任务可在所有 worker 忙碌时继续排队，缓冲占满后 producer 才会被反压；
// 传入非正值时回退到 defaultQueueSize，而非静默使用非法值。
func WithQueueSize(n int) Option {
	return func(s *Service) {
		s.queueSize = n
	}
}

// WithShutdownTimeout 设置 ctx 取消后等待在途任务排空的上限。
// 默认零值表示不设限、一直等待任务尊重 ctx 自然退出；传入正值后，
// 超时仍有任务未结束会记录日志并返回 errShutdownTimeout，避免不合作的任务让进程永远挂在收尾阶段。
// 传入非正值按零值处理（不设限），而非静默使用一个看似合法的负时长。
func WithShutdownTimeout(d time.Duration) Option {
	return func(s *Service) {
		s.shutdownTimeout = d
	}
}

// WithSource 替换任务来源，便于在 run 装配处接入真实来源或在测试中注入假来源。
func WithSource(src Source) Option {
	return func(s *Service) {
		s.source = src
	}
}

// New 是统一的构造入口。未显式配置时使用 NumCPU 个 worker、
// defaultQueueSize 长度的缓冲队列和默认心跳来源。
func New(log *slog.Logger, opts ...Option) *Service {
	s := &Service{
		log:       log,
		workers:   runtime.NumCPU(),
		queueSize: defaultQueueSize,
	}
	for _, opt := range opts {
		opt(s)
	}
	if s.workers <= 0 {
		s.workers = runtime.NumCPU()
	}
	if s.queueSize <= 0 {
		s.queueSize = defaultQueueSize
	}
	if s.shutdownTimeout < 0 {
		s.shutdownTimeout = 0
	}
	if s.source == nil {
		s.source = newHeartbeatSource(log, defaultHeartbeatInterval)
	}
	return s
}

// Run 实现 lifecycle.Service 接口，阻塞直到 ctx 取消、来源耗尽或来源故障。
func (s *Service) Run(ctx context.Context) error {
	tasks := make(chan Task, s.queueSize)
	var wg sync.WaitGroup

	// worker 只负责消费，range 到 channel 关闭后自行退出。
	for i := 0; i < s.workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for task := range tasks {
				// 单个任务失败只记录、不拖垮整个 pool，保证任务间错误隔离。
				if err := task.Do(ctx); err != nil {
					s.log.Error("task failed", slog.Any("err", err))
				}
			}
		}()
	}

	producerErr := s.produce(ctx, tasks)
	// produce 返回后 tasks 已关闭：先释放来源持有的资源，再等待在途任务排空。
	s.closeSource()
	shutdownErr := s.waitWorkers(&wg)

	// 来源正常耗尽（io.EOF）视为优雅停止：ctx 未取消时返回 nil，
	// 取消过程中耗尽则返回 ctx.Err()，与信号驱动的收尾语义保持一致。
	var result error
	if errors.Is(producerErr, io.EOF) {
		result = ctx.Err()
	} else {
		result = producerErr
	}
	// 仅当没有更优先的来源/取消错误时，才把收尾超时作为返回值，避免掩盖根因。
	if shutdownErr != nil && result == nil {
		result = shutdownErr
	}
	return result
}

// closeSource 在 producer 退出后统一释放来源资源。
// 只有实现了 io.Closer 的来源才需要调用；Close 的错误只记录、不改变退出路径，
// 以免收尾失败掩盖 producer 的原始结果。
func (s *Service) closeSource() {
	closer, ok := s.source.(io.Closer)
	if !ok {
		return
	}
	if err := closer.Close(); err != nil {
		s.log.Error("close source failed", slog.Any("err", err))
	}
}

// waitWorkers 等待在途任务排空；配置 WithShutdownTimeout 后给收尾设上限。
// 返回 errShutdownTimeout 表示超时仍有 worker 未退出，nil 表示全部干净结束。
// 超时路径下等待 wg 的 goroutine 会留到任务最终结束（通常随进程退出而终止），
// 这是为不合作任务设硬上限所付出的可接受代价。
func (s *Service) waitWorkers(wg *sync.WaitGroup) error {
	if s.shutdownTimeout <= 0 {
		wg.Wait()
		return nil
	}

	done := make(chan struct{})
	go func() {
		wg.Wait()
		close(done)
	}()

	select {
	case <-done:
		return nil
	case <-time.After(s.shutdownTimeout):
		s.log.Error("shutdown timeout, some tasks did not finish",
			slog.Duration("timeout", s.shutdownTimeout))
		return errShutdownTimeout
	}
}

// produce 是唯一的发送方，负责从来源拉取任务并写入 tasks。
// 关闭 channel 的责任归发送方：退出时一律 close，让 worker 的 range 能结束。
func (s *Service) produce(ctx context.Context, tasks chan<- Task) error {
	defer close(tasks)

	for {
		task, err := s.source.Next(ctx)
		if err != nil {
			// io.EOF 表示来源正常耗尽，交由上层按优雅停止处理。
			return err
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case tasks <- task:
		}
	}
}
