package admin_real_service

import (
	"Printf/backend_template/biz/model/hertz/admin_real"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminRealService) UpdateRealStatus(ctx context.Context, c *app.RequestContext, req *admin_real.UpdateRealStatusReq) (*admin_real.CommonResp, int) {
	var resp admin_real.CommonResp

	existing := s.realRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "Real not found for update, id=%v", req.Id)
		return &resp, code.NotFound
	}

	utils.CopyInto(existing, req)

	ok := s.realRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update Real failed, id=%v", req.Id)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
