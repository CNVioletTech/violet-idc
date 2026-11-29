package notification_config_service

import (
	"Printf/backend_template/biz/model/hertz/notification_config"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *NotificationConfigService) ListNotificationConfig(ctx context.Context, c *app.RequestContext, req *notification_config.ListNotificationConfigReq) (*notification_config.ListNotificationConfigResp, int) {
	var resp notification_config.ListNotificationConfigResp

	repoReq := utils.Copy[repo.NotificationConfigFindListReq](req)

	result := s.notification_configRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*notification_config.NotificationConfigInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[notification_config.NotificationConfigInfo](result.List)
	// 与 Get 同一条理由：列表接口一次就能把**所有**渠道的凭据带出去，
	// 泄露面比详情页还大。见 metadata_mask.go。
	for _, item := range resp.List {
		if item == nil || item.Metadata == nil {
			continue
		}
		masked := maskMetadata(*item.Metadata)
		item.Metadata = &masked
	}
	resp.Count = result.Count
	return &resp, code.Success
}
