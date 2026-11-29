package notification_config_service

import (
	"Printf/backend_template/biz/model/hertz/notification_config"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationConfigService) UpdateNotificationConfig(ctx context.Context, c *app.RequestContext, req *notification_config.UpdateNotificationConfigReq) (*notification_config.CommonResp, int) {
	var resp notification_config.CommonResp

	existing := s.notification_configRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "NotificationConfig not found for update, id=%v", req.Id)
		return &resp, code.NotFound
	}

	// 前端拿到的是掩过码的 metadata（见 Get/List），原样回传时密钥字段是 ******。
	// 不还原就会把字面量 "******" 当成真密钥存进去 —— 管理员只改了个发件人昵称，
	// 通道就此失效，而页面上看起来毫无异常（依旧显示 ******）。
	if req.Metadata != nil {
		restored := restoreMaskedMetadata(*req.Metadata, metadataToJSON(existing.Metadata))
		req.Metadata = &restored
	}

	utils.CopyInto(existing, req)

	ok := s.notification_configRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update NotificationConfig failed, id=%v", req.Id)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
