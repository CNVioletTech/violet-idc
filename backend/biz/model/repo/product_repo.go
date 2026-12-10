// Product 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖
//
// 商品目录(Catalog)模块聚合仓储：
// 在 ProductRepoImpl 上挂载 Product / ProductCategory / CloudResourceType / SpecTemplate
// 等多个实体的访问方法，形成 Service 层使用的统一仓储入口。

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// ProductRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type ProductRepo interface {
	ProductRepoBase // 嵌入 product_repo.gen.go 中自动生成的 CRUD 方法

	// ---------- Product 扩展 ----------

	// FindByIDs 按 ID 批量查询商品, 返回 id -> 商品
	FindByIDs(ctx context.Context, ids []int64) map[int64]*entity.Product
	// ListPublicProduct 用户端商品列表（仅上架）
	ListPublicProduct(ctx context.Context, req *ListPublicProductReq) *ProductFindListResp
	// ListSpecTemplatesByProduct 查询商品下的规格模板
	ListSpecTemplatesByProduct(ctx context.Context, productID int64) []entity.SpecTemplate
	// ListSpecOptionsByTemplates 批量查询规格模板下的可选项，返回 template_id -> options。
	// 一次查完而不是逐模板查：商品详情页固定要拿全部模板的选项，逐个查就是 N+1。
	ListSpecOptionsByTemplates(ctx context.Context, templateIDs []int64) map[int64][]entity.SpecOption
	// ListPricingPlansByProduct 查询商品下的计价方案（未软删，priority DESC, id ASC，
	// 与 ResolvePlan / FindActivePlanByProduct 同序：第一条就是下单会命中的默认方案）
	ListPricingPlansByProduct(ctx context.Context, productID int64) []entity.PricingPlan
	// ListProductUnderCategory 管理端商品列表按分类筛选，含子分类的商品（点一级分类 = 整组）。
	// 只认管理端列表实际会传的筛选项：name / category_id / resource_type_id / status。
	ListProductUnderCategory(ctx context.Context, req *ProductFindListReq) *ProductFindListResp
	// ListProductAdmin 管理端商品列表：ListProductUnderCategory 的口径 + 上游来源筛选（product_in_use.go）
	ListProductAdmin(ctx context.Context, req *ProductFindListReq, f ProductSourceFilter) *ProductFindListResp
	// ListDeletedProducts 已删除商品列表（按删除时间倒序）
	ListDeletedProducts(ctx context.Context, page, limit int32, name string) *ProductFindListResp
	// FindByIDIncludingDeleted / FindByIDsIncludingDeleted 已软删的商品也取：只给实例侧（开通 / 续费 /
	// 变配 / 重装 / 实例详情）用，新下单、公开详情仍用 FindByID。
	FindByIDIncludingDeleted(ctx context.Context, id int64) *entity.Product
	FindByIDsIncludingDeleted(ctx context.Context, ids []int64) map[int64]*entity.Product

	// ---------- ProductCategory ----------

	GetCategoryByID(ctx context.Context, id int64) *entity.ProductCategory
	GetCategoryByCode(ctx context.Context, code string) *entity.ProductCategory
	CreateProductCategory(ctx context.Context, c *entity.ProductCategory) bool
	UpdateProductCategory(ctx context.Context, c *entity.ProductCategory) bool
	DeleteProductCategory(ctx context.Context, id int64) bool
	ListProductCategory(ctx context.Context, req *ListProductCategoryReq) *ProductCategoryFindListResp
	CountCategoryChildren(ctx context.Context, parentID int64) int64
	CountProductsInCategory(ctx context.Context, categoryID int64) int64
	// CategoryLineage 分类自身 + 各级上级的 id，自身在前（[子, 父]）。查不到返回 nil。
	// 优惠券适用分类、等级分类折扣按它判断「选了一级分类 = 连同子分类」。
	CategoryLineage(ctx context.Context, categoryID int64) []int64

	// ---------- CloudResourceType ----------

	GetCloudResourceTypeByID(ctx context.Context, id int64) *entity.CloudResourceType
	GetCloudResourceTypeByCode(ctx context.Context, code string) *entity.CloudResourceType
	CreateCloudResourceType(ctx context.Context, c *entity.CloudResourceType) bool
	UpdateCloudResourceType(ctx context.Context, c *entity.CloudResourceType) bool
	DeleteCloudResourceType(ctx context.Context, id int64) bool
	ListCloudResourceType(ctx context.Context, req *ListCloudResourceTypeReq) *CloudResourceTypeFindListResp
	CountProductsByResourceType(ctx context.Context, resourceTypeID int64) int64
}

