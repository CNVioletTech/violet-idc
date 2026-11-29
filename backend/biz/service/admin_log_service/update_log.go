package admin_log_service

import (
	"Printf/backend_template/biz/model/hertz/admin_log"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminLogService) UpdateLog(ctx context.Context, c *app.RequestContext, req *admin_log.UpdateLogReq) (*admin_log.CommonResp, int) {
	var resp admin_log.CommonResp

	existing := s.logRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "Log not found for update, id=%v", req.Id)
		return &resp, code.NotFound
	}

	utils.CopyInto(existing, req)

	ok := s.logRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update Log failed, id=%v", req.Id)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
