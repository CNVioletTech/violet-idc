package admin_operation_record_service

import (
	"Printf/backend_template/biz/model/hertz/admin_operation_record"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminOperationRecordService) GetOperationRecord(ctx context.Context, c *app.RequestContext, req *admin_operation_record.GetOperationRecordReq) (*admin_operation_record.OperationRecordInfo, int) {
	result := s.operation_recordRepo.FindByID(ctx, req.Id)
	if result == nil {
		return nil, code.RecordNotFound
	}

	maskStoredRecord(result)
	info := utils.Copy[admin_operation_record.OperationRecordInfo](result)
	fillOperationRecordTimes(info, result)
	enrichOperationRecordOperators(ctx, []*admin_operation_record.OperationRecordInfo{info})
	return info, code.Success
}
