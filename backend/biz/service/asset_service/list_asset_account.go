package asset_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AssetService) ListAssetAccount(ctx context.Context, c *app.RequestContext, req *asset.ListAssetAccountReq) (*asset.ListAssetAccountResp, int) {
	var resp asset.ListAssetAccountResp

	repoReq := &repo.ListAssetAccountReq{
		AccountType: req.AccountType,
		Page:        1,
		Limit:       100,
	}

	// 租户隔离：无身份直接拒绝，避免未认证请求拿到全部租户数据
	tid, ok := middleware.MustTenantID(c)
	if !ok {
		return &resp, code.AssetTenantMissing
	}
	repoReq.TenantId = &tid

	result := s.assetRepo.ListAssetAccount(ctx, repoReq)
	if result == nil {
		resp.List = []*asset.AssetAccountInfo{}
		resp.Count = 0
		return &resp, code.AssetSuccess
	}

	resp.List = utils.ArrCopyPtr[asset.AssetAccountInfo](result.List)
	fillAssetAccountInfos(resp.List, result.List)
	enrichAssetAccountIdentities(ctx, resp.List)
	resp.Count = result.Count
	return &resp, code.AssetSuccess
}
