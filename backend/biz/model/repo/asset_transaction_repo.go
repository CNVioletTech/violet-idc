// AssetTransaction 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// AssetTransactionRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type AssetTransactionRepo interface {
	AssetTransactionRepoBase // 嵌入 asset_transaction_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*AssetTransactionWithRelations, error)
}

// NewAssetTransactionRepo 返回默认的仓储实现
// 实现来自 asset_transaction_repo.gen.go
func NewAssetTransactionRepo() AssetTransactionRepo {
	return &AssetTransactionRepoImpl{}
}

// 验证 AssetTransactionRepoImpl 实现了 AssetTransactionRepo 接口
var _ AssetTransactionRepo = (*AssetTransactionRepoImpl)(nil)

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
// type AssetTransactionWithRelations struct {
//     AssetTransaction entity.AssetTransaction
//     Relations []Related
// }
//
// func (r *AssetTransactionRepoImpl) FindWithRelations(ctx context.Context, id int64) (*AssetTransactionWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
