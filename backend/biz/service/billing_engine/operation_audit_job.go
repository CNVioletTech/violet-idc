package billing_engine

import (
	"context"

	"Printf/backend_template/biz/service/operation_audit_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// runOperationRecordsCleanup 每日按保留期清理 operation_records。
// 管理端每次写操作都会留痕，没有 TTL 这张表只会一直涨。
func runOperationRecordsCleanup(ctx context.Context, _ *config.BillingConfig) {
	operation_audit_service.Cleanup(ctx)
	cleanupJobRuns(ctx)
}

// jobRunRetentionDays 执行记录保留天数。
//
// oem_webhook_dispatch 每分钟跑一次，一天就是 1440 条——不设保留期这张表
// 会比它记录的任务本身还大。30 天足够覆盖「上个月出账到底跑没跑」这类追溯。
const jobRunRetentionDays = 30

func cleanupJobRuns(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	tag, err := globals.DB.Pool.Exec(ctx,
		`DELETE FROM job_runs WHERE started_at < NOW() - ($1 || ' days')::interval`,
		jobRunRetentionDays)
	if err != nil {
		hlog.CtxWarnf(ctx, "[JOBS] 清理执行记录失败: %v", err)
		return
	}
	if n := tag.RowsAffected(); n > 0 {
		hlog.CtxInfof(ctx, "[JOBS] 已清理 %d 条超过 %d 天的执行记录", n, jobRunRetentionDays)
	}
}
