package admin_message_service

import (
	"Printf/backend_template/biz/model/hertz/admin_message"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMessageService) ListMessage(ctx context.Context, c *app.RequestContext, req *admin_message.ListMessageReq) (*admin_message.ListMessageResp, int) {
	var resp admin_message.ListMessageResp

	repoReq := utils.Copy[repo.MessageFindListReq](req)

	result := s.messageRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*admin_message.MessageInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[admin_message.MessageInfo](result.List)
	resp.Count = result.Count
	return &resp, code.Success
}
