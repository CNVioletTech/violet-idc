// Spec 聚合仓储 — 组合 SpecTemplate + SpecOption 两类实体的对外接口
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// ListSpecTemplateReq 规格模板列表请求
type ListSpecTemplateReq struct {
	ProductId int64  `json:"product_id"`
	Status    *int32 `json:"status"`
}

// ListSpecTemplateResp 规格模板列表响应
type ListSpecTemplateResp struct {
	List  []entity.SpecTemplate `json:"list"`
	Count int64                 `json:"count"`
}

// ListSpecOptionReq 规格选项列表请求
type ListSpecOptionReq struct {
	TemplateId int64  `json:"template_id"`
	Status     *int32 `json:"status"`
}

// ListSpecOptionResp 规格选项列表响应
type ListSpecOptionResp struct {
	List  []entity.SpecOption `json:"list"`
	Count int64               `json:"count"`
}

// SpecRepo 规格聚合仓储接口
type SpecRepo interface {
	// ---- 规格模板 ----
	ListSpecTemplate(ctx context.Context, req *ListSpecTemplateReq) *ListSpecTemplateResp
	FindSpecTemplateByID(ctx context.Context, id int64) *entity.SpecTemplate
	CreateSpecTemplate(ctx context.Context, tpl *entity.SpecTemplate) bool
	UpdateSpecTemplate(ctx context.Context, tpl *entity.SpecTemplate) bool
	DeleteSpecTemplate(ctx context.Context, id int64) bool

	// ---- 规格选项 ----
	ListSpecOption(ctx context.Context, req *ListSpecOptionReq) *ListSpecOptionResp
	// ListSpecOptionsByTemplates 一次查完多个模板的选项（含停用的）：template_id -> options
	ListSpecOptionsByTemplates(ctx context.Context, templateIDs []int64) map[int64][]entity.SpecOption
	FindPriceFactorsByProduct(ctx context.Context, productID int64) []SpecPriceFactor
	FindSpecOptionByID(ctx context.Context, id int64) *entity.SpecOption
	BatchSaveSpecOption(ctx context.Context, templateID int64, options []*entity.SpecOption) bool
	DeleteSpecOption(ctx context.Context, id int64) bool
}

// SpecRepoImpl 聚合仓储实现 — 直接对底层 spec_templates / spec_options 表操作。
type SpecRepoImpl struct{}

// NewSpecRepo 返回默认的聚合仓储实现
func NewSpecRepo() SpecRepo {
	return &SpecRepoImpl{}
}

var _ SpecRepo = (*SpecRepoImpl)(nil)

// ============ 规格模板 ============

