// PricingPlan 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

// PricingPlanRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type PricingPlanRepo interface {
	PricingPlanRepoBase // 嵌入 pricing_plan_repo.gen.go 中自动生成的 CRUD 方法

	// 在下方添加自定义方法:
	// 示例: FindWithRelations(ctx context.Context, id int64) (*PricingPlanWithRelations, error)
}

// NewPricingPlanRepo 返回默认的仓储实现
// 实现来自 pricing_plan_repo.gen.go
func NewPricingPlanRepo() PricingPlanRepo {
	return &PricingPlanRepoImpl{}
}

// 验证 PricingPlanRepoImpl 实现了 PricingPlanRepo 接口
var _ PricingPlanRepo = (*PricingPlanRepoImpl)(nil)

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
// type PricingPlanWithRelations struct {
//     PricingPlan entity.PricingPlan
//     Relations []Related
// }
//
// func (r *PricingPlanRepoImpl) FindWithRelations(ctx context.Context, id int64) (*PricingPlanWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
