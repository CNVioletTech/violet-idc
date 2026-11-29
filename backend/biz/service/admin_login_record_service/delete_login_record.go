package admin_login_record_service

import (
	"Printf/backend_template/biz/model/hertz/admin_login_record"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminLoginRecordService) DeleteLoginRecord(ctx context.Context, c *app.RequestContext, req *admin_login_record.DeleteLoginRecordReq) (*admin_login_record.CommonResp, int) {
	var resp admin_login_record.CommonResp

	ok := s.login_recordRepo.Delete(ctx, req.Id)
	if !ok {
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
