package notify_service

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/configrows"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	logDefaultRetentionDays = 90
	logMinRetentionDays     = 7
	logCleanupBatch         = 5000
	logCleanupMaxBatches    = 20
)

// logRetentionDays 读 config 表 notify.retention_days；没配/配歪用默认。
func logRetentionDays(ctx context.Context) int {
	days := logDefaultRetentionDays
	if globals.DB == nil || globals.DB.Pool == nil {
		return days
	}
	v := strings.TrimSpace(configrows.Get(ctx, globals.DB.Pool, "notify.retention_days"))
	if v == "" {
		return days
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < logMinRetentionDays {
		hlog.CtxWarnf(ctx, "notification_logs_cleanup: 忽略非法的 notify.retention_days=%q，按 %d 天执行", v, days)
		return days
	}
	return n
}

// CleanupLogs 按保留期删除过期的通知发送记录（分批，避免长事务）。
func CleanupLogs(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	days := logRetentionDays(ctx)
	var deleted int64
	for i := 0; i < logCleanupMaxBatches; i++ {
		tag, err := globals.DB.Pool.Exec(ctx, `
			DELETE FROM notification_logs
			WHERE id IN (
				SELECT id FROM notification_logs
				WHERE created_at < now() - ($1 || ' days')::interval
				ORDER BY id
				LIMIT $2
			)`, strconv.Itoa(days), logCleanupBatch)
		if err != nil {
			hlog.CtxWarnf(ctx, "notification_logs_cleanup: 删除失败: %v", err)
			return
		}
		n := tag.RowsAffected()
		deleted += n
		if n < logCleanupBatch {
			break
		}
	}
	if deleted > 0 {
		hlog.CtxInfof(ctx, "notification_logs_cleanup: 清理 %d 条超过 %d 天的通知记录", deleted, days)
	}
}
