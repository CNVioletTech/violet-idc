// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/tax_rate.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 tax_rate_repo.go 文件（如果不存在）
//   2. 定义 TaxRateRepo 接口并嵌入 TaxRateRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 tax_rate_repo.go 中实现该方法，接收者为 (*TaxRateRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type TaxRateRepo interface {
//       TaxRateRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*TaxRateWithRelations, error)  // 自定义方法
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

type TaxRateFindListReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	Name        *string `db:"name" json:"name"`
	Rate        *string `db:"rate" json:"rate"`
	IsInclusive *bool   `db:"is_inclusive" json:"is_inclusive"`
	Status      *int32  `db:"status" json:"status"`
	Remark      *string `db:"remark" json:"remark"`
}

type TaxRateFindListResp struct {
	List  []entity.TaxRate `db:"list" json:"list"`
	Count int64            `db:"count" json:"count"`
}

// TaxRateRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 tax_rate_repo.go 中的 TaxRateRepo 接口
type TaxRateRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.TaxRate
	FindList(ctx context.Context, req *TaxRateFindListReq) *TaxRateFindListResp
	Create(ctx context.Context, taxRate *entity.TaxRate) bool
	Update(ctx context.Context, taxRate *entity.TaxRate) bool
	Delete(ctx context.Context, id int64) bool
}

// TaxRateRepoImpl 仓储实现
type TaxRateRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *TaxRateRepoImpl) FindByID(ctx context.Context, id int64) *entity.TaxRate {
	sb := pgq.Select("*").From("tax_rates")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.TaxRate](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *TaxRateRepoImpl) FindList(ctx context.Context, req *TaxRateFindListReq) *TaxRateFindListResp {
	sb := pgq.Select("*").From("tax_rates")
	countSb := pgq.Select("COUNT(*)").From("tax_rates")
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Rate != nil && *req.Rate != "" {
		sb = sb.Where(pgq.Expr("rate::text ILIKE ?", "%"+*req.Rate+"%"))
		countSb = countSb.Where(pgq.Expr("rate::text ILIKE ?", "%"+*req.Rate+"%"))
	}
	if req.IsInclusive != nil {
		sb = sb.Where(pgq.Expr("is_inclusive = ?", *req.IsInclusive))
		countSb = countSb.Where(pgq.Expr("is_inclusive = ?", *req.IsInclusive))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &TaxRateFindListResp{List: []entity.TaxRate{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &TaxRateFindListResp{List: []entity.TaxRate{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.TaxRate](ctx, globals.DB.Pool, sb)
	if !ok {
		return &TaxRateFindListResp{List: []entity.TaxRate{}, Count: total}
	}
	return &TaxRateFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *TaxRateRepoImpl) Create(ctx context.Context, taxRate *entity.TaxRate) bool {
	req := taxRate
	ib := pgq.Insert("tax_rates").Columns(
		"name", "rate", "is_inclusive", "status", "remark",
	).Values(
		req.Name, req.Rate, req.IsInclusive, req.Status, req.Remark,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.TaxRate])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *TaxRateRepoImpl) Update(ctx context.Context, taxRate *entity.TaxRate) bool {
	req := taxRate
	ub := pgq.Update("tax_rates")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("name", req.Name)
	ub = ub.Set("rate", req.Rate)
	ub = ub.Set("is_inclusive", req.IsInclusive)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.TaxRate](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *TaxRateRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("tax_rates")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
