package asset_service

import (
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AssetService) AdminListAssetTransaction(ctx context.Context, c *app.RequestContext, req *asset.AdminListAssetTransactionReq) (*asset.AdminListAssetTransactionResp, int) {
	var resp asset.AdminListAssetTransactionResp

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
		fillAssetTransactionTenant(resp.List, s.assetRepo.GetAccountByID(ctx, req.Id))
	}
	resp.Count = result.Count
	return &resp, code.AssetSuccess
}
