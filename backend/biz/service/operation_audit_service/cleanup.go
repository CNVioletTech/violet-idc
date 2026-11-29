// Package operation_audit_service 负责 operation_records 的保留期清理。
//
// 采集在 pkg/middleware.OperationRecord（中间件），这里只管 TTL：
// 审计表只增不减，没有 TTL 迟早把库撑满，而且超出保留期的留存本身也不合规。
package operation_audit_service

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	// 默认保留 180 天：操作审计的追溯窗口通常比登录记录（90 天）长，
	// 资金类操作的争议往往在数月后才被提出。
	defaultRetentionDays = 180
	// 保留期下限：低于这个值等于自毁审计链，配置写错也不接受
	minRetentionDays = 30

	// 分批删，避免一条 DELETE 长时间持锁并撑爆 WAL
	cleanupBatchSize  = 5000
	cleanupMaxBatches = 200
)

// retentionDays 读 config 表里的 operation_audit.retention_days。
// 未配置、配歪或小于下限一律退回默认值（与 login_audit 的做法一致）。
func retentionDays(ctx context.Context) int {
	days := defaultRetentionDays
	if globals.DB == nil || globals.DB.Pool == nil {
		return days
	}
	var v string
	// config 是软删表，不带 deleted_at 过滤的话删掉这条配置也不会回到默认值
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT value FROM config WHERE key = 'operation_audit.retention_days' AND deleted_at IS NULL`).Scan(&v)
	if err != nil {
		return days
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < minRetentionDays {
		hlog.CtxWarnf(ctx, "operation_records_cleanup: 忽略非法的 operation_audit.retention_days=%q，按 %d 天执行", v, days)
		return days
	}
	return n
}

// Cleanup 按保留期删除过期操作记录。
// 走 idx_operation_records_created_at，先按索引挑一批 id 再按主键删。
func Cleanup(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	days := retentionDays(ctx)

	var deleted int64
	for i := 0; i < cleanupMaxBatches; i++ {
		tag, err := globals.DB.Pool.Exec(ctx, `
			DELETE FROM operation_records
			WHERE id IN (
				SELECT id FROM operation_records
				WHERE created_at < now() - ($1 || ' days')::interval
				ORDER BY id
				LIMIT $2
			)`, strconv.Itoa(days), cleanupBatchSize)
		if err != nil {
			hlog.CtxWarnf(ctx, "operation_records_cleanup: 删除失败: %v", err)
			return
		}
		n := tag.RowsAffected()
		deleted += n
		if n < cleanupBatchSize {
			break
		}
	}
	if deleted > 0 {
		hlog.CtxInfof(ctx, "operation_records_cleanup: 清理 %d 条超过 %d 天的操作记录", deleted, days)
	}
}
