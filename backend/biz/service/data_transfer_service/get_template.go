package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *DataTransferService) GetTemplate(ctx context.Context, c *app.RequestContext, req *data_transfer.GetTemplateReq) (*data_transfer.TemplateInfo, int) {
	result := s.templateRepo.FindByID(ctx, req.Id)
	if result == nil {
		return nil, code.NotFound
	}
	return utils.Copy[data_transfer.TemplateInfo](result), code.Success
}