// NewProductRepo 返回默认的仓储实现
// 实现来自 product_repo.gen.go
func NewProductRepo() ProductRepo {
	return &ProductRepoImpl{}
}

// 验证 ProductRepoImpl 实现了 ProductRepo 接口
var _ ProductRepo = (*ProductRepoImpl)(nil)

// ============ 自定义方法 - 请求/响应类型 ============

// ListPublicProductReq 用户端商品列表请求
type ListPublicProductReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	Name           *string `db:"name" json:"name"`
	CategoryId     *int64  `db:"category_id" json:"category_id"`
	ResourceTypeId *int64  `db:"resource_type_id" json:"resource_type_id"`
}

// ListProductCategoryReq 商品分类列表请求
type ListProductCategoryReq struct {
	Status   *int32 `db:"status" json:"status"`
	ParentId *int64 `db:"parent_id" json:"parent_id"`
}

// ListCloudResourceTypeReq 云资源类型列表请求
type ListCloudResourceTypeReq struct {
	Page   int32   `db:"page" json:"page"`
	Limit  int32   `db:"limit" json:"limit"`
	Name   *string `db:"name" json:"name"`
	Status *int32  `db:"status" json:"status"`
}

// ============ 聚合仓储实现的内部辅助 ============
// 注：ProductRepoImpl 主体由 product_repo.gen.go 生成（空结构体），无法添加字段，
// 因此聚合方法在调用时按需实例化下游 *Impl。

func (r *ProductRepoImpl) categoryImpl() *ProductCategoryRepoImpl {
	return &ProductCategoryRepoImpl{}
}

func (r *ProductRepoImpl) crtImpl() *CloudResourceTypeRepoImpl {
	return &CloudResourceTypeRepoImpl{}
}

// ============ 自定义方法实现 - Product ============

