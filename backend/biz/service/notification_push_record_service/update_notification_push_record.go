package notification_push_record_service

import (
	"Printf/backend_template/biz/model/hertz/notification_push_record"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *NotificationPushRecordService) UpdateNotificationPushRecord(ctx context.Context, c *app.RequestContext, req *notification_push_record.UpdateNotificationPushRecordReq) (*notification_push_record.CommonResp, int) {
	var resp notification_push_record.CommonResp

	existing := s.notification_push_recordRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "NotificationPushRecord not found for update, id=%v", req.Id)
		return &resp, code.NotFound
	}

	utils.CopyInto(existing, req)

	ok := s.notification_push_recordRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update NotificationPushRecord failed, id=%v", req.Id)
		return &resp, code.UpdateFailed
	}

	return &resp, code.Success
}
