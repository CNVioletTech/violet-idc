package notification_config_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *NotificationConfigService
	once sync.Once
)

type NotificationConfigService struct {
	notification_configRepo repo.NotificationConfigRepo
}

func New(notificationConfigRepo repo.NotificationConfigRepo) *NotificationConfigService {
	if notificationConfigRepo == nil {
		notificationConfigRepo = repo.NewNotificationConfigRepo()
	}
	return &NotificationConfigService{
		notification_configRepo: notificationConfigRepo,
	}
}

func SetDefault(service *NotificationConfigService) {
	svc = service
}

func Get() *NotificationConfigService {
	if svc != nil {
		return svc
	}
	once.Do(func() {
		svc = New(repo.NewNotificationConfigRepo())
	})
	return svc
}
