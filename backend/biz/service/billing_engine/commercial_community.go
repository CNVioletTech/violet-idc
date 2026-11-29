package billing_engine

// 社区版：没有会员、推广返佣、资源洞察、客户健康分、OEM 回调、代理商对账单（商业版见 commercial_pro.go）。
// 任务函数是 nil，RegisterJobs 跳过；到期提醒 / 欠费停机照常，只是不给下游发 OEM 回调。

import (
	"context"
	"time"

	"Printf/backend_template/internal/config"
)

type jobFunc = func(ctx context.Context, cfg *config.BillingConfig)

var (
	runMembershipRecalibrate jobFunc
	runReferralSettlement    jobFunc
	runInsightAnalyze        jobFunc
	runHealthScore           jobFunc
	runOemWebhookDispatch    jobFunc
	runResellerStatement     jobFunc
)

func oemInstanceExpiring(context.Context, int64, int64, string, time.Time, int) {}

func oemInstanceSuspended(context.Context, int64, int64, int64) {}
