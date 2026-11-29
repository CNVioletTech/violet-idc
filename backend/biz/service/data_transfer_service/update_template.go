package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *DataTransferService) UpdateTemplate(ctx context.Context, c *app.RequestContext, req *data_transfer.UpdateTemplateReq) (*data_transfer.CommonResp, int) {
	existing := s.templateRepo.FindByID(ctx, req.Id)
	if existing == nil {
		return &data_transfer.CommonResp{}, code.NotFound
	}
	// 与 CreateTemplate 同一套硬约束：改表名 / 改列同样要过白名单，
	// 否则"建个合法模板再改成 admins"就能绕过创建时的校验。
	if req.TableName != nil && !isAllowedTransferTable(*req.TableName) {
		return &data_transfer.CommonResp{}, code.InvalidRequest
	}
	if req.Columns != nil && !validateTemplateColumns(*req.Columns) {
		return &data_transfer.CommonResp{}, code.InvalidRequest
	}
	utils.CopyInto(existing, req)
	ok := s.templateRepo.Update(ctx, existing)
	if !ok {
		return &data_transfer.CommonResp{}, code.UpdateFailed
	}
	return &data_transfer.CommonResp{}, code.Success
}
