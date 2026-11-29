package admin_operation_record_service

import (
	"Printf/backend_template/biz/model/hertz/admin_operation_record"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminOperationRecordService) DeleteOperationRecord(ctx context.Context, c *app.RequestContext, req *admin_operation_record.DeleteOperationRecordReq) (*admin_operation_record.CommonResp, int) {
	var resp admin_operation_record.CommonResp

	ok := s.operation_recordRepo.Delete(ctx, req.Id)
	if !ok {
		return nil, code.DeleteFailed
	}

	return &resp, code.Success
}
