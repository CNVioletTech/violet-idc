package notification_template_service

import (
	"Printf/backend_template/biz/model/hertz/notification_template"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationTemplateService) GetNotificationTemplate(ctx context.Context, c *app.RequestContext, req *notification_template.GetNotificationTemplateReq) (*notification_template.NotificationTemplateInfo, int) {
	result := s.notification_templateRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "NotificationTemplate not found, id=%v", req.Id)
		return nil, code.NotFound
	}

	return utils.Copy[notification_template.NotificationTemplateInfo](result), code.Success
}
