package admin_log_service

import (
	"Printf/backend_template/biz/model/hertz/admin_log"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminLogService) ListLog(ctx context.Context, c *app.RequestContext, req *admin_log.ListLogReq) (*admin_log.ListLogResp, int) {
	var resp admin_log.ListLogResp

	repoReq := utils.Copy[repo.LogFindListReq](req)

	result := s.logRepo.FindList(ctx, repoReq)
	if result == nil {
		return &resp, code.Success
	}

	// 不能用 utils.ArrCopyPtr，会 panic —— 原因见 mapper.go 的 toLogInfo
	resp.List = toLogInfos(result.List)
	resp.Count = result.Count
	return &resp, code.Success
}
