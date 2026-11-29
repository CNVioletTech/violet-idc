// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/referral.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 referral_repo.go 文件（如果不存在）
//   2. 定义 ReferralRepo 接口并嵌入 ReferralRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 referral_repo.go 中实现该方法，接收者为 (*ReferralRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ReferralRepo interface {
//       ReferralRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ReferralWithRelations, error)  // 自定义方法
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

type ReferralFindListReq struct {
	Page           int32  `db:"page" json:"page"`
	Limit          int32  `db:"limit" json:"limit"`
	ReferrerUserId *int64 `db:"referrer_user_id" json:"referrer_user_id"`
}

type ReferralFindListResp struct {
	List  []entity.Referral `db:"list" json:"list"`
	Count int64             `db:"count" json:"count"`
}

// ReferralRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 referral_repo.go 中的 ReferralRepo 接口
type ReferralRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Referral
	FindByRefereeUserId(ctx context.Context, refereeUserId int64) *entity.Referral
	FindList(ctx context.Context, req *ReferralFindListReq) *ReferralFindListResp
	Create(ctx context.Context, referral *entity.Referral) bool
	Update(ctx context.Context, referral *entity.Referral) bool
	Delete(ctx context.Context, id int64) bool
}

// ReferralRepoImpl 仓储实现
type ReferralRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ReferralRepoImpl) FindByID(ctx context.Context, id int64) *entity.Referral {
	sb := pgq.Select("*").From("referrals")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Referral](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByRefereeUserId 根据 referee_user_id 查询单条记录
func (r *ReferralRepoImpl) FindByRefereeUserId(ctx context.Context, refereeUserId int64) *entity.Referral {
	sb := pgq.Select("*").From("referrals")
	sb = sb.Where(pgq.Expr("referee_user_id = ?", refereeUserId))
	result, ok := postgres.Get[entity.Referral](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ReferralRepoImpl) FindList(ctx context.Context, req *ReferralFindListReq) *ReferralFindListResp {
	sb := pgq.Select("*").From("referrals")
	countSb := pgq.Select("COUNT(*)").From("referrals")
	if req.ReferrerUserId != nil {
		sb = sb.Where(pgq.Expr("referrer_user_id = ?", *req.ReferrerUserId))
		countSb = countSb.Where(pgq.Expr("referrer_user_id = ?", *req.ReferrerUserId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ReferralFindListResp{List: []entity.Referral{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ReferralFindListResp{List: []entity.Referral{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Referral](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ReferralFindListResp{List: []entity.Referral{}, Count: total}
	}
	return &ReferralFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ReferralRepoImpl) Create(ctx context.Context, referral *entity.Referral) bool {
	req := referral
	ib := pgq.Insert("referrals").Columns(
		"referrer_user_id", "referee_user_id",
	).Values(
		req.ReferrerUserId, req.RefereeUserId,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Referral])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ReferralRepoImpl) Update(ctx context.Context, referral *entity.Referral) bool {
	req := referral
	ub := pgq.Update("referrals")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("referrer_user_id", req.ReferrerUserId)
	ub = ub.Set("referee_user_id", req.RefereeUserId)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Referral](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ReferralRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("referrals")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
