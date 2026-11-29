package notification_config_service

import (
	"Printf/backend_template/biz/model/hertz/notification_config"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationConfigService) DeleteNotificationConfig(ctx context.Context, c *app.RequestContext, req *notification_config.DeleteNotificationConfigReq) (*notification_config.CommonResp, int) {
	var resp notification_config.CommonResp

	ok := s.notification_configRepo.Delete(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete NotificationConfig failed, id=%v", req.Id)
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
