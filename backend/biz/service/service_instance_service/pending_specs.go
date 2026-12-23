package service_instance_service

import (
	"context"
	"errors"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// ApplyPendingSpecs 把降配暂存的 extra.pending_specs / pending_price 切换为实例当前规格与现价，清掉暂存 key，
// 再把新规格同步到远端（ChangePlan，失败落任务重试 + 告警）。在周期滚动点调用：
//   - billing_cycle_check 自动续费成功后（新周期开始）、提前续费时暂缓的降配到了原到期日
//   - provisionRenew 手动续费成功后
//
// 返回是否发生了切换。
func ApplyPendingSpecs(ctx context.Context, siID int64) bool {
	specs, ok := applyPendingLocal(ctx, siID)
	if ok {
		syncPendingApplied(ctx, siID, specs)
	}
	return ok
}

// applyPendingLocal 只改本地。SQL 是原子且幂等的：WHERE 限定 pending_specs 存在，重复调用/并发调用只有一次会真正切换。
//
// specs 用 jsonb 合并而不是整列替换：pending_specs 存的是**本次变更的那几个
// spec_code**（DowngradeServiceInstance 写进去时就是那样），整列替换会连带抹掉
// 服务端自己写在 specs 里的配额/接入类键（ip_limit 等）——与 C-02 里
// UpgradeServiceInstance 的口径保持一致，两条变配路径不能一个合并一个覆盖。
// 降配以后不再生效的规格（pending_drop）没算进新价，一起去掉。
func applyPendingLocal(ctx context.Context, siID int64) (specs map[string]any, applied bool) {
	var raw []byte
	err := globals.DB.Pool.QueryRow(ctx, `
		UPDATE service_instances
		SET specs = (COALESCE(specs, '{}'::jsonb) || (extra->'pending_specs'))
		            - ARRAY(SELECT jsonb_array_elements_text(COALESCE(extra->'pending_drop', '[]'::jsonb))),
		    current_price = CASE
		        WHEN COALESCE(extra->>'pending_price', '') <> ''
		        THEN (extra->>'pending_price')::numeric
		        ELSE current_price
		    END,
		    extra = extra - 'pending_specs' - 'pending_price' - 'pending_since' - 'pending_drop' - 'pending_currency',
		    updated_at = NOW()
		WHERE id = $1 AND deleted_at IS NULL
		  AND extra ? 'pending_specs'
		RETURNING specs`, siID).Scan(&raw)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) { // 没有约降配是常态
			hlog.CtxErrorf(ctx, "pending specs: apply for instance %d: %v", siID, err)
		}
		return nil, false
	}
	hlog.CtxInfof(ctx, "pending specs applied for instance %d", siID)
	_ = sonic.Unmarshal(raw, &specs)
	return specs, true
}

// syncPendingApplied 远端同步变配：降配生效了上游没降，等于我们照旧按高配付上游的钱——失败落任务重试 + 告警。
func syncPendingApplied(ctx context.Context, siID int64, specs map[string]any) {
	if len(specs) == 0 {
		return
	}
	if si := repo.NewServiceInstanceRepo().FindByID(ctx, siID); si != nil {
		SyncRemote(ctx, si, SyncRequest{Verb: VerbChangePlan, Trigger: TriggerDowngrade, Specs: specs})
	}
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
