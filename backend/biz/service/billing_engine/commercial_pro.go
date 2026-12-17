package billing_engine

// 计费任务里的商业版部分：资源洞察分析、客户健康分、OEM 回调投递、代理商月结对账单，
// 以及到期提醒 / 欠费停机时给下游代理商的 OEM 回调。会员等级校准、返佣结算在
// membership_job.go / referral_job.go。社区版构建里换成 commercial_community.go：
// 这些任务的 run 为 nil，RegisterJobs 跳过不注册。

import (
	"context"
	"time"

	"Printf/backend_template/biz/service/health_service"
	"Printf/backend_template/biz/service/insight_service"
	"Printf/backend_template/biz/service/oem_webhook"
	"Printf/backend_template/biz/service/reseller_settle"
	"Printf/backend_template/internal/config"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// runInsightAnalyze 每日分析利用率趋势，生成优化建议。
func runInsightAnalyze(ctx context.Context, _ *config.BillingConfig) {
	insight_service.Analyze(ctx)
}

// runHealthScore 每日计算客户健康分与流失风险。
func runHealthScore(ctx context.Context, cfg *config.BillingConfig) {
	health_service.Compute(ctx)
	// 汇总提醒运营（发平台自身邮箱，不发给客户）
	health_service.NotifyHighRisk(ctx, cfg.AlertEmail)
}

// runOemWebhookDispatch 投递开放 API 的待发回调（含失败重试）。
func runOemWebhookDispatch(ctx context.Context, _ *config.BillingConfig) {
	sent, failed := oem_webhook.DispatchPending(ctx)
	if sent > 0 || failed > 0 {
		hlog.CtxInfof(ctx, "oem_webhook_dispatch: 成功 %d 失败 %d", sent, failed)
	}
}

// runResellerStatement 为上月生成授信代理商的对账单。
func runResellerStatement(ctx context.Context, _ *config.BillingConfig) {
	n, err := reseller_settle.GenerateForPeriod(ctx, time.Now())
	if err != nil {
		hlog.CtxErrorf(ctx, "reseller_statement: 生成失败: %v", err)
		return
	}
	if n > 0 {
		hlog.CtxInfof(ctx, "reseller_statement: 已生成 %d 张对账单", n)
	}
}

// oemInstanceExpiring 即将到期：通知下游代理商（只写投递队列，见 oem_webhook.Emit）。
func oemInstanceExpiring(ctx context.Context, tenantID, siID int64, name string, expiresAt time.Time, days int) {
	oem_webhook.Emit(ctx, tenantID, oem_webhook.EventInstanceExpiring, map[string]any{
		"event":       oem_webhook.EventInstanceExpiring,
		"instance_id": siID,
		"name":        name,
		"expires_at":  expiresAt.Format(time.RFC3339),
		"days_left":   days,
		"occurred_at": time.Now().Format(time.RFC3339),
	})
}

// oemInstanceSuspended 欠费停机：下游代理商必须知道自己进的货被停了——他那边的客户还在用。
func oemInstanceSuspended(ctx context.Context, tenantID, siID, productID int64) {
	oem_webhook.Emit(ctx, tenantID, oem_webhook.EventInstanceSuspended, map[string]any{
		"event":       oem_webhook.EventInstanceSuspended,
		"instance_id": siID,
		"product_id":  productID,
		"reason":      "overdue",
		"occurred_at": time.Now().Format(time.RFC3339),
	})
}
