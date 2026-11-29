package admin_message_service

import (
	"Printf/backend_template/biz/model/hertz/admin_message"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMessageService) DeleteMessage(ctx context.Context, c *app.RequestContext, req *admin_message.DeleteMessageReq) (*admin_message.CommonResp, int) {
	var resp admin_message.CommonResp

	// Delete entity by ID
	ok := s.messageRepo.Delete(ctx, req.Id)
	if !ok {
		return nil, code.DeleteFailed
	}

	return &resp, code.Success
}
