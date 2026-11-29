// NotificationTemplate 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// NotificationTemplateRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type NotificationTemplateRepo interface {
	NotificationTemplateRepoBase // 嵌入 notification_template_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*NotificationTemplateWithRelations, error)
}

// NewNotificationTemplateRepo 返回默认的仓储实现
func NewNotificationTemplateRepo() NotificationTemplateRepo {
	return NewNotificationTemplateRepoWithPool(nil)
}

// 验证 NotificationTemplateRepoImpl 实现了 NotificationTemplateRepo 接口
var _ NotificationTemplateRepo = (*NotificationTemplateRepoImpl)(nil)
var _ NotificationTemplateRepo = (*notificationTemplateRepoWithPool)(nil)

// ============ 自定义方法实现 ============

// 在此处添加自定义方法的实现
// 示例:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type NotificationTemplateWithRelations struct {
//     NotificationTemplate entity.NotificationTemplate
//     Relations []Related
// }
//
// func (r *NotificationTemplateRepoImpl) FindWithRelations(ctx context.Context, id int64) (*NotificationTemplateWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
