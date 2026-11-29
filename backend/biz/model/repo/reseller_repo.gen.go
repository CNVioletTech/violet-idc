// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/reseller.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 reseller_repo.go 文件（如果不存在）
//   2. 定义 ResellerRepo 接口并嵌入 ResellerRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 reseller_repo.go 中实现该方法，接收者为 (*ResellerRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ResellerRepo interface {
//       ResellerRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ResellerWithRelations, error)  // 自定义方法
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

type ResellerFindListReq struct {
	Page         int32   `db:"page" json:"page"`
	Limit        int32   `db:"limit" json:"limit"`
	ResellerNo   *string `db:"reseller_no" json:"reseller_no"`
	LevelId      *int64  `db:"level_id" json:"level_id"`
	Status       *int32  `db:"status" json:"status"`
	RejectReason *string `db:"reject_reason" json:"reject_reason"`
	ApprovedAt   *int64  `db:"approved_at" json:"approved_at"`
}

type ResellerFindListResp struct {
	List  []entity.Reseller `db:"list" json:"list"`
	Count int64             `db:"count" json:"count"`
}

// ResellerRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 reseller_repo.go 中的 ResellerRepo 接口
type ResellerRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Reseller
	FindByTenantId(ctx context.Context, tenantId int64) *entity.Reseller
	FindList(ctx context.Context, req *ResellerFindListReq) *ResellerFindListResp
	Create(ctx context.Context, reseller *entity.Reseller) bool
	Update(ctx context.Context, reseller *entity.Reseller) bool
	Delete(ctx context.Context, id int64) bool
}

// ResellerRepoImpl 仓储实现
type ResellerRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ResellerRepoImpl) FindByID(ctx context.Context, id int64) *entity.Reseller {
	sb := pgq.Select("*").From("resellers")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Reseller](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByTenantId 根据 tenant_id 查询单条记录
func (r *ResellerRepoImpl) FindByTenantId(ctx context.Context, tenantId int64) *entity.Reseller {
	sb := pgq.Select("*").From("resellers")
	sb = sb.Where(pgq.Expr("tenant_id = ?", tenantId))
	result, ok := postgres.Get[entity.Reseller](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ResellerRepoImpl) FindList(ctx context.Context, req *ResellerFindListReq) *ResellerFindListResp {
	sb := pgq.Select("*").From("resellers")
	countSb := pgq.Select("COUNT(*)").From("resellers")
	if req.ResellerNo != nil && *req.ResellerNo != "" {
		sb = sb.Where(pgq.Expr("reseller_no ILIKE ?", "%"+*req.ResellerNo+"%"))
		countSb = countSb.Where(pgq.Expr("reseller_no ILIKE ?", "%"+*req.ResellerNo+"%"))
	}
	if req.LevelId != nil {
		sb = sb.Where(pgq.Expr("level_id = ?", *req.LevelId))
		countSb = countSb.Where(pgq.Expr("level_id = ?", *req.LevelId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.RejectReason != nil && *req.RejectReason != "" {
		sb = sb.Where(pgq.Expr("reject_reason ILIKE ?", "%"+*req.RejectReason+"%"))
		countSb = countSb.Where(pgq.Expr("reject_reason ILIKE ?", "%"+*req.RejectReason+"%"))
	}
	if req.ApprovedAt != nil {
		sb = sb.Where(pgq.Expr("approved_at = ?", *req.ApprovedAt))
		countSb = countSb.Where(pgq.Expr("approved_at = ?", *req.ApprovedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ResellerFindListResp{List: []entity.Reseller{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ResellerFindListResp{List: []entity.Reseller{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Reseller](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ResellerFindListResp{List: []entity.Reseller{}, Count: total}
	}
	return &ResellerFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ResellerRepoImpl) Create(ctx context.Context, reseller *entity.Reseller) bool {
	req := reseller
	ib := pgq.Insert("resellers").Columns(
		"reseller_no", "tenant_id", "level_id", "status", "company_info", "reject_reason", "approved_at",
	).Values(
		req.ResellerNo, req.TenantId, req.LevelId, req.Status, req.CompanyInfo, req.RejectReason, req.ApprovedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Reseller])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ResellerRepoImpl) Update(ctx context.Context, reseller *entity.Reseller) bool {
	req := reseller
	ub := pgq.Update("resellers")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("reseller_no", req.ResellerNo)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("level_id", req.LevelId)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("company_info", req.CompanyInfo)
	ub = ub.Set("reject_reason", req.RejectReason)
	ub = ub.Set("approved_at", req.ApprovedAt)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Reseller](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ResellerRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("resellers")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}

type ResellerLevelFindListReq struct {
	Page     int32   `db:"page" json:"page"`
	Limit    int32   `db:"limit" json:"limit"`
	Name     *string `db:"name" json:"name"`
	Discount *string `db:"discount" json:"discount"`
	Remark   *string `db:"remark" json:"remark"`
	Status   *int32  `db:"status" json:"status"`
}

type ResellerLevelFindListResp struct {
	List  []entity.ResellerLevel `db:"list" json:"list"`
	Count int64                  `db:"count" json:"count"`
}

// ResellerLevelRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 reseller_level_repo.go 中的 ResellerLevelRepo 接口
type ResellerLevelRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ResellerLevel
	FindList(ctx context.Context, req *ResellerLevelFindListReq) *ResellerLevelFindListResp
	Create(ctx context.Context, resellerLevel *entity.ResellerLevel) bool
	Update(ctx context.Context, resellerLevel *entity.ResellerLevel) bool
	Delete(ctx context.Context, id int64) bool
}

// ResellerLevelRepoImpl 仓储实现
type ResellerLevelRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ResellerLevelRepoImpl) FindByID(ctx context.Context, id int64) *entity.ResellerLevel {
	sb := pgq.Select("*").From("reseller_levels")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.ResellerLevel](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ResellerLevelRepoImpl) FindList(ctx context.Context, req *ResellerLevelFindListReq) *ResellerLevelFindListResp {
	sb := pgq.Select("*").From("reseller_levels")
	countSb := pgq.Select("COUNT(*)").From("reseller_levels")
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Discount != nil && *req.Discount != "" {
		sb = sb.Where(pgq.Expr("discount::text ILIKE ?", "%"+*req.Discount+"%"))
		countSb = countSb.Where(pgq.Expr("discount::text ILIKE ?", "%"+*req.Discount+"%"))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ResellerLevelFindListResp{List: []entity.ResellerLevel{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ResellerLevelFindListResp{List: []entity.ResellerLevel{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ResellerLevel](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ResellerLevelFindListResp{List: []entity.ResellerLevel{}, Count: total}
	}
	return &ResellerLevelFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ResellerLevelRepoImpl) Create(ctx context.Context, resellerLevel *entity.ResellerLevel) bool {
	req := resellerLevel
	ib := pgq.Insert("reseller_levels").Columns(
		"name", "discount", "remark", "status",
	).Values(
		req.Name, req.Discount, req.Remark, req.Status,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ResellerLevel])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ResellerLevelRepoImpl) Update(ctx context.Context, resellerLevel *entity.ResellerLevel) bool {
	req := resellerLevel
	ub := pgq.Update("reseller_levels")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("name", req.Name)
	ub = ub.Set("discount", req.Discount)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ResellerLevel](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ResellerLevelRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("reseller_levels")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
