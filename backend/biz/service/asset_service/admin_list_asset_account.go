package asset_service

import (
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AssetService) AdminListAssetAccount(ctx context.Context, c *app.RequestContext, req *asset.AdminListAssetAccountReq) (*asset.AdminListAssetAccountResp, int) {
	var resp asset.AdminListAssetAccountResp

	repoReq := &repo.ListAssetAccountReq{
		TenantId:    &req.TenantId,
		AccountType: req.AccountType,
		Status:      req.Status,
		Page:        1,
		Limit:       100,
	}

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
