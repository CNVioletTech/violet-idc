// InvoiceTitle 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// InvoiceTitleRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type InvoiceTitleRepo interface {
	InvoiceTitleRepoBase // 嵌入 invoice_title_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*InvoiceTitleWithRelations, error)
}

// NewInvoiceTitleRepo 返回默认的仓储实现
// 实现来自 invoice_title_repo.gen.go
func NewInvoiceTitleRepo() InvoiceTitleRepo {
	return &InvoiceTitleRepoImpl{}
}

// 验证 InvoiceTitleRepoImpl 实现了 InvoiceTitleRepo 接口
var _ InvoiceTitleRepo = (*InvoiceTitleRepoImpl)(nil)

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
// type InvoiceTitleWithRelations struct {
//     InvoiceTitle entity.InvoiceTitle
//     Relations []Related
// }
//
// func (r *InvoiceTitleRepoImpl) FindWithRelations(ctx context.Context, id int64) (*InvoiceTitleWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
