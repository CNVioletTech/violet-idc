package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *DataTransferService) DeleteTemplate(ctx context.Context, c *app.RequestContext, req *data_transfer.DeleteTemplateReq) (*data_transfer.CommonResp, int) {
	ok := s.templateRepo.Delete(ctx, req.Id)
	if !ok {
		return &data_transfer.CommonResp{}, code.DeleteFailed
	}
	return &data_transfer.CommonResp{}, code.Success
}
