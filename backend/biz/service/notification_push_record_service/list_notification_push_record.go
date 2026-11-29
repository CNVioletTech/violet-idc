package notification_push_record_service

import (
	"Printf/backend_template/biz/model/hertz/notification_push_record"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *NotificationPushRecordService) ListNotificationPushRecord(ctx context.Context, c *app.RequestContext, req *notification_push_record.ListNotificationPushRecordReq) (*notification_push_record.ListNotificationPushRecordResp, int) {
	var resp notification_push_record.ListNotificationPushRecordResp

	repoReq := utils.Copy[repo.NotificationPushRecordFindListReq](req)

	result := s.notification_push_recordRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*notification_push_record.NotificationPushRecordInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[notification_push_record.NotificationPushRecordInfo](result.List)
	resp.Count = result.Count
	return &resp, code.Success
}
