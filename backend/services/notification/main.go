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
		HTTPModules:        app.NotificationServiceHTTPModules(),
		DisableIdentity:    true,
		DisableOAuthServer: true,
		DisableBilling:     true,
		MigrationEntities:  app.NotificationMigrationEntities(),
		ConfigMutator: func(cfg *config.Config) {
			cfg.Kitex.Enabled = false
			if cfg.Project.Name == "" || cfg.Project.Name == "backend-template" {
				cfg.Project.Name = "notification-service"
			}
		},
	})
	if err != nil {
		hlog.Fatalf("notification-service 初始化失败: %v", err)
	}

	if err = application.Run(); err != nil {
		hlog.Fatalf("notification-service 启动失败: %v", err)
	}

	<-ctx.Done()
	hlog.Info("notification-service 收到关闭信号，正在优雅关闭...")

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	if err := application.Shutdown(shutdownCtx); err != nil {
		hlog.Errorf("notification-service 关闭失败: %v", err)
	}

	hlog.Info("notification-service 已优雅关闭")
}
