// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/spec_template.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 spec_template_repo.go 文件（如果不存在）
//   2. 定义 SpecTemplateRepo 接口并嵌入 SpecTemplateRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 spec_template_repo.go 中实现该方法，接收者为 (*SpecTemplateRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type SpecTemplateRepo interface {
//       SpecTemplateRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*SpecTemplateWithRelations, error)  // 自定义方法
//   }

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

type SpecTemplateFindListReq struct {
	Page         int32   `db:"page" json:"page"`
	Limit        int32   `db:"limit" json:"limit"`
	ProductId    *int64  `db:"product_id" json:"product_id"`
	Name         *string `db:"name" json:"name"`
	Code         *string `db:"code" json:"code"`
	InputType    *string `db:"input_type" json:"input_type"`
	Unit         *string `db:"unit" json:"unit"`
	Required     *bool   `db:"required" json:"required"`
	MinValue     *string `db:"min_value" json:"min_value"`
	MaxValue     *string `db:"max_value" json:"max_value"`
	Step         *string `db:"step" json:"step"`
	DefaultValue *string `db:"default_value" json:"default_value"`
	SortOrder    *int32  `db:"sort_order" json:"sort_order"`
	Status       *int32  `db:"status" json:"status"`
}

type SpecTemplateFindListResp struct {
	List  []entity.SpecTemplate `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// SpecTemplateRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 spec_template_repo.go 中的 SpecTemplateRepo 接口
type SpecTemplateRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.SpecTemplate
	FindList(ctx context.Context, req *SpecTemplateFindListReq) *SpecTemplateFindListResp
	Create(ctx context.Context, specTemplate *entity.SpecTemplate) bool
	Update(ctx context.Context, specTemplate *entity.SpecTemplate) bool
	Delete(ctx context.Context, id int64) bool
}

// SpecTemplateRepoImpl 仓储实现
type SpecTemplateRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *SpecTemplateRepoImpl) FindByID(ctx context.Context, id int64) *entity.SpecTemplate {
	sb := pgq.Select("*").From("spec_templates")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.SpecTemplate](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *SpecTemplateRepoImpl) FindList(ctx context.Context, req *SpecTemplateFindListReq) *SpecTemplateFindListResp {
	sb := pgq.Select("*").From("spec_templates")
	countSb := pgq.Select("COUNT(*)").From("spec_templates")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", *req.ProductId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Code != nil && *req.Code != "" {
		sb = sb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Code+"%"))
		countSb = countSb.Where(pgq.Expr("code ILIKE ?", "%"+*req.Code+"%"))
	}
	if req.InputType != nil && *req.InputType != "" {
		sb = sb.Where(pgq.Expr("input_type ILIKE ?", "%"+*req.InputType+"%"))
		countSb = countSb.Where(pgq.Expr("input_type ILIKE ?", "%"+*req.InputType+"%"))
	}
	if req.Unit != nil && *req.Unit != "" {
		sb = sb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
		countSb = countSb.Where(pgq.Expr("unit ILIKE ?", "%"+*req.Unit+"%"))
	}
	if req.Required != nil {
		sb = sb.Where(pgq.Expr("required = ?", *req.Required))
		countSb = countSb.Where(pgq.Expr("required = ?", *req.Required))
	}
	if req.MinValue != nil && *req.MinValue != "" {
		sb = sb.Where(pgq.Expr("min_value::text ILIKE ?", "%"+*req.MinValue+"%"))
		countSb = countSb.Where(pgq.Expr("min_value::text ILIKE ?", "%"+*req.MinValue+"%"))
	}
	if req.MaxValue != nil && *req.MaxValue != "" {
		sb = sb.Where(pgq.Expr("max_value::text ILIKE ?", "%"+*req.MaxValue+"%"))
		countSb = countSb.Where(pgq.Expr("max_value::text ILIKE ?", "%"+*req.MaxValue+"%"))
	}
	if req.Step != nil && *req.Step != "" {
		sb = sb.Where(pgq.Expr("step::text ILIKE ?", "%"+*req.Step+"%"))
		countSb = countSb.Where(pgq.Expr("step::text ILIKE ?", "%"+*req.Step+"%"))
	}
	if req.DefaultValue != nil && *req.DefaultValue != "" {
		sb = sb.Where(pgq.Expr("default_value ILIKE ?", "%"+*req.DefaultValue+"%"))
		countSb = countSb.Where(pgq.Expr("default_value ILIKE ?", "%"+*req.DefaultValue+"%"))
	}
	if req.SortOrder != nil {
		sb = sb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
		countSb = countSb.Where(pgq.Expr("sort_order = ?", *req.SortOrder))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &SpecTemplateFindListResp{List: []entity.SpecTemplate{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &SpecTemplateFindListResp{List: []entity.SpecTemplate{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.SpecTemplate](ctx, globals.DB.Pool, sb)
	if !ok {
		return &SpecTemplateFindListResp{List: []entity.SpecTemplate{}, Count: total}
	}
	return &SpecTemplateFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *SpecTemplateRepoImpl) Create(ctx context.Context, specTemplate *entity.SpecTemplate) bool {
	req := specTemplate
	ib := pgq.Insert("spec_templates").Columns(
		"product_id", "name", "code", "input_type", "unit", "required", "min_value", "max_value", "step", "default_value", "sort_order", "status",
	).Values(
		req.ProductId, req.Name, req.Code, req.InputType, req.Unit, req.Required, req.MinValue, req.MaxValue, req.Step, req.DefaultValue, req.SortOrder, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.SpecTemplate])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *SpecTemplateRepoImpl) Update(ctx context.Context, specTemplate *entity.SpecTemplate) bool {
	req := specTemplate
	ub := pgq.Update("spec_templates")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("product_id", req.ProductId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("code", req.Code)
	ub = ub.Set("input_type", req.InputType)
	ub = ub.Set("unit", req.Unit)
	ub = ub.Set("required", req.Required)
	ub = ub.Set("min_value", req.MinValue)
	ub = ub.Set("max_value", req.MaxValue)
	ub = ub.Set("step", req.Step)
	ub = ub.Set("default_value", req.DefaultValue)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.SpecTemplate](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *SpecTemplateRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("spec_templates")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
