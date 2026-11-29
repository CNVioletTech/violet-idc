package notification_template_service

import (
	"Printf/backend_template/biz/model/hertz/notification_template"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *NotificationTemplateService) ListNotificationTemplate(ctx context.Context, c *app.RequestContext, req *notification_template.ListNotificationTemplateReq) (*notification_template.ListNotificationTemplateResp, int) {
	var resp notification_template.ListNotificationTemplateResp

	repoReq := utils.Copy[repo.NotificationTemplateFindListReq](req)

	result := s.notification_templateRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*notification_template.NotificationTemplateInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[notification_template.NotificationTemplateInfo](result.List)
	resp.Count = result.Count
	return &resp, code.Success
}
