// NotificationPushRecord 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// NotificationPushRecordRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type NotificationPushRecordRepo interface {
	NotificationPushRecordRepoBase // 嵌入 notification_push_record_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*NotificationPushRecordWithRelations, error)
}

// NewNotificationPushRecordRepo 返回默认的仓储实现
func NewNotificationPushRecordRepo() NotificationPushRecordRepo {
	return NewNotificationPushRecordRepoWithPool(nil)
}

// 验证 NotificationPushRecordRepoImpl 实现了 NotificationPushRecordRepo 接口
var _ NotificationPushRecordRepo = (*NotificationPushRecordRepoImpl)(nil)
var _ NotificationPushRecordRepo = (*notificationPushRecordRepoWithPool)(nil)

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
// type NotificationPushRecordWithRelations struct {
//     NotificationPushRecord entity.NotificationPushRecord
//     Relations []Related
// }
//
// func (r *NotificationPushRecordRepoImpl) FindWithRelations(ctx context.Context, id int64) (*NotificationPushRecordWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
