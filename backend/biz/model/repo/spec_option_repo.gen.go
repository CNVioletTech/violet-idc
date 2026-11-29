// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/spec_option.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 spec_option_repo.go 文件（如果不存在）
//   2. 定义 SpecOptionRepo 接口并嵌入 SpecOptionRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 spec_option_repo.go 中实现该方法，接收者为 (*SpecOptionRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type SpecOptionRepo interface {
//       SpecOptionRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*SpecOptionWithRelations, error)  // 自定义方法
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

type SpecOptionFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	TemplateId  *int64  `db:"template_id" json:"template_id"`
	Label       *string `db:"label" json:"label"`
	Value       *string `db:"value" json:"value"`
	PriceFactor *string `db:"price_factor" json:"price_factor"`
	SortOrder   *int32  `db:"sort_order" json:"sort_order"`
	Status      *int32  `db:"status" json:"status"`
}

type SpecOptionFindListResp struct {
	List  []entity.SpecOption `db:"list" json:"list"`
	Count int64               `db:"count" json:"count"`
}

// SpecOptionRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 spec_option_repo.go 中的 SpecOptionRepo 接口
type SpecOptionRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.SpecOption
	FindList(ctx context.Context, req *SpecOptionFindListReq) *SpecOptionFindListResp
	Create(ctx context.Context, specOption *entity.SpecOption) bool
	Update(ctx context.Context, specOption *entity.SpecOption) bool
	Delete(ctx context.Context, id int64) bool
}

// SpecOptionRepoImpl 仓储实现
type SpecOptionRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *SpecOptionRepoImpl) FindByID(ctx context.Context, id int64) *entity.SpecOption {
	sb := pgq.Select("*").From("spec_options")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.SpecOption](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *SpecOptionRepoImpl) FindList(ctx context.Context, req *SpecOptionFindListReq) *SpecOptionFindListResp {
	sb := pgq.Select("*").From("spec_options")
	countSb := pgq.Select("COUNT(*)").From("spec_options")
	if req.TemplateId != nil {
		sb = sb.Where(pgq.Expr("template_id = ?", *req.TemplateId))
		countSb = countSb.Where(pgq.Expr("template_id = ?", *req.TemplateId))
	}
	if req.Label != nil && *req.Label != "" {
		sb = sb.Where(pgq.Expr("label ILIKE ?", "%"+*req.Label+"%"))
		countSb = countSb.Where(pgq.Expr("label ILIKE ?", "%"+*req.Label+"%"))
	}
	if req.Value != nil && *req.Value != "" {
		sb = sb.Where(pgq.Expr("value ILIKE ?", "%"+*req.Value+"%"))
		countSb = countSb.Where(pgq.Expr("value ILIKE ?", "%"+*req.Value+"%"))
	}
	if req.PriceFactor != nil && *req.PriceFactor != "" {
		sb = sb.Where(pgq.Expr("price_factor::text ILIKE ?", "%"+*req.PriceFactor+"%"))
		countSb = countSb.Where(pgq.Expr("price_factor::text ILIKE ?", "%"+*req.PriceFactor+"%"))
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
		return &SpecOptionFindListResp{List: []entity.SpecOption{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &SpecOptionFindListResp{List: []entity.SpecOption{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.SpecOption](ctx, globals.DB.Pool, sb)
	if !ok {
		return &SpecOptionFindListResp{List: []entity.SpecOption{}, Count: total}
	}
	return &SpecOptionFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *SpecOptionRepoImpl) Create(ctx context.Context, specOption *entity.SpecOption) bool {
	req := specOption
	ib := pgq.Insert("spec_options").Columns(
		"template_id", "label", "value", "price_factor", "sort_order", "status",
	).Values(
		req.TemplateId, req.Label, req.Value, req.PriceFactor, req.SortOrder, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.SpecOption])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *SpecOptionRepoImpl) Update(ctx context.Context, specOption *entity.SpecOption) bool {
	req := specOption
	ub := pgq.Update("spec_options")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("template_id", req.TemplateId)
	ub = ub.Set("label", req.Label)
	ub = ub.Set("value", req.Value)
	ub = ub.Set("price_factor", req.PriceFactor)
	ub = ub.Set("sort_order", req.SortOrder)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.SpecOption](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *SpecOptionRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("spec_options")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
