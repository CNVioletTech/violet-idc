// OrderItem 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// OrderItemRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type OrderItemRepo interface {
	OrderItemRepoBase // 嵌入 order_item_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*OrderItemWithRelations, error)
}

// NewOrderItemRepo 返回默认的仓储实现
// 实现来自 order_item_repo.gen.go
func NewOrderItemRepo() OrderItemRepo {
	return &OrderItemRepoImpl{}
}

// 验证 OrderItemRepoImpl 实现了 OrderItemRepo 接口
var _ OrderItemRepo = (*OrderItemRepoImpl)(nil)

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
// type OrderItemWithRelations struct {
//     OrderItem entity.OrderItem
//     Relations []Related
// }
//
// func (r *OrderItemRepoImpl) FindWithRelations(ctx context.Context, id int64) (*OrderItemWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
