package notification_config_service

import (
	"Printf/backend_template/biz/model/hertz/notification_config"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationConfigService) GetNotificationConfig(ctx context.Context, c *app.RequestContext, req *notification_config.GetNotificationConfigReq) (*notification_config.NotificationConfigInfo, int) {
	result := s.notification_configRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "NotificationConfig not found, id=%v", req.Id)
		return nil, code.NotFound
	}

	info := utils.Copy[notification_config.NotificationConfigInfo](result)
	// metadata 里放的是各通知渠道的凭据（SMTP 口令、短信 AK/SK、机器人 webhook）。
	// 明文回显等于把它们摊在一个管理端 GET 响应里：只读管理员、浏览器缓存、
	// 前端日志、一次截图都能把通道拿走。与插件配置同口径掩成 ******，
	// 保存时由 Update 按占位符还原（见 metadata_mask.go）。
	if info != nil && info.Metadata != nil {
		masked := maskMetadata(*info.Metadata)
		info.Metadata = &masked
	}
	return info, code.Success
}
