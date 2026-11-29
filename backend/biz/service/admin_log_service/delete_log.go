package admin_log_service

import (
	"Printf/backend_template/biz/model/hertz/admin_log"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminLogService) DeleteLog(ctx context.Context, c *app.RequestContext, req *admin_log.DeleteLogReq) (*admin_log.CommonResp, int) {
	var resp admin_log.CommonResp

	ok := s.logRepo.Delete(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete Log failed, id=%v", req.Id)
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
