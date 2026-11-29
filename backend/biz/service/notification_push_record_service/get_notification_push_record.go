package notification_push_record_service

import (
	"Printf/backend_template/biz/model/hertz/notification_push_record"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationPushRecordService) GetNotificationPushRecord(ctx context.Context, c *app.RequestContext, req *notification_push_record.GetNotificationPushRecordReq) (*notification_push_record.NotificationPushRecordInfo, int) {
	result := s.notification_push_recordRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "NotificationPushRecord not found, id=%v", req.Id)
		return nil, code.NotFound
	}

	return utils.Copy[notification_push_record.NotificationPushRecordInfo](result), code.Success
}
