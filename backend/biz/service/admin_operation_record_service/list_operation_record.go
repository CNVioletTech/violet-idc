package admin_operation_record_service

import (
	"Printf/backend_template/biz/model/hertz/admin_operation_record"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminOperationRecordService) ListOperationRecord(ctx context.Context, c *app.RequestContext, req *admin_operation_record.ListOperationRecordReq) (*admin_operation_record.ListOperationRecordResp, int) {
	var resp admin_operation_record.ListOperationRecordResp

	repoReq := utils.Copy[repo.OperationRecordFindListReq](req)

	result := s.operation_recordRepo.FindForAdmin(ctx, repoReq)
	if result == nil {
		resp.List = []*admin_operation_record.OperationRecordInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	for i := range result.List {
		maskStoredRecord(&result.List[i])
	}
	resp.List = utils.ArrCopyPtr[admin_operation_record.OperationRecordInfo](result.List)
	fillOperationRecordTimesList(resp.List, result.List)
	enrichOperationRecordOperators(ctx, resp.List)
	resp.Count = result.Count
	return &resp, code.Success
}
