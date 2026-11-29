package notification_template_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/notification_template"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationTemplateService) CreateNotificationTemplate(ctx context.Context, c *app.RequestContext, req *notification_template.CreateNotificationTemplateReq) (*notification_template.CommonResp, int) {
	var resp notification_template.CommonResp

	entityData := utils.Copy[entity.NotificationTemplate](req)

	ok := s.notification_templateRepo.Create(ctx, entityData)
	if !ok {
		hlog.CtxErrorf(ctx, "create NotificationTemplate failed")
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}
