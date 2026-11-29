package admin_login_record_service

import (
	"Printf/backend_template/biz/model/hertz/admin_login_record"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminLoginRecordService) GetLoginRecord(ctx context.Context, c *app.RequestContext, req *admin_login_record.GetLoginRecordReq) (*admin_login_record.LoginRecordInfo, int) {
	result := s.login_recordRepo.FindByID(ctx, req.Id)
	if result == nil {
		return nil, code.NotFound
	}

	return toLoginRecordInfo(result), code.Success
}
