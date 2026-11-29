// OperationRecord 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// OperationRecordRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type OperationRecordRepo interface {
	OperationRecordRepoBase // 嵌入 operation_record_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*OperationRecordWithRelations, error)
}

// NewOperationRecordRepo 返回默认的仓储实现
// 实现来自 operation_record_repo.gen.go
func NewOperationRecordRepo() OperationRecordRepo {
	return &OperationRecordRepoImpl{}
}

// 验证 OperationRecordRepoImpl 实现了 OperationRecordRepo 接口
var _ OperationRecordRepo = (*OperationRecordRepoImpl)(nil)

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
// type OperationRecordWithRelations struct {
//     OperationRecord entity.OperationRecord
//     Relations []Related
// }
//
// func (r *OperationRecordRepoImpl) FindWithRelations(ctx context.Context, id int64) (*OperationRecordWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