// ListSpecTemplate 按商品 ID 查询规格模板列表，可选状态筛选。
func (r *SpecRepoImpl) ListSpecTemplate(ctx context.Context, req *ListSpecTemplateReq) *ListSpecTemplateResp {
	if req == nil {
		return &ListSpecTemplateResp{List: []entity.SpecTemplate{}, Count: 0}
	}

	sb := pgq.Select("*").From("spec_templates")
	countSb := pgq.Select("COUNT(*)").From("spec_templates")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))

	if req.ProductId > 0 {
		sb = sb.Where(pgq.Expr("product_id = ?", req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", req.ProductId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListSpecTemplateResp{List: []entity.SpecTemplate{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListSpecTemplateResp{List: []entity.SpecTemplate{}, Count: 0}
	}

	sb = sb.OrderBy("sort_order ASC", "id ASC")
	list, ok := postgres.Select[entity.SpecTemplate](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListSpecTemplateResp{List: []entity.SpecTemplate{}, Count: total}
	}
	return &ListSpecTemplateResp{List: list, Count: total}
}

// FindSpecTemplateByID 查询单个未删除的规格模板。
func (r *SpecRepoImpl) FindSpecTemplateByID(ctx context.Context, id int64) *entity.SpecTemplate {
	sb := pgq.Select("*").From("spec_templates").
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.SpecTemplate](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// CreateSpecTemplate 创建规格模板。
func (r *SpecRepoImpl) CreateSpecTemplate(ctx context.Context, tpl *entity.SpecTemplate) bool {
	if tpl == nil {
		return false
	}
	ib := pgq.Insert("spec_templates").Columns(
		"product_id", "name", "code", "input_type", "unit", "required",
		"min_value", "max_value", "step", "default_value", "sort_order", "status",
	).Values(
		tpl.ProductId, tpl.Name, tpl.Code, tpl.InputType, tpl.Unit, tpl.Required,
		tpl.MinValue, tpl.MaxValue, tpl.Step, tpl.DefaultValue, tpl.SortOrder, tpl.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		postgres.ExecErr(err, "spec_templates", "Create")
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.SpecTemplate])
	if err != nil {
		postgres.ExecErr(err, "spec_templates", "Create.Scan")
		return false
	}
	tpl.Id = created.Id
	return true
}

// UpdateSpecTemplate 全量更新规格模板（业务层应先 Find 再合并字段）。
func (r *SpecRepoImpl) UpdateSpecTemplate(ctx context.Context, tpl *entity.SpecTemplate) bool {
	if tpl == nil || tpl.Id <= 0 {
		return false
	}
	ub := pgq.Update("spec_templates").
		Where(pgq.Expr("id = ?", tpl.Id)).
		Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("product_id", tpl.ProductId)
	ub = ub.Set("name", tpl.Name)
	ub = ub.Set("code", tpl.Code)
	ub = ub.Set("input_type", tpl.InputType)
	ub = ub.Set("unit", tpl.Unit)
	ub = ub.Set("required", tpl.Required)
	ub = ub.Set("min_value", tpl.MinValue)
	ub = ub.Set("max_value", tpl.MaxValue)
	ub = ub.Set("step", tpl.Step)
	ub = ub.Set("default_value", tpl.DefaultValue)
	ub = ub.Set("sort_order", tpl.SortOrder)
	ub = ub.Set("status", tpl.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))

	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// DeleteSpecTemplate 软删除规格模板。
func (r *SpecRepoImpl) DeleteSpecTemplate(ctx context.Context, id int64) bool {
	if id <= 0 {
		return false
	}
	ub := pgq.Update("spec_templates").
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.SoftDelete(globals.DB.Pool, ctx, ub)
}

// ============ 规格选项 ============

// ListSpecOption 按模板 ID 查询规格选项列表。
func (r *SpecRepoImpl) ListSpecOption(ctx context.Context, req *ListSpecOptionReq) *ListSpecOptionResp {
	if req == nil {
		return &ListSpecOptionResp{List: []entity.SpecOption{}, Count: 0}
	}

	sb := pgq.Select("*").From("spec_options")
	countSb := pgq.Select("COUNT(*)").From("spec_options")

	if req.TemplateId > 0 {
		sb = sb.Where(pgq.Expr("template_id = ?", req.TemplateId))
		countSb = countSb.Where(pgq.Expr("template_id = ?", req.TemplateId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListSpecOptionResp{List: []entity.SpecOption{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListSpecOptionResp{List: []entity.SpecOption{}, Count: 0}
	}

	sb = sb.OrderBy("sort_order ASC", "id ASC")
	list, ok := postgres.Select[entity.SpecOption](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListSpecOptionResp{List: []entity.SpecOption{}, Count: total}
	}
	return &ListSpecOptionResp{List: list, Count: total}
}

// ListSpecOptionsByTemplates 批量列出模板下的选项，与商品详情同一查询。
func (r *SpecRepoImpl) ListSpecOptionsByTemplates(ctx context.Context, templateIDs []int64) map[int64][]entity.SpecOption {
	return listSpecOptionsByTemplates(ctx, templateIDs)
}

// FindSpecOptionByID 查询单个规格选项。
func (r *SpecRepoImpl) FindSpecOptionByID(ctx context.Context, id int64) *entity.SpecOption {
	sb := pgq.Select("*").From("spec_options").
		Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.SpecOption](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// SpecOptionStatusKeep 给 BatchSaveSpecOption 的状态值：调用方没指定状态，沿用这一项原来的，新加的启用。
// 不能拿 0 当「没指定」：0 是真实的停用状态（数据迁移来的老系统隐藏项就是 0）。
const SpecOptionStatusKeep int16 = -1

// BatchSaveSpecOption 在事务内替换某模板下的全部选项：先 DELETE，再 INSERT。
//
// 行为：
//   - 状态原样存；SpecOptionStatusKeep 的按原来的那一项定（带 Id 的按 Id 认，否则按取值认）。
//   - 删除 spec_options.template_id = templateID 的所有现存行（硬删，因 spec_options 无软删字段）。
//   - 按入参顺序批量插入新行。
//   - 任一步失败回滚整个事务。
//   - options 为空时仅清空，不报错。
func (r *SpecRepoImpl) BatchSaveSpecOption(ctx context.Context, templateID int64, options []*entity.SpecOption) bool {
	if templateID <= 0 {
		return false
	}

	return postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		oldByID, oldByValue := map[int64]int16{}, map[string]int16{}
		rows, err := tx.Query(ctx, "SELECT id, value, status FROM spec_options WHERE template_id = $1 FOR UPDATE", templateID)
		if err != nil {
			return err
		}
		for rows.Next() {
			var id int64
			var value string
			var status int16
			if err := rows.Scan(&id, &value, &status); err != nil {
				rows.Close()
				return err
			}
			oldByID[id], oldByValue[value] = status, status
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}

		// 1) 清空当前模板下的全部选项
		if _, err := tx.Exec(ctx, "DELETE FROM spec_options WHERE template_id = $1", templateID); err != nil {
			return err
		}

		// 2) 无新增项时直接结束（清空操作已生效）
		if len(options) == 0 {
			return nil
		}

		// 3) 批量插入新选项
		ib := pgq.Insert("spec_options").Columns(
			"template_id", "label", "value", "price_factor", "sort_order", "status",
		)
		for _, opt := range options {
			if opt == nil {
				continue
			}
			priceFactor := opt.PriceFactor
			if priceFactor == "" {
				priceFactor = "1"
			}
			status := opt.Status
			if status == SpecOptionStatusKeep {
				status = 1
				if st, ok := oldByID[opt.Id]; ok {
					status = st
				} else if st, ok := oldByValue[opt.Value]; ok {
					status = st
				}
			}
			ib = ib.Values(templateID, opt.Label, opt.Value, priceFactor, opt.SortOrder, status)
		}

		sqlStr, args, err := ib.SQL()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sqlStr, args...); err != nil {
			return err
		}
		return nil
	}) == nil
}

// DeleteSpecOption 硬删除单个规格选项（spec_options 表无 deleted_at 字段）。
func (r *SpecRepoImpl) DeleteSpecOption(ctx context.Context, id int64) bool {
	if id <= 0 {
		return false
	}
	db := pgq.Delete("spec_options").Where(pgq.Expr("id = ?", id))
	return postgres.HardDelete(globals.DB.Pool, ctx, db)
}

// SpecPriceFactor 一个 select 型规格选项的加价系数。
type SpecPriceFactor struct {
	SpecCode    string // 规格模板 code，对应下单 specs 里的 key
	Value       string // 选项值，对应下单 specs 里的 value
	PriceFactor string // 加价系数，numeric(10,4)，默认 1
}

// FindPriceFactorsByProduct 取某商品下全部启用规格选项的加价系数。
//
// 一条 join 查询，不随规格模板数量增长 —— 按 template_id 逐个查 spec_options
// 会在计价里变成 N+1，而计价是**每条购物车行**都要调一次的。
func (r *SpecRepoImpl) FindPriceFactorsByProduct(ctx context.Context, productID int64) []SpecPriceFactor {
	out := []SpecPriceFactor{}
	if productID <= 0 {
		return out
	}
	const q = `SELECT t.code, o.value, COALESCE(o.price_factor, 1)
	           FROM spec_options o
	           JOIN spec_templates t ON t.id = o.template_id
	           WHERE t.product_id = $1 AND t.status = 1 AND o.status = 1
	             AND t.deleted_at IS NULL`
	rows, err := globals.DB.Pool.Query(ctx, q, productID)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var f SpecPriceFactor
		if err := rows.Scan(&f.SpecCode, &f.Value, &f.PriceFactor); err != nil {
			return out
		}
		out = append(out, f)
	}
	return out
}
