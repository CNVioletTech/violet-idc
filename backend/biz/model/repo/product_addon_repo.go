// ProductAddon 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// ProductAddonRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type ProductAddonRepo interface {
	ProductAddonRepoBase // 嵌入 product_addon_repo.gen.go 中自动生成的 CRUD 方法

	// FindByProductIds 按商品 ID 批量取指定状态的增值服务, 返回 product_id -> 列表
	FindByProductIds(ctx context.Context, productIds []int64, status int32) map[int64][]entity.ProductAddon
}

// addonPerProductLimit 单个商品最多取多少条增值服务。
// 与被替换掉的逐商品查询里的 Limit: 100 对齐，保持返回集合完全一致。
const addonPerProductLimit = 100

// NewProductAddonRepo 返回默认的仓储实现
// 实现来自 product_addon_repo.gen.go
func NewProductAddonRepo() ProductAddonRepo {
	return &ProductAddonRepoImpl{}
}

// 验证 ProductAddonRepoImpl 实现了 ProductAddonRepo 接口
var _ ProductAddonRepo = (*ProductAddonRepoImpl)(nil)

// ============ 自定义方法实现 ============

// FindByProductIds 按商品 ID 批量取增值服务，返回 product_id -> 列表。
//
// 购物车列表原来对每个条目调一次 FindList(ProductId, Status)，
// 而生成的 FindList 自带 COUNT(*)，于是一个条目就是 2 条 SQL：
// 60 条购物车 = 120 条查询。这里一次 = ANY(?) 取回，条数与购物车大小无关。
//
// 排序写成 product_id ASC, id DESC 是为了对齐 FindList 的 `ORDER BY id DESC`：
// 调用方按顺序遍历判断必选/选中，顺序变了返回的 addons 数组顺序也会变。
// 每商品仍截断到 addonPerProductLimit 条，与原来的 Limit: 100 等价。
func (r *ProductAddonRepoImpl) FindByProductIds(ctx context.Context, productIds []int64, status int32) map[int64][]entity.ProductAddon {
	ids := dedupPositive(productIds)
	if len(ids) == 0 {
		return map[int64][]entity.ProductAddon{}
	}
	sb := pgq.Select("*").From("product_addons").
		Where(pgq.Expr("product_id = ANY(?)", ids)).
		Where(pgq.Expr("status = ?", status)).
		OrderBy("product_id ASC", "id DESC")
	list, ok := postgres.Select[entity.ProductAddon](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64][]entity.ProductAddon{}
	}
	out := make(map[int64][]entity.ProductAddon, len(ids))
	for _, a := range list {
		if len(out[a.ProductId]) >= addonPerProductLimit {
			continue
		}
		out[a.ProductId] = append(out[a.ProductId], a)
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
// type ProductAddonWithRelations struct {
//     ProductAddon entity.ProductAddon
//     Relations []Related
// }
//
// func (r *ProductAddonRepoImpl) FindWithRelations(ctx context.Context, id int64) (*ProductAddonWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }
