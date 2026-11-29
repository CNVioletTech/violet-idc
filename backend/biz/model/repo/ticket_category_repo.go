// TicketCategory 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// TicketCategoryRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type TicketCategoryRepo interface {
	TicketCategoryRepoBase // 嵌入 ticket_category_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*TicketCategoryWithRelations, error)
}

// NewTicketCategoryRepo 返回默认的仓储实现
// 实现来自 ticket_category_repo.gen.go
func NewTicketCategoryRepo() TicketCategoryRepo {
	return &TicketCategoryRepoImpl{}
}

// 验证 TicketCategoryRepoImpl 实现了 TicketCategoryRepo 接口
var _ TicketCategoryRepo = (*TicketCategoryRepoImpl)(nil)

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
// type TicketCategoryWithRelations struct {
//     TicketCategory entity.TicketCategory
//     Relations []Related
// }
//
// func (r *TicketCategoryRepoImpl) FindWithRelations(ctx context.Context, id int64) (*TicketCategoryWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
