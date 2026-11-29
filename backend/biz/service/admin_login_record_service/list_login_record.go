package admin_login_record_service

import (
	"Printf/backend_template/biz/model/hertz/admin_login_record"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminLoginRecordService) ListLoginRecord(ctx context.Context, c *app.RequestContext, req *admin_login_record.ListLoginRecordReq) (*admin_login_record.ListLoginRecordResp, int) {
	var resp admin_login_record.ListLoginRecordResp

	repoReq := utils.Copy[repo.LoginRecordFindListReq](req)
	// 接口字段叫 userId，仓储字段叫 AdminId，名字对不上所以泛型拷贝会漏掉它。
	// 不显式补这一句的话，按管理员筛选会被静默忽略，返回全量数据。
	repoReq.AdminId = req.UserId

	result := s.login_recordRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*admin_login_record.LoginRecordInfo{}
		return &resp, code.Success
	}

	resp.List = make([]*admin_login_record.LoginRecordInfo, len(result.List))
	for i := range result.List {
		resp.List[i] = toLoginRecordInfo(&result.List[i])
	}
	resp.Count = result.Count
	return &resp, code.Success
}
