// NotificationLog 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// NotificationLogRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type NotificationLogRepo interface {
	NotificationLogRepoBase // 嵌入 notification_log_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*NotificationLogWithRelations, error)
}

// NewNotificationLogRepo 返回默认的仓储实现
// 实现来自 notification_log_repo.gen.go
func NewNotificationLogRepo() NotificationLogRepo {
	return &NotificationLogRepoImpl{}
}

// 验证 NotificationLogRepoImpl 实现了 NotificationLogRepo 接口
var _ NotificationLogRepo = (*NotificationLogRepoImpl)(nil)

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
// type NotificationLogWithRelations struct {
//     NotificationLog entity.NotificationLog
//     Relations []Related
// }
//
// func (r *NotificationLogRepoImpl) FindWithRelations(ctx context.Context, id int64) (*NotificationLogWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
