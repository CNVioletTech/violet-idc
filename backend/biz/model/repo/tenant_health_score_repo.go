// TenantHealthScore 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// TenantHealthScoreRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type TenantHealthScoreRepo interface {
	TenantHealthScoreRepoBase // 嵌入 tenant_health_score_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*TenantHealthScoreWithRelations, error)
}

// NewTenantHealthScoreRepo 返回默认的仓储实现
// 实现来自 tenant_health_score_repo.gen.go
func NewTenantHealthScoreRepo() TenantHealthScoreRepo {
	return &TenantHealthScoreRepoImpl{}
}

// 验证 TenantHealthScoreRepoImpl 实现了 TenantHealthScoreRepo 接口
var _ TenantHealthScoreRepo = (*TenantHealthScoreRepoImpl)(nil)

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
// type TenantHealthScoreWithRelations struct {
//     TenantHealthScore entity.TenantHealthScore
//     Relations []Related
// }
//
// func (r *TenantHealthScoreRepoImpl) FindWithRelations(ctx context.Context, id int64) (*TenantHealthScoreWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
