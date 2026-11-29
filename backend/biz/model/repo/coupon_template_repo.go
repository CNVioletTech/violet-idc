// CouponTemplate 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// CouponTemplateRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type CouponTemplateRepo interface {
	CouponTemplateRepoBase // 嵌入 coupon_template_repo.gen.go 中自动生成的 CRUD 方法

	// FindByIDs 按 ID 批量查询模板, 返回 id -> 模板
	FindByIDs(ctx context.Context, ids []int64) map[int64]*entity.CouponTemplate
}

// NewCouponTemplateRepo 返回默认的仓储实现
// 实现来自 coupon_template_repo.gen.go
func NewCouponTemplateRepo() CouponTemplateRepo {
	return &CouponTemplateRepoImpl{}
}

// 验证 CouponTemplateRepoImpl 实现了 CouponTemplateRepo 接口
var _ CouponTemplateRepo = (*CouponTemplateRepoImpl)(nil)

// ============ 自定义方法实现 ============

// FindByIDs 按 template_id 批量取模板，返回 id -> 模板。
//
// 券列表要展示的名称/类型/优惠值都在模板上，之前是「按 template_id 缓存后逐个
// FindByID」：缓存只在同页多张券共用一个模板时才命中，而运营发的券本来就按
// 活动分散。实测 50 行 / 40 个不同模板 = 40 条 `SELECT * FROM coupon_templates
// WHERE id = $1`，管理端券列表 limit 能到 200。
//
// coupon_templates 没有软删列（只有 status），所以不需要过滤条件，
// 与被替换掉的 FindByID 行为一致。
func (r *CouponTemplateRepoImpl) FindByIDs(ctx context.Context, ids []int64) map[int64]*entity.CouponTemplate {
	uniq := dedupPositive(ids)
	if len(uniq) == 0 {
		return map[int64]*entity.CouponTemplate{}
	}
	sb := pgq.Select("*").From("coupon_templates").
		Where(pgq.Expr("id = ANY(?)", uniq))
	list, ok := postgres.Select[entity.CouponTemplate](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64]*entity.CouponTemplate{}
	}
	out := make(map[int64]*entity.CouponTemplate, len(list))
	for i := range list {
		out[list[i].Id] = &list[i]
	}
	return out
}

// 在此处添加自定义方法的实现
// 示例:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type CouponTemplateWithRelations struct {
//     CouponTemplate entity.CouponTemplate
//     Relations []Related
// }
//
// func (r *CouponTemplateRepoImpl) FindWithRelations(ctx context.Context, id int64) (*CouponTemplateWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
