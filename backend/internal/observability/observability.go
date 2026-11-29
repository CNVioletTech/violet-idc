package observability

import (
	"context"

	"Printf/backend_template/internal/config"
)

// Setup 初始化所有可观测性组件
func Setup(cfg *config.Config) error {
	// 设置日志
	if err := SetupLogging(cfg); err != nil {
		return err
	}

	// 设置链路追踪
	if err := SetupTracing(cfg); err != nil {
		return err
	}

	return nil
}

// Shutdown 优雅地关闭所有可观测性组件
func Shutdown(ctx context.Context) error {
	// 关闭链路追踪
	if err := ShutdownTracing(ctx); err != nil {
		return err
	}

	return nil
}
