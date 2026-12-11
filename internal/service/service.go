// Package service 是常驻业务逻辑的落点。
// 第一版只做占位：等待 context 取消，验证 daemon 生命周期链路。
package service

import (
	"context"
	"log/slog"
	"time"
)

// Service 当前没有任何外部依赖，后续通过构造函数注入。
type Service struct {
	log *slog.Logger
}

// New 是统一的构造入口，所有依赖从这里显式传入。
func New(log *slog.Logger) *Service {
	return &Service{log: log}
}

// Run 实现 daemon.Service 接口。
func (s *Service) Run(ctx context.Context) error {
	ticker := time.NewTicker(10 * time.Second)
	defer ticker.Stop()

	for {
		select {
		case <-ctx.Done():
			s.log.Info("shutdown signal received, cleaning up")
			return ctx.Err()
		case <-ticker.C:
			s.log.Info("service heartbeat")
		}
	}
}
