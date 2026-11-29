package asset_service

import (
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/money"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AssetService) AdminAdjustAssetAccount(ctx context.Context, c *app.RequestContext, req *asset.AdminAdjustAssetAccountReq) (*asset.CommonResp, int) {
	defer live.Notify(live.ModuleBalance, 0, req.Id)
	var resp asset.CommonResp

	if req.Id <= 0 {
		return &resp, code.AssetAccountNotFound
	}
	// amount != 0
	amt, err := money.ParseStrict(req.Amount)
	if err != nil || amt.IsZero() {
		hlog.CtxWarnf(ctx, "Adjust: invalid amount %q", req.Amount)
		return &resp, code.InvalidAmount
	}
	if req.Reason == "" {
		return &resp, code.InvalidAmount
	}

	// 查询账户存在性 + 状态
	existing := s.assetRepo.GetAccountByID(ctx, req.Id)
	if existing == nil {
		return &resp, code.AssetAccountNotFound
	}
	if existing.Status == repo.AssetAccountStatusFrozen {
		return &resp, code.AccountFrozen
	}
	if existing.Status == repo.AssetAccountStatusClosed {
		return &resp, code.AccountClosed
	}

	// 调账必须能追溯到人：拿不到管理员身份就拒绝，
	// 之前的兜底值 1 会把所有调账都记到 id=1 头上，等于伪造审计记录
	operatorID := utils.CurrentAdminID(c)
	if operatorID <= 0 {
		hlog.CtxWarnf(ctx, "Adjust: missing admin identity, account=%d", req.Id)
		return &resp, code.AssetOperatorMissing
	}

	adjustReq := &repo.AdjustAggregateReq{
		AccountId:  req.Id,
		Amount:     req.Amount,
		OperatorID: operatorID,
		Reason:     req.Reason,
		Remark:     req.Remark,
	}

	if ok := s.assetRepo.AdminAdjustAssetAccount(ctx, adjustReq); !ok {
		hlog.CtxErrorf(ctx, "Adjust: failed for account %d", req.Id)
		// 扣款时余额不足是常见原因
		if amt.IsNegative() {
			return &resp, code.InsufficientBalance
		}
		return &resp, code.AdjustFailed
	}

	return &resp, code.AdjustSuccess
}
