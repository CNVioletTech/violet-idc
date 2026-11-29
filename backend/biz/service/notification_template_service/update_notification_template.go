package notification_template_service

import (
	"Printf/backend_template/biz/model/hertz/notification_template"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationTemplateService) UpdateNotificationTemplate(ctx context.Context, c *app.RequestContext, req *notification_template.UpdateNotificationTemplateReq) (*notification_template.CommonResp, int) {
	var resp notification_template.CommonResp

	existing := s.notification_templateRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "NotificationTemplate not found for update, id=%v", req.Id)
		return &resp, code.NotFound
	}

	utils.CopyInto(existing, req)

	ok := s.notification_templateRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update NotificationTemplate failed, id=%v", req.Id)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
