package product

import (
	"context"

	"Printf/backend_template/biz/service/product_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ListPublicProductCategories GET /api/v1/product-categories
//
// 匿名可访问，与公开商品列表同一口径：只返回**子树里有上架商品**的启用分类，
// 并带上在售数量。商店页拿它渲染左侧分类栏——没有这个接口的话商店只能把
// 全部商品堆成一片。
//
// 分类最多两级：列表是扁平的，一级分类后面紧跟它的子分类，parent_id 标出归属；
// count 是子树口径（自身 + 子分类的上架商品），与 /products?category_id= 含子分类的
// 筛选结果对得上。子分类有货、自身没有直属商品的一级分类也会出现（当分组用）。
// 只认 {id,name,count} 的老模板照样能用。
//
// 不复用管理端的分类接口：那个返回整棵树（含停用、空分类、内部编码），
// 是后台维护用的视图。
func ListPublicProductCategories(ctx context.Context, c *app.RequestContext) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT category_id, COUNT(*) FROM products
		WHERE status = 1 AND deleted_at IS NULL
		GROUP BY category_id`)
	if err != nil {
		hlog.CtxErrorf(ctx, "[SHOP] 公开分类查询失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	direct := map[int64]int{}
	for rows.Next() {
		var cid int64
		var n int
		if rows.Scan(&cid, &n) == nil {
			direct[cid] = n
		}
	}
	rowsErr := rows.Err()
	rows.Close()
	if rowsErr != nil {
		hlog.CtxErrorf(ctx, "[SHOP] 公开分类查询失败: %v", rowsErr)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}

	cats, err := product_service.LoadNavCategoryRows(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "[SHOP] 公开分类查询失败: %v", err)
		utils.Error(ctx, c, code.DBQueryFailed)
		return
	}
	list := product_service.BuildCategoryNav(cats, direct)
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "count": len(list)})
}
