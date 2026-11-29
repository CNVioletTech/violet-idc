package service_instance_service

import (
	"Printf/backend_template/biz/model/entity"
	"context"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ApplyPendingSpecs 把降配暂存的 extra.pending_specs / pending_price 切换为
// 实例当前规格与现价，并清掉暂存 key。在周期滚动点调用：
//   - billing_cycle_check 自动续费成功后（新周期开始）
//   - provisionRenew 手动续费成功后
//
// SQL 是原子且幂等的：WHERE 限定 pending_specs 存在，重复调用/并发调用只有
// 一次会真正切换。切换成功后把新规格同步到远端（ChangePlan，尽力而为）。
// 返回是否发生了切换。
// specs 用 jsonb 合并而不是整列替换：pending_specs 存的是**本次变更的那几个
// spec_code**（DowngradeServiceInstance 写进去时就是那样），整列替换会连带抹掉
// 服务端自己写在 specs 里的配额/接入类键（ip_limit 等）——与 C-02 里
// UpgradeServiceInstance 的口径保持一致，两条变配路径不能一个合并一个覆盖。
func ApplyPendingSpecs(ctx context.Context, siID int64) bool {
	var specsRaw []byte
	err := globals.DB.Pool.QueryRow(ctx, `
		UPDATE service_instances
		SET specs = COALESCE(specs, '{}'::jsonb) || (extra->'pending_specs'),
		    current_price = CASE
		        WHEN COALESCE(extra->>'pending_price', '') <> ''
		        THEN (extra->>'pending_price')::numeric
		        ELSE current_price
		    END,
		    extra = extra - 'pending_specs' - 'pending_price' - 'pending_since',
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL
		  AND extra ? 'pending_specs'
		RETURNING specs`, siID).Scan(&specsRaw)
	if err != nil {
		// 无 pending（常态）或行不存在：都不是错误
		return false
	}
	hlog.CtxInfof(ctx, "pending specs applied for instance %d", siID)

	// 远端同步变配：降配生效了上游没降，等于我们照旧按高配付上游的钱——失败落任务重试 + 告警
	var specs map[string]any
	if err := sonic.Unmarshal(specsRaw, &specs); err == nil && len(specs) > 0 {
		if si := repo.NewServiceInstanceRepo().FindByID(ctx, siID); si != nil {
			syncRemoteOrRetry(ctx, si, VerbChangePlan, entity.TaskVerbChangePlan, "", specs, 0, map[string]any{"specs": specs})
		}
	}
	return true
}

// PendingPrice 读取实例暂存的下周期价（无 pending 或价格不变时返回空串）。
// billing_cycle_check 在自动续费扣款前用它决定扣多少。
func PendingPrice(ctx context.Context, siID int64) string {
	var p string
	_ = globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(extra->>'pending_price', '')
		FROM service_instances
		WHERE id = $1 AND deleted_at IS NULL AND extra ? 'pending_specs'`, siID).Scan(&p)
	return p
}