// FindByIDs 按 ID 批量取商品，返回 id -> 商品。
//
// 购物车列表逐条 pricedLine 时会对每个条目 FindByID 一次商品，
// 一个 60 条的购物车就是 60 条 `SELECT * FROM products WHERE id = $1`。
// 过滤条件与生成的 FindByID 保持一致（deleted_at IS NULL），
// 已下架/软删的商品同样查不到，调用方按「商品不存在」处理。
func (r *ProductRepoImpl) FindByIDs(ctx context.Context, ids []int64) map[int64]*entity.Product {
	uniq := dedupPositive(ids)
	if len(uniq) == 0 {
		return map[int64]*entity.Product{}
	}
	sb := pgq.Select("*").From("products").
		Where(pgq.Expr("id = ANY(?)", uniq)).
		Where(pgq.Expr("deleted_at IS NULL"))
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

// categorySubtreeSQL 分类子树（自身 + 全部子孙）id 的子查询，ph 是根分类 id 的占位符。
//
// 分类最多两级，但历史数据可能更深，这里按递归走，不写死层数；UNION（不是 UNION ALL）
// 去重，万一库里有环也会收敛。enabledOnly 时只沿启用的子分类往下走（根自身不看状态）：
// 公开侧点开一级分类，停用的子分类连同它的商品都不算进来，和分类导航的计数同一口径。
func categorySubtreeSQL(ph string, enabledOnly bool) string {
	childCond := ""
	if enabledOnly {
		childCond = " AND c.status = 1"
	}
	return `WITH RECURSIVE sub AS (
		SELECT id FROM product_categories WHERE id = ` + ph + ` AND deleted_at IS NULL
		UNION
		SELECT c.id FROM product_categories c JOIN sub ON c.parent_id = sub.id
		WHERE c.deleted_at IS NULL` + childCond + `
	) SELECT id FROM sub`
}

// buyerVisibleCategoriesSQL 买家看得见的分类：没删、启用，一路往上没删的各级上级也都启用；上级被删（或没有上级）
// 的按一级算。与 product_service.BuildCategoryNav（控制台目录 / 商店的分类导航）、CategoryHidden（下单、加购、
// 结算拦「商品不可购买」）同一口径。UNION 去重，parent_id 写成环的脏数据也不会无限递归（环上的分类到不了，算看不见）。
const buyerVisibleCategoriesSQL = `WITH RECURSIVE vis AS (
		SELECT c.id FROM product_categories c
		 WHERE c.deleted_at IS NULL AND COALESCE(c.status, 1) = 1
		   AND (COALESCE(c.parent_id, 0) = 0 OR c.parent_id = c.id
		        OR NOT EXISTS (SELECT 1 FROM product_categories up WHERE up.id = c.parent_id AND up.deleted_at IS NULL))
		UNION
		SELECT c.id FROM product_categories c JOIN vis ON c.parent_id = vis.id
		 WHERE c.deleted_at IS NULL AND COALESCE(c.status, 1) = 1
	) SELECT id FROM vis`

// BuyerVisibleProductCond 买家侧商品目录的过滤条件（2.6.0.0 跟进 #14）：商品所在分类买家看得见（没挂分类的也算）。
// col 是商品的分类列，如 "category_id"、"p.category_id"。不带占位符，原生 SQL 和 pgq.Expr 都能直接拼。
//
// 买家侧的目录接口（控制台 / 访客选购和概览页推荐 /catalog/overview、公开商品列表 /products 与开放接口、
// 官网商品投影、下游魔方的商品列表）都要加；后台商品列表（代客下单选商品）不加——代客下单不拦分类可见性。
func BuyerVisibleProductCond(col string) string {
	return "(COALESCE(" + col + ", 0) = 0 OR " + col + " IN (" + buyerVisibleCategoriesSQL + "))"
}

// ListPublicProduct 用户端商品列表（仅 status=1 上架，且所在分类买家看得见，见 BuyerVisibleProductCond）。
// category_id 筛选含子分类：点一级分类看到的是整组商品（商店 / 开放 API 同一口径）。
func (r *ProductRepoImpl) ListPublicProduct(ctx context.Context, req *ListPublicProductReq) *ProductFindListResp {
	page, limit := postgres.ClampPage(req.Page, req.Limit)

	sb := pgq.Select("*").From("products")
	countSb := pgq.Select("COUNT(*)").From("products")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	// 仅上架商品
	sb = sb.Where(pgq.Expr("status = ?", 1))
	countSb = countSb.Where(pgq.Expr("status = ?", 1))
	// 分类被删 / 停用 / 上级停用的商品买家不能新购（下单回 60723），列表里也不列
	sb = sb.Where(pgq.Expr(BuyerVisibleProductCond("category_id")))
	countSb = countSb.Where(pgq.Expr(BuyerVisibleProductCond("category_id")))

	if req.CategoryId != nil && *req.CategoryId > 0 {
		in := "category_id IN (" + categorySubtreeSQL("?", true) + ")"
		sb = sb.Where(pgq.Expr(in, *req.CategoryId))
		countSb = countSb.Where(pgq.Expr(in, *req.CategoryId))
	}
	if req.ResourceTypeId != nil && *req.ResourceTypeId > 0 {
		sb = sb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
		countSb = countSb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ProductFindListResp{List: []entity.Product{}, Count: 0}
	}

	offset := (page - 1) * limit
	sb = sb.OrderBy("sort_order DESC", "id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Product](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ProductFindListResp{List: []entity.Product{}, Count: total}
	}
	return &ProductFindListResp{List: list, Count: total}
}

// ListProductUnderCategory 管理端商品列表：分类筛选含全部子分类（不看子分类启停——
// 后台要看到组里的每一件商品）。排序、分页与生成的 FindList 一致（id DESC）。
func (r *ProductRepoImpl) ListProductUnderCategory(ctx context.Context, req *ProductFindListReq) *ProductFindListResp {
	sb := pgq.Select("*").From("products").Where(pgq.Expr("deleted_at IS NULL"))
	countSb := pgq.Select("COUNT(*)").From("products").Where(pgq.Expr("deleted_at IS NULL"))
	if req.CategoryId != nil {
		in := "category_id IN (" + categorySubtreeSQL("?", false) + ")"
		sb = sb.Where(pgq.Expr(in, *req.CategoryId))
		countSb = countSb.Where(pgq.Expr(in, *req.CategoryId))
	}
	if req.ResourceTypeId != nil {
		sb = sb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
		countSb = countSb.Where(pgq.Expr("resource_type_id = ?", *req.ResourceTypeId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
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
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Product](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ProductFindListResp{List: []entity.Product{}, Count: total}
	}
	return &ProductFindListResp{List: list, Count: total}
}

// ListSpecTemplatesByProduct 列出商品下的规格模板
func (r *ProductRepoImpl) ListSpecTemplatesByProduct(ctx context.Context, productID int64) []entity.SpecTemplate {
	sb := pgq.Select("*").From("spec_templates").
		Where(pgq.Expr("product_id = ?", productID)).
		Where(pgq.Expr("deleted_at IS NULL")).
		OrderBy("sort_order ASC", "id ASC") // 按后台录入顺序展示，与管理端列表一致
	list, ok := postgres.Select[entity.SpecTemplate](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.SpecTemplate{}
	}
	return list
}

// ListSpecOptionsByTemplates 批量列出规格模板下的选项。
//
// 商品详情接口原来把 Options 恒定返回空数组，前端的下拉/单选规格
// （input_type=select 那些）因此永远没有可选项，购买页选不出配置来。
func (r *ProductRepoImpl) ListSpecOptionsByTemplates(ctx context.Context, templateIDs []int64) map[int64][]entity.SpecOption {
	return listSpecOptionsByTemplates(ctx, templateIDs)
}

func listSpecOptionsByTemplates(ctx context.Context, templateIDs []int64) map[int64][]entity.SpecOption {
	out := map[int64][]entity.SpecOption{}
	if len(templateIDs) == 0 {
		return out
	}
	sb := pgq.Select("*").From("spec_options").
		Where(pgq.Eq{"template_id": templateIDs}).
		OrderBy("sort_order ASC", "id ASC") // 按后台录入顺序展示，与管理端列表一致
	list, ok := postgres.Select[entity.SpecOption](ctx, globals.DB.Pool, sb)
	if !ok {
		return out
	}
	for i := range list {
		out[list[i].TemplateId] = append(out[list[i].TemplateId], list[i])
	}
	return out
}

// ListPricingPlansByProduct 列出商品下的计价方案。
//
// 排序必须与选方案的口径完全一致：**priority DESC, id ASC**
// （同 PricingRepo.ListPricingPlan / FindActivePlanByProduct / ResolvePlan）。
//
// 这里原来是 priority ASC —— 与全系统反着来。商品详情页拿这个列表的第一条当
// "默认方案"渲染价格，而下单时 ResolvePlan 取的是 priority 最高的那张：
// 商品 1 上详情页展示 priority=5 的 0.50 元小时方案，点下单成交的却是
// priority=10 的 99 元月付方案。展示价和成交价来自相反的排序，是最难被发现的
// 那类价格不一致（两边各自看都"对"）。
func (r *ProductRepoImpl) ListPricingPlansByProduct(ctx context.Context, productID int64) []entity.PricingPlan {
	sb := pgq.Select("*").From("pricing_plans").
		Where(pgq.Expr("product_id = ?", productID)).
		Where(pgq.Expr("deleted_at IS NULL")).
		OrderBy("priority DESC", "id ASC")
	list, ok := postgres.Select[entity.PricingPlan](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.PricingPlan{}
	}
	return list
}

// ============ 自定义方法实现 - ProductCategory ============

func (r *ProductRepoImpl) GetCategoryByID(ctx context.Context, id int64) *entity.ProductCategory {
	return r.categoryImpl().FindByID(ctx, id)
}

func (r *ProductRepoImpl) GetCategoryByCode(ctx context.Context, code string) *entity.ProductCategory {
	return r.categoryImpl().FindByCode(ctx, code)
}

func (r *ProductRepoImpl) CreateProductCategory(ctx context.Context, c *entity.ProductCategory) bool {
	return r.categoryImpl().Create(ctx, c)
}

func (r *ProductRepoImpl) UpdateProductCategory(ctx context.Context, c *entity.ProductCategory) bool {
	return r.categoryImpl().Update(ctx, c)
}

func (r *ProductRepoImpl) DeleteProductCategory(ctx context.Context, id int64) bool {
	return r.categoryImpl().Delete(ctx, id)
}

// ListProductCategory 商品分类列表（用于树形构建）。
// 排序 sort_order ASC（数字越小越靠前），与购买页 / 商店 / 官网的分类导航同一口径。
func (r *ProductRepoImpl) ListProductCategory(ctx context.Context, req *ListProductCategoryReq) *ProductCategoryFindListResp {
	sb := pgq.Select("*").From("product_categories").
		Where(pgq.Expr("deleted_at IS NULL"))
	countSb := pgq.Select("COUNT(*)").From("product_categories").
		Where(pgq.Expr("deleted_at IS NULL"))

	if req != nil {
		if req.Status != nil {
			sb = sb.Where(pgq.Expr("status = ?", *req.Status))
			countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
		}
		if req.ParentId != nil {
			sb = sb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
			countSb = countSb.Where(pgq.Expr("parent_id = ?", *req.ParentId))
		}
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ProductCategoryFindListResp{List: []entity.ProductCategory{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ProductCategoryFindListResp{List: []entity.ProductCategory{}, Count: 0}
	}

	sb = sb.OrderBy("sort_order ASC", "id ASC")
	list, ok := postgres.Select[entity.ProductCategory](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ProductCategoryFindListResp{List: []entity.ProductCategory{}, Count: total}
	}
	return &ProductCategoryFindListResp{List: list, Count: total}
}

// CountCategoryChildren 统计某分类下的子分类数量（未软删除）
func (r *ProductRepoImpl) CountCategoryChildren(ctx context.Context, parentID int64) int64 {
	sb := pgq.Select("COUNT(*)").From("product_categories").
		Where(pgq.Expr("parent_id = ?", parentID)).
		Where(pgq.Expr("deleted_at IS NULL"))
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return 0
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}

// CountProductsInCategory 统计某分类下未软删商品数
func (r *ProductRepoImpl) CountProductsInCategory(ctx context.Context, categoryID int64) int64 {
	sb := pgq.Select("COUNT(*)").From("products").
		Where(pgq.Expr("category_id = ?", categoryID)).
		Where(pgq.Expr("deleted_at IS NULL"))
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return 0
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}

// CategoryLineage 分类自身 + 各级上级的 id，自身在前。按 parent_id 往上走，
// 深度设上限防历史数据里的环；软删的上级也照走（商品挂在哪就是哪，范围判断不因上级被删而断）。
func (r *ProductRepoImpl) CategoryLineage(ctx context.Context, categoryID int64) []int64 {
	if categoryID <= 0 {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		WITH RECURSIVE up AS (
			SELECT id, parent_id, 0 AS depth FROM product_categories WHERE id = $1
			UNION ALL
			SELECT c.id, c.parent_id, up.depth + 1 FROM product_categories c
			JOIN up ON c.id = up.parent_id WHERE up.depth < 8
		) SELECT id FROM up ORDER BY depth`, categoryID)
	if err != nil {
		return nil
	}
	defer rows.Close()
	var out []int64
	seen := map[int64]bool{}
	for rows.Next() {
		var id int64
		if rows.Scan(&id) != nil || seen[id] {
			continue
		}
		seen[id] = true
		out = append(out, id)
	}
	return out
}

// ============ 自定义方法实现 - CloudResourceType ============

func (r *ProductRepoImpl) GetCloudResourceTypeByID(ctx context.Context, id int64) *entity.CloudResourceType {
	return r.crtImpl().FindByID(ctx, id)
}

func (r *ProductRepoImpl) GetCloudResourceTypeByCode(ctx context.Context, code string) *entity.CloudResourceType {
	return r.crtImpl().FindByCode(ctx, code)
}

func (r *ProductRepoImpl) CreateCloudResourceType(ctx context.Context, c *entity.CloudResourceType) bool {
	return r.crtImpl().Create(ctx, c)
}

func (r *ProductRepoImpl) UpdateCloudResourceType(ctx context.Context, c *entity.CloudResourceType) bool {
	return r.crtImpl().Update(ctx, c)
}

func (r *ProductRepoImpl) DeleteCloudResourceType(ctx context.Context, id int64) bool {
	return r.crtImpl().Delete(ctx, id)
}

// ListCloudResourceType 云资源类型列表
func (r *ProductRepoImpl) ListCloudResourceType(ctx context.Context, req *ListCloudResourceTypeReq) *CloudResourceTypeFindListResp {
	page, limit := postgres.ClampPage(req.Page, req.Limit)

	sb := pgq.Select("*").From("cloud_resource_types").
		Where(pgq.Expr("deleted_at IS NULL"))
	countSb := pgq.Select("COUNT(*)").From("cloud_resource_types").
		Where(pgq.Expr("deleted_at IS NULL"))

	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &CloudResourceTypeFindListResp{List: []entity.CloudResourceType{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &CloudResourceTypeFindListResp{List: []entity.CloudResourceType{}, Count: 0}
	}

	offset := (page - 1) * limit
	sb = sb.OrderBy("sort_order DESC", "id ASC").
		Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.CloudResourceType](ctx, globals.DB.Pool, sb)
	if !ok {
		return &CloudResourceTypeFindListResp{List: []entity.CloudResourceType{}, Count: total}
	}
	return &CloudResourceTypeFindListResp{List: list, Count: total}
}

// CountProductsByResourceType 统计某资源类型下未软删商品数
func (r *ProductRepoImpl) CountProductsByResourceType(ctx context.Context, resourceTypeID int64) int64 {
	sb := pgq.Select("COUNT(*)").From("products").
		Where(pgq.Expr("resource_type_id = ?", resourceTypeID)).
		Where(pgq.Expr("deleted_at IS NULL"))
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return 0
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}
