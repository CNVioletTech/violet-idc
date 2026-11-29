// data-transfer-service 独立启动入口（微服务拆分，docs/microservice-roadmap.md）。
//
// 复用主应用容器，仅装配 数据导入导出模块 (extension.data-transfer + platform.common) 与数据模板实体迁移，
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
		HTTPModules:         app.DataTransferServiceHTTPModules(),
		DisableNotification: true,
		DisableIdentity:     true,
		DisableOAuthServer:  true,
		DisableBilling:      true,
		MigrationEntities:   app.DataTransferMigrationEntities(),
		ConfigMutator: func(cfg *config.Config) {
			cfg.Kitex.Enabled = false
			if cfg.Project.Name == "" || cfg.Project.Name == "backend-template" {
				cfg.Project.Name = "data-transfer-service"
			}
		},
	})
	if err != nil {
		hlog.Fatalf("data-transfer-service 初始化失败: %v", err)
	}

	if err = application.Run(); err != nil {
		hlog.Fatalf("data-transfer-service 启动失败: %v", err)
	}

	<-ctx.Done()
	hlog.Info("data-transfer-service 收到关闭信号，正在优雅关闭...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := application.Shutdown(shutdownCtx); err != nil {
		hlog.Errorf("data-transfer-service 关闭失败: %v", err)
	}

	hlog.Info("data-transfer-service 已优雅关闭")
}
