package admin_message_service

import (
	"Printf/backend_template/biz/model/hertz/admin_message"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminMessageService) GetMessage(ctx context.Context, c *app.RequestContext, req *admin_message.GetMessageReq) (*admin_message.MessageInfo, int) {
	// Find entity by ID
	result := s.messageRepo.FindByID(ctx, req.Id)
	if result == nil {
		return nil, code.RecordNotFound
	}

	// Convert entity to response
	return utils.Copy[admin_message.MessageInfo](result), code.Success
}
