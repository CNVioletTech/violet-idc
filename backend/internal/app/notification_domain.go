package app

import (
	"Printf/backend_template/biz/model/repo"
	notificationconfigservice "Printf/backend_template/biz/service/notification_config_service"
	notificationpushrecordservice "Printf/backend_template/biz/service/notification_push_record_service"
	notificationtemplateservice "Printf/backend_template/biz/service/notification_template_service"
)

// NotificationDomain 聚合通知域的可注入依赖，作为后续独立服务拆分的边界。
type NotificationDomain struct {
	ConfigService              *notificationconfigservice.NotificationConfigService
	TemplateService            *notificationtemplateservice.NotificationTemplateService
	PushRecordService          *notificationpushrecordservice.NotificationPushRecordService
	NotificationConfigRepo     repo.NotificationConfigRepo
	NotificationTemplateRepo   repo.NotificationTemplateRepo
	NotificationPushRecordRepo repo.NotificationPushRecordRepo
}

// ConfigureNotificationDomain 基于运行时资源构造通知域，并安装为默认服务实例。
func ConfigureNotificationDomain(runtime *Runtime) *NotificationDomain {
	var dbPoolRepoConfig repo.NotificationConfigRepo
	var dbPoolRepoTemplate repo.NotificationTemplateRepo
	var dbPoolRepoPush repo.NotificationPushRecordRepo
	if runtime != nil && runtime.DB != nil {
		dbPoolRepoConfig = repo.NewNotificationConfigRepoWithPool(runtime.DB.Pool)
		dbPoolRepoTemplate = repo.NewNotificationTemplateRepoWithPool(runtime.DB.Pool)
		dbPoolRepoPush = repo.NewNotificationPushRecordRepoWithPool(runtime.DB.Pool)
	} else {
		dbPoolRepoConfig = repo.NewNotificationConfigRepo()
		dbPoolRepoTemplate = repo.NewNotificationTemplateRepo()
		dbPoolRepoPush = repo.NewNotificationPushRecordRepo()
	}

	domain := &NotificationDomain{
		NotificationConfigRepo:     dbPoolRepoConfig,
		NotificationTemplateRepo:   dbPoolRepoTemplate,
		NotificationPushRecordRepo: dbPoolRepoPush,
		ConfigService:              notificationconfigservice.New(dbPoolRepoConfig),
		TemplateService:            notificationtemplateservice.New(dbPoolRepoTemplate),
		PushRecordService:          notificationpushrecordservice.New(dbPoolRepoPush),
	}

	notificationconfigservice.SetDefault(domain.ConfigService)
	notificationtemplateservice.SetDefault(domain.TemplateService)
	notificationpushrecordservice.SetDefault(domain.PushRecordService)

	return domain
}
