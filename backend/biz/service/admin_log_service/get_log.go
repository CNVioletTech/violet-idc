package admin_log_service

import (
	"Printf/backend_template/biz/model/hertz/admin_log"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AdminLogService) GetLog(ctx context.Context, c *app.RequestContext, req *admin_log.GetLogReq) (*admin_log.LogInfo, int) {
	result := s.logRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "Log not found, id=%v", req.Id)
		return nil, code.NotFound
	}

	// 不能用 utils.Copy，会 panic —— 原因见 mapper.go 的 toLogInfo
	return toLogInfo(result), code.Success
}
