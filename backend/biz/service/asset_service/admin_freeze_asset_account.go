package asset_service

import (
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AssetService) AdminFreezeAssetAccount(ctx context.Context, c *app.RequestContext, req *asset.AdminFreezeAssetAccountReq) (*asset.CommonResp, int) {
	var resp asset.CommonResp

	if req.Id <= 0 {
		return &resp, code.AssetAccountNotFound
	}

	existing := s.assetRepo.GetAccountByID(ctx, req.Id)
	if existing == nil {
		return &resp, code.AssetAccountNotFound
	}
	if existing.Status == repo.AssetAccountStatusClosed {
		return &resp, code.AccountClosed
	}
	// 已冻结则幂等
	if existing.Status == repo.AssetAccountStatusFrozen {
		return &resp, code.AssetSuccess
	}

	if ok := s.assetRepo.AdminFreezeAssetAccount(ctx, req.Id); !ok {
		hlog.CtxErrorf(ctx, "freeze account %d failed", req.Id)
		return &resp, code.FreezeFailed
	}
	return &resp, code.AssetSuccess
}
