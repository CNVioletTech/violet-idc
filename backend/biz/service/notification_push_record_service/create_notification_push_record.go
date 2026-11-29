package notification_push_record_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/notification_push_record"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationPushRecordService) CreateNotificationPushRecord(ctx context.Context, c *app.RequestContext, req *notification_push_record.CreateNotificationPushRecordReq) (*notification_push_record.CommonResp, int) {
	var resp notification_push_record.CommonResp

	entityData := utils.Copy[entity.NotificationPushRecord](req)

	ok := s.notification_push_recordRepo.Create(ctx, entityData)
	if !ok {
		hlog.CtxErrorf(ctx, "create NotificationPushRecord failed")
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}
