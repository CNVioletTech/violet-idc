// OptimizationAdvice 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// OptimizationAdviceRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type OptimizationAdviceRepo interface {
	OptimizationAdviceRepoBase // 嵌入 optimization_advice_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*OptimizationAdviceWithRelations, error)
}

// NewOptimizationAdviceRepo 返回默认的仓储实现
// 实现来自 optimization_advice_repo.gen.go
func NewOptimizationAdviceRepo() OptimizationAdviceRepo {
	return &OptimizationAdviceRepoImpl{}
}

// 验证 OptimizationAdviceRepoImpl 实现了 OptimizationAdviceRepo 接口
var _ OptimizationAdviceRepo = (*OptimizationAdviceRepoImpl)(nil)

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
// type OptimizationAdviceWithRelations struct {
//     OptimizationAdvice entity.OptimizationAdvice
//     Relations []Related
// }
//
// func (r *OptimizationAdviceRepoImpl) FindWithRelations(ctx context.Context, id int64) (*OptimizationAdviceWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
