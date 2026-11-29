package billing_engine

import (
	"Printf/backend_template/biz/service/notify_service"
	"context"

	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/internal/config"
)

// runLoginRecordsCleanup 每日按保留期清理 login_records。
// 登录失败也开始落库后，被撞库时这张表的增长量级完全由攻击者决定，必须有 TTL。
func runLoginRecordsCleanup(ctx context.Context, _ *config.BillingConfig) {
	login_audit_service.Cleanup(ctx)
}

// runNotificationLogsCleanup 通知发送记录按保留期清理（notify.retention_days）。
func runNotificationLogsCleanup(ctx context.Context, _ *config.BillingConfig) {
	notify_service.CleanupLogs(ctx)
}
