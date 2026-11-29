// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/real.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 real_repo.go 文件（如果不存在）
//   2. 定义 RealRepo 接口并嵌入 RealRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 real_repo.go 中实现该方法，接收者为 (*RealRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 已跳过的方法（已在 real_repo.go 中实现）:
//   - FindByUserID
//
// 示例:
//   type RealRepo interface {
//       RealRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*RealWithRelations, error)  // 自定义方法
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

type RealFindListReq struct {
	Page    int32   `db:"page" json:"page"`
	Limit   int32   `db:"limit" json:"limit"`
	RUserId *int64  `db:"r_user_id" json:"r_user_id"`
	RName   *string `db:"r_name" json:"r_name"`
	RKyc    *string `db:"r_kyc" json:"r_kyc"`
	RTimes  *int32  `db:"r_times" json:"r_times"`
	RStatus *bool   `db:"r_status" json:"r_status"`
}

type RealFindListResp struct {
	List  []entity.Real `db:"list" json:"list"`
	Count int64         `db:"count" json:"count"`
}

// RealRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 real_repo.go 中的 RealRepo 接口
type RealRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Real
	FindList(ctx context.Context, req *RealFindListReq) *RealFindListResp
	Create(ctx context.Context, real *entity.Real) bool
	Update(ctx context.Context, real *entity.Real) bool
	Delete(ctx context.Context, id int64) bool
}

// RealRepoImpl 仓储实现
type RealRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *RealRepoImpl) FindByID(ctx context.Context, id int64) *entity.Real {
	sb := pgq.Select("*").From("real")
	sb = sb.Where(pgq.Expr("r_id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Real](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *RealRepoImpl) FindList(ctx context.Context, req *RealFindListReq) *RealFindListResp {
	sb := pgq.Select("*").From("real")
	countSb := pgq.Select("COUNT(*)").From("real")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.RUserId != nil {
		sb = sb.Where(pgq.Expr("r_user_id = ?", *req.RUserId))
		countSb = countSb.Where(pgq.Expr("r_user_id = ?", *req.RUserId))
	}
	if req.RName != nil && *req.RName != "" {
		sb = sb.Where(pgq.Expr("r_name ILIKE ?", "%"+*req.RName+"%"))
		countSb = countSb.Where(pgq.Expr("r_name ILIKE ?", "%"+*req.RName+"%"))
	}
	if req.RTimes != nil {
		sb = sb.Where(pgq.Expr("r_times = ?", *req.RTimes))
		countSb = countSb.Where(pgq.Expr("r_times = ?", *req.RTimes))
	}
	if req.RStatus != nil {
		sb = sb.Where(pgq.Expr("r_status = ?", *req.RStatus))
		countSb = countSb.Where(pgq.Expr("r_status = ?", *req.RStatus))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &RealFindListResp{List: []entity.Real{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &RealFindListResp{List: []entity.Real{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("r_id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Real](ctx, globals.DB.Pool, sb)
	if !ok {
		return &RealFindListResp{List: []entity.Real{}, Count: total}
	}
	return &RealFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *RealRepoImpl) Create(ctx context.Context, real *entity.Real) bool {
	req := real
	ib := pgq.Insert("real").Columns(
		"r_user_id", "r_name", "r_kyc", "r_times", "r_status",
	).Values(
		req.RUserId, req.RName, req.RKyc, req.RTimes, req.RStatus,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Real])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *RealRepoImpl) Update(ctx context.Context, real *entity.Real) bool {
	req := real
	ub := pgq.Update("real")
	ub = ub.Where(pgq.Expr("r_id = ?", req.RId))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("r_user_id", req.RUserId)
	ub = ub.Set("r_name", req.RName)
	ub = ub.Set("r_kyc", req.RKyc)
	ub = ub.Set("r_times", req.RTimes)
	ub = ub.Set("r_status", req.RStatus)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Real](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *RealRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("real")
	ub = ub.Where(pgq.Expr("r_id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
