// iam-service 独立启动入口（微服务拆分，docs/microservice-roadmap.md）。
//
// 复用主应用容器，仅装配 管理后台/RBAC 模块 (core.admin + platform.common) 与 iam 域实体迁移，
// 关闭其余领域与 Kitex。
package main

import (
	"context"
	"os/signal"
	"syscall"
	"time"

	"Printf/backend_template/internal/app"
	"Printf/backend_template/internal/config"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()

	application, err := app.New(app.Options{
		HTTPModules:         app.IamServiceHTTPModules(),
		DisableNotification: true,
		DisableIdentity:     true,
		DisableOAuthServer:  true,
		DisableBilling:      true,
		MigrationEntities:   app.IamMigrationEntities(),
		ConfigMutator: func(cfg *config.Config) {
			cfg.Kitex.Enabled = false
			if cfg.Project.Name == "" || cfg.Project.Name == "backend-template" {
				cfg.Project.Name = "iam-service"
			}
		},
	})
	if err != nil {
		hlog.Fatalf("iam-service 初始化失败: %v", err)
	}

	if err = application.Run(); err != nil {
		hlog.Fatalf("iam-service 启动失败: %v", err)
	}

	<-ctx.Done()
	hlog.Info("iam-service 收到关闭信号，正在优雅关闭...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := application.Shutdown(shutdownCtx); err != nil {
		hlog.Errorf("iam-service 关闭失败: %v", err)
	}

	hlog.Info("iam-service 已优雅关闭")
}
