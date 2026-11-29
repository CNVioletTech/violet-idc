// TransactionRecord 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// TransactionRecordRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type TransactionRecordRepo interface {
	TransactionRecordRepoBase // 嵌入 transaction_record_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*TransactionRecordWithRelations, error)
}

// NewTransactionRecordRepo 返回默认的仓储实现
// 实现来自 transaction_record_repo.gen.go
func NewTransactionRecordRepo() TransactionRecordRepo {
	return &TransactionRecordRepoImpl{}
}

// 验证 TransactionRecordRepoImpl 实现了 TransactionRecordRepo 接口
var _ TransactionRecordRepo = (*TransactionRecordRepoImpl)(nil)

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
// type TransactionRecordWithRelations struct {
//     TransactionRecord entity.TransactionRecord
//     Relations []Related
// }
//
// func (r *TransactionRecordRepoImpl) FindWithRelations(ctx context.Context, id int64) (*TransactionRecordWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
