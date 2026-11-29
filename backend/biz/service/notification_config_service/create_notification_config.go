package notification_config_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/notification_config"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationConfigService) CreateNotificationConfig(ctx context.Context, c *app.RequestContext, req *notification_config.CreateNotificationConfigReq) (*notification_config.CommonResp, int) {
	var resp notification_config.CommonResp

	entityData := utils.Copy[entity.NotificationConfig](req)

	ok := s.notification_configRepo.Create(ctx, entityData)
	if !ok {
		hlog.CtxErrorf(ctx, "create NotificationConfig failed")
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}
