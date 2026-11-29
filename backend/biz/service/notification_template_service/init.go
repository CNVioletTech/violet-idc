package notification_template_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *NotificationTemplateService
	once sync.Once
)

type NotificationTemplateService struct {
	notification_templateRepo repo.NotificationTemplateRepo
}

func New(notificationTemplateRepo repo.NotificationTemplateRepo) *NotificationTemplateService {
	if notificationTemplateRepo == nil {
		notificationTemplateRepo = repo.NewNotificationTemplateRepo()
	}
	return &NotificationTemplateService{
		notification_templateRepo: notificationTemplateRepo,
	}
}

func SetDefault(service *NotificationTemplateService) {
	svc = service
}

func Get() *NotificationTemplateService {
	if svc != nil {
		return svc
	}
	once.Do(func() {
		svc = New(repo.NewNotificationTemplateRepo())
	})
	return svc
}
