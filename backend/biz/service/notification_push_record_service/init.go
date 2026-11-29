package notification_push_record_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *NotificationPushRecordService
	once sync.Once
)

type NotificationPushRecordService struct {
	notification_push_recordRepo repo.NotificationPushRecordRepo
}

func New(notificationPushRecordRepo repo.NotificationPushRecordRepo) *NotificationPushRecordService {
	if notificationPushRecordRepo == nil {
		notificationPushRecordRepo = repo.NewNotificationPushRecordRepo()
	}
	return &NotificationPushRecordService{
		notification_push_recordRepo: notificationPushRecordRepo,
	}
}

func SetDefault(service *NotificationPushRecordService) {
	svc = service
}

func Get() *NotificationPushRecordService {
	if svc != nil {
		return svc
	}
	once.Do(func() {
		svc = New(repo.NewNotificationPushRecordRepo())
	})
	return svc
}
