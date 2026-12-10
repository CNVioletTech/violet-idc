// 商品「在用」口径、实例侧查商品（含已删除）、管理端商品列表的扩展筛选与已删除商品列表。
// 本文件由人工维护（2.6.0.0 需求表 #13 #14 #15 #16）。

package repo

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// InstanceInUseCond 「在用」实例的唯一口径（service_instances 上的条件，不带表别名）：
// 没有终止、也没有被删除 = 待开通(0) / 运行中(1) / 已暂停(2) / 已过期还没释放(3)。
//
// 删商品拦截、商品列表的「在用」列、已删除商品列表、批量删除跳过，都用这一个条件，别各写一份。
// 带表别名用 InstanceInUseCondAs("si")。
const InstanceInUseCond = "deleted_at IS NULL AND status <> 4"

// InstanceInUseCondAs 同 InstanceInUseCond，列名前加表别名。
func InstanceInUseCondAs(alias string) string {
	if alias == "" {
		return InstanceInUseCond
	}
	return alias + ".deleted_at IS NULL AND " + alias + ".status <> 4"
}

// CountInUseByProducts 每个商品的在用实例台数（口径见 InstanceInUseCond），没有在用的不在 map 里。
// 一条 GROUP BY 查完：商品列表一页 20 条也只查一次。
func CountInUseByProducts(ctx context.Context, ids []int64) (map[int64]int64, error) {
	out := map[int64]int64{}
	uniq := dedupPositive(ids)
	if len(uniq) == 0 {
		return out, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT product_id, COUNT(*) FROM service_instances
		WHERE product_id = ANY($1) AND `+InstanceInUseCond+` GROUP BY product_id`, uniq)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var pid, n int64
		if err := rows.Scan(&pid, &n); err != nil {
			return out, err
		}
		out[pid] = n
	}
	return out, rows.Err()
}

// FindByIDIncludingDeleted 按 id 取商品，**已软删的也取**。
//
// 只给「实例已经存在、要知道它的商品是什么」的场景用：开通 / 续费 / 变配 / 重装要商品的开通参数
// （上游商品 id、规格对照），实例详情要商品名。商品被删不等于实例没了——删了以后续费、自动续费、
// 到期停机照常，这些路径取不到商品就会缺参数（转售同步上游失败、商品名显示「-」）。
// 新下单、加购物车、公开详情仍用 FindByID（已删的查不到）。
func (r *ProductRepoImpl) FindByIDIncludingDeleted(ctx context.Context, id int64) *entity.Product {
	if id <= 0 {
		return nil
	}
	sb := pgq.Select("*").From("products").Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Product](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByIDsIncludingDeleted 同 FindByIDIncludingDeleted 的批量版，返回 id -> 商品。
func (r *ProductRepoImpl) FindByIDsIncludingDeleted(ctx context.Context, ids []int64) map[int64]*entity.Product {
	uniq := dedupPositive(ids)
	if len(uniq) == 0 {
		return map[int64]*entity.Product{}
	}
	sb := pgq.Select("*").From("products").Where(pgq.Expr("id = ANY(?)", uniq))
	list, ok := postgres.Select[entity.Product](ctx, globals.DB.Pool, sb)
	if !ok {
		return map[int64]*entity.Product{}
	}
	out := make(map[int64]*entity.Product, len(list))
	for i := range list {
		out[list[i].Id] = &list[i]
	}
	return out
}

// ProductSourceFilter 管理端商品列表按「上游来源」筛选（批量导入的那批一次全选）。
type ProductSourceFilter struct {
	// Provisioner 对接平台：商品所属资源类型的 provisioner_type（zjmf / mofang_finance / manual…）。空 = 不筛。
	Provisioner string
	// EndpointID 接入点 id（开通参数 provision_params.endpoint_id）。nil = 不筛；
	// 0 = 没填接入点（插件全局配置），只在同时给了 Provisioner 时才按 0 筛。
	EndpointID *int64
	// ImportBatch 批量导入批次号（extra.upstream_import.batch，商业版批量导入写的）。空 = 不筛。
	ImportBatch string
}

func (f ProductSourceFilter) empty() bool {
	return strings.TrimSpace(f.Provisioner) == "" && f.EndpointID == nil && strings.TrimSpace(f.ImportBatch) == ""
}

// ProductEndpointIDExpr 商品开通参数里的接入点 id（不是纯数字或没填 = 0）。p 是 products 的表别名。
// 开通参数是 jsonb，endpoint_id 有存成字符串的也有存成数字的；->> 取出来都是文本，按纯数字判断再转，
// 不会因为一条脏数据让整个列表查询报错。
func ProductEndpointIDExpr(p string) string {
	col := p + ".provision_params->>'endpoint_id'"
	return "(CASE WHEN " + col + " ~ '^[0-9]{1,18}$' THEN (" + col + ")::bigint ELSE 0 END)"
}

// ProductImportBatchExpr 商品的批量导入批次号（不是批量导入建的 = 空串）。
func ProductImportBatchExpr(p string) string {
	return "COALESCE(" + p + ".extra->'upstream_import'->>'batch', '')"
}

// ListProductAdmin 管理端商品列表：在 ListProductUnderCategory / FindList 的口径上加「上游来源」筛选。
//
// 分类：category_id > 0 含子分类（与 ListProductUnderCategory 一致）；给了但 <= 0 按原样精确匹配
// （与生成的 FindList 一致）。其余条件、排序（id DESC）、分页都与原来相同。
func (r *ProductRepoImpl) ListProductAdmin(ctx context.Context, req *ProductFindListReq, f ProductSourceFilter) *ProductFindListResp {
	var conds []pgq.SQLizer
	conds = append(conds, pgq.Expr("p.deleted_at IS NULL"))
	if req.CategoryId != nil {
		if *req.CategoryId > 0 {
			conds = append(conds, pgq.Expr("p.category_id IN ("+categorySubtreeSQL("?", false)+")", *req.CategoryId))
		} else {
			conds = append(conds, pgq.Expr("p.category_id = ?", *req.CategoryId))
		}
	}
	if req.ResourceTypeId != nil {
		conds = append(conds, pgq.Expr("p.resource_type_id = ?", *req.ResourceTypeId))
	}
	if req.Name != nil && *req.Name != "" {
		conds = append(conds, pgq.Expr("p.name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Status != nil {
		conds = append(conds, pgq.Expr("p.status = ?", *req.Status))
	}
	if !f.empty() {
		if prov := strings.TrimSpace(f.Provisioner); prov != "" {
			conds = append(conds, pgq.Expr("p.resource_type_id IN (SELECT id FROM cloud_resource_types WHERE provisioner_type = ?)", prov))
		}
		if f.EndpointID != nil && (*f.EndpointID > 0 || strings.TrimSpace(f.Provisioner) != "") {
			conds = append(conds, pgq.Expr(ProductEndpointIDExpr("p")+" = ?", *f.EndpointID))
		}
		if b := strings.TrimSpace(f.ImportBatch); b != "" {
			conds = append(conds, pgq.Expr(ProductImportBatchExpr("p")+" = ?", b))
		}
	}

	countSb := pgq.Select("COUNT(*)").From("products p")
	sb := pgq.Select("p.*").From("products p")
	for _, c := range conds {
		countSb = countSb.Where(c)
		sb = sb.Where(c)
	}
	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("p.id DESC").Limit(uint64(limit)).Offset(uint64(offset))
	list, ok := postgres.Select[entity.Product](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ProductFindListResp{List: []entity.Product{}, Count: total}
	}
	return &ProductFindListResp{List: list, Count: total}
}

// ListDeletedProducts 已删除（软删）的商品，按删除时间倒序。name 模糊匹配，可空。
func (r *ProductRepoImpl) ListDeletedProducts(ctx context.Context, page, limit int32, name string) *ProductFindListResp {
	countSb := pgq.Select("COUNT(*)").From("products").Where(pgq.Expr("deleted_at IS NOT NULL"))
	sb := pgq.Select("*").From("products").Where(pgq.Expr("deleted_at IS NOT NULL"))
	if name = strings.TrimSpace(name); name != "" {
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+name+"%"))
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+name+"%"))
	}
	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}
	p, l := postgres.ClampPage(page, limit)
	sb = sb.OrderBy("deleted_at DESC", "id DESC").Limit(uint64(l)).Offset(uint64(int64(p-1) * int64(l)))
	list, ok := postgres.Select[entity.Product](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ProductFindListResp{List: []entity.Product{}, Count: total}
	}
	return &ProductFindListResp{List: list, Count: total}
}
