package notification_template_service

import (
	"Printf/backend_template/biz/model/hertz/notification_template"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationTemplateService) DeleteNotificationTemplate(ctx context.Context, c *app.RequestContext, req *notification_template.DeleteNotificationTemplateReq) (*notification_template.CommonResp, int) {
	var resp notification_template.CommonResp

	ok := s.notification_templateRepo.Delete(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete NotificationTemplate failed, id=%v", req.Id)
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
