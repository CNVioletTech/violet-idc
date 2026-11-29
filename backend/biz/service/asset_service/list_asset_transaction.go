package asset_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AssetService) ListAssetTransaction(ctx context.Context, c *app.RequestContext, req *asset.ListAssetTransactionReq) (*asset.ListAssetTransactionResp, int) {
	var resp asset.ListAssetTransactionResp

	// 路径上的 :id 是资产账户 ID，不是身份：只按它过滤等于让任何登录客户
	// 把账户 ID 从 1 数上去，就能读到别人租户的每一笔资金流水（金额/余额/关联订单）。
	// 归属一律以上下文租户为准，账户不属于本租户时按"不存在"返回，不泄露它是否存在
	tenantID, ok := middleware.MustTenantID(c)
	if !ok {
		return &resp, code.AssetAccountNotFound
	}
	var ownerTenant int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT tenant_id FROM asset_accounts WHERE id = $1`, req.Id).Scan(&ownerTenant); err != nil {
		return &resp, code.AssetAccountNotFound
	}
	if ownerTenant != tenantID {
		hlog.CtxWarnf(ctx, "ListAssetTransaction: 账户 %d 属于租户 %d，当前租户 %d，拒绝",
			req.Id, ownerTenant, tenantID)
		return &resp, code.AssetAccountNotFound
	}

	page := req.Page
	if page <= 0 {
		page = 1
	}
	limit := req.Limit
	if limit <= 0 {
		limit = 20
	}

	repoReq := &repo.ListAssetTransactionReq{
		Id:              req.Id,
		TransactionType: req.TransactionType,
		Page:            page,
		Limit:           limit,
	}
	if req.StartTime != nil {
		repoReq.StartTime = *req.StartTime
	}
	if req.EndTime != nil {
		repoReq.EndTime = *req.EndTime
	}

	result := s.assetRepo.ListAssetTransaction(ctx, repoReq)
	if result == nil {
		resp.List = []*asset.AssetTransactionInfo{}
		resp.Count = 0
		return &resp, code.AssetSuccess
	}

	resp.List = utils.ArrCopyPtr[asset.AssetTransactionInfo](result.List)
	fillAssetTransactionInfos(resp.List, result.List)
	// 空页不必为了补 tenant_id 去查一次账户
	if len(resp.List) > 0 {
		fillAssetTransactionTenant(resp.List, s.assetRepo.GetAccountByID(ctx, repoReq.Id))
	}
	resp.Count = result.Count
	return &resp, code.AssetSuccess
}
