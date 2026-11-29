package notification_push_record_service

import (
	"Printf/backend_template/biz/model/hertz/notification_push_record"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationPushRecordService) DeleteNotificationPushRecord(ctx context.Context, c *app.RequestContext, req *notification_push_record.DeleteNotificationPushRecordReq) (*notification_push_record.CommonResp, int) {
	var resp notification_push_record.CommonResp

	ok := s.notification_push_recordRepo.Delete(ctx, req.Id)
	if !ok {
		hlog.CtxErrorf(ctx, "delete NotificationPushRecord failed, id=%v", req.Id)
		return &resp, code.DeleteFailed
	}

	return &resp, code.Success
}
