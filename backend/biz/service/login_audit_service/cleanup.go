package login_audit_service

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	// 默认保留 90 天：够覆盖一个季度的安全复盘，又不至于让被扫时暴涨的失败记录长期压在表上
	defaultRetentionDays = 90
	// 保留期下限：低于这个值等于自毁审计链，配置写错也不接受
	minRetentionDays = 7

	// 单批删除量。接上失败审计后这张表的写入从"一天几条"变成"被扫时每秒几十条"，
	// 一条 DELETE 打掉几百万行会长时间持锁并撑爆 WAL，所以分批小步删。
	cleanupBatchSize = 5000
	// 单次任务的批次上限，避免异常数据量把定时任务拖成长事务；删不完下一轮接着删
	cleanupMaxBatches = 200
)

// retentionDays 读 config 表里的 login_audit.retention_days，仿 insight.* / referral.* 的做法。
// 未配置、配歪或小于下限一律退回默认值。
func retentionDays(ctx context.Context) int {
	days := defaultRetentionDays
	if globals.DB == nil || globals.DB.Pool == nil {
		return days
	}
	var v string
	// config 是软删表，不带 deleted_at 过滤的话删掉这条配置也不会回到默认值
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT value FROM config WHERE key = 'login_audit.retention_days' AND deleted_at IS NULL`).Scan(&v)
	if err != nil {
		return days
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil || n < minRetentionDays {
		hlog.CtxWarnf(ctx, "login_records_cleanup: 忽略非法的 login_audit.retention_days=%q，按 %d 天执行", v, days)
		return days
	}
	return n
}

// Cleanup 按保留期删除过期登录记录。
//
// 删除条件只看 created_at（表上已有 idx_login_records_created_at），
// 成功与失败一视同仁：保留期是合规口径，不该因为某类记录"看着重要"就单独留着。
func Cleanup(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	days := retentionDays(ctx)

	var deleted int64
	for i := 0; i < cleanupMaxBatches; i++ {
		// 先按 created_at 索引挑出一批 id 再按主键删，避免每批都全表扫一遍
		tag, err := globals.DB.Pool.Exec(ctx, `
			DELETE FROM login_records
			WHERE id IN (
				SELECT id FROM login_records
				WHERE created_at < now() - ($1 || ' days')::interval
				ORDER BY id
				LIMIT $2
			)`, strconv.Itoa(days), cleanupBatchSize)
		if err != nil {
			hlog.CtxWarnf(ctx, "login_records_cleanup: 删除失败: %v", err)
			return
		}
		n := tag.RowsAffected()
		deleted += n
		if n < cleanupBatchSize {
			break
		}
	}
	if deleted > 0 {
		hlog.CtxInfof(ctx, "login_records_cleanup: 清理 %d 条超过 %d 天的登录记录", deleted, days)
	}
}
