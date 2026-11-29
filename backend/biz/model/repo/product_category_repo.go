// ProductCategory 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// ProductCategoryRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type ProductCategoryRepo interface {
	ProductCategoryRepoBase // 嵌入 product_category_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*ProductCategoryWithRelations, error)
}

// NewProductCategoryRepo 返回默认的仓储实现
// 实现来自 product_category_repo.gen.go
func NewProductCategoryRepo() ProductCategoryRepo {
	return &ProductCategoryRepoImpl{}
}

// 验证 ProductCategoryRepoImpl 实现了 ProductCategoryRepo 接口
var _ ProductCategoryRepo = (*ProductCategoryRepoImpl)(nil)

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
// type ProductCategoryWithRelations struct {
//     ProductCategory entity.ProductCategory
//     Relations []Related
// }
//
// func (r *ProductCategoryRepoImpl) FindWithRelations(ctx context.Context, id int64) (*ProductCategoryWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
