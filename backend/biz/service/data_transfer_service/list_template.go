package data_transfer_service

import (
	"Printf/backend_template/biz/model/hertz/data_transfer"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *DataTransferService) ListTemplate(ctx context.Context, c *app.RequestContext, req *data_transfer.ListTemplateReq) (*data_transfer.ListTemplateResp, int) {
	var resp data_transfer.ListTemplateResp
	repoReq := utils.Copy[repo.ListTemplateReq](req)
	result := s.templateRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*data_transfer.TemplateInfo{}
		resp.Count = 0
		return &resp, code.Success
	}
	resp.List = utils.ArrCopyPtr[data_transfer.TemplateInfo](result.List)
	resp.Count = result.Count
	return &resp, code.Success
}
