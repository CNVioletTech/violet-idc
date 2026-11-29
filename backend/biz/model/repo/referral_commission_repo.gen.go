// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/referral_commission.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 referral_commission_repo.go 文件（如果不存在）
//   2. 定义 ReferralCommissionRepo 接口并嵌入 ReferralCommissionRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 referral_commission_repo.go 中实现该方法，接收者为 (*ReferralCommissionRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ReferralCommissionRepo interface {
//       ReferralCommissionRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ReferralCommissionWithRelations, error)  // 自定义方法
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

type ReferralCommissionFindListReq struct {
	Page            int32   `db:"page" json:"page"`
	Limit           int32   `db:"limit" json:"limit"`
	CommissionNo    *string `db:"commission_no" json:"commission_no"`
	ReferrerUserId  *int64  `db:"referrer_user_id" json:"referrer_user_id"`
	RefereeTenantId *int64  `db:"referee_tenant_id" json:"referee_tenant_id"`
	OrderId         *int64  `db:"order_id" json:"order_id"`
	OrderAmount     *string `db:"order_amount" json:"order_amount"`
	Rate            *string `db:"rate" json:"rate"`
	Amount          *string `db:"amount" json:"amount"`
	Status          *int32  `db:"status" json:"status"`
	SettledAt       *int64  `db:"settled_at" json:"settled_at"`
	Remark          *string `db:"remark" json:"remark"`
}

type ReferralCommissionFindListResp struct {
	List  []entity.ReferralCommission `db:"list" json:"list"`
	Count int64                       `db:"count" json:"count"`
}

// ReferralCommissionRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 referral_commission_repo.go 中的 ReferralCommissionRepo 接口
type ReferralCommissionRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ReferralCommission
	FindList(ctx context.Context, req *ReferralCommissionFindListReq) *ReferralCommissionFindListResp
	Create(ctx context.Context, referralCommission *entity.ReferralCommission) bool
	Update(ctx context.Context, referralCommission *entity.ReferralCommission) bool
	Delete(ctx context.Context, id int64) bool
}

// ReferralCommissionRepoImpl 仓储实现
type ReferralCommissionRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ReferralCommissionRepoImpl) FindByID(ctx context.Context, id int64) *entity.ReferralCommission {
	sb := pgq.Select("*").From("referral_commissions")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.ReferralCommission](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ReferralCommissionRepoImpl) FindList(ctx context.Context, req *ReferralCommissionFindListReq) *ReferralCommissionFindListResp {
	sb := pgq.Select("*").From("referral_commissions")
	countSb := pgq.Select("COUNT(*)").From("referral_commissions")
	if req.CommissionNo != nil && *req.CommissionNo != "" {
		sb = sb.Where(pgq.Expr("commission_no ILIKE ?", "%"+*req.CommissionNo+"%"))
		countSb = countSb.Where(pgq.Expr("commission_no ILIKE ?", "%"+*req.CommissionNo+"%"))
	}
	if req.ReferrerUserId != nil {
		sb = sb.Where(pgq.Expr("referrer_user_id = ?", *req.ReferrerUserId))
		countSb = countSb.Where(pgq.Expr("referrer_user_id = ?", *req.ReferrerUserId))
	}
	if req.RefereeTenantId != nil {
		sb = sb.Where(pgq.Expr("referee_tenant_id = ?", *req.RefereeTenantId))
		countSb = countSb.Where(pgq.Expr("referee_tenant_id = ?", *req.RefereeTenantId))
	}
	if req.OrderId != nil {
		sb = sb.Where(pgq.Expr("order_id = ?", *req.OrderId))
		countSb = countSb.Where(pgq.Expr("order_id = ?", *req.OrderId))
	}
	if req.OrderAmount != nil && *req.OrderAmount != "" {
		sb = sb.Where(pgq.Expr("order_amount::text ILIKE ?", "%"+*req.OrderAmount+"%"))
		countSb = countSb.Where(pgq.Expr("order_amount::text ILIKE ?", "%"+*req.OrderAmount+"%"))
	}
	if req.Rate != nil && *req.Rate != "" {
		sb = sb.Where(pgq.Expr("rate::text ILIKE ?", "%"+*req.Rate+"%"))
		countSb = countSb.Where(pgq.Expr("rate::text ILIKE ?", "%"+*req.Rate+"%"))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.SettledAt != nil {
		sb = sb.Where(pgq.Expr("settled_at = ?", *req.SettledAt))
		countSb = countSb.Where(pgq.Expr("settled_at = ?", *req.SettledAt))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ReferralCommissionFindListResp{List: []entity.ReferralCommission{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ReferralCommissionFindListResp{List: []entity.ReferralCommission{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ReferralCommission](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ReferralCommissionFindListResp{List: []entity.ReferralCommission{}, Count: total}
	}
	return &ReferralCommissionFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ReferralCommissionRepoImpl) Create(ctx context.Context, referralCommission *entity.ReferralCommission) bool {
	req := referralCommission
	ib := pgq.Insert("referral_commissions").Columns(
		"commission_no", "referrer_user_id", "referee_tenant_id", "order_id", "order_amount", "rate", "amount", "status", "settled_at", "remark",
	).Values(
		req.CommissionNo, req.ReferrerUserId, req.RefereeTenantId, req.OrderId, req.OrderAmount, req.Rate, req.Amount, req.Status, req.SettledAt, req.Remark,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ReferralCommission])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ReferralCommissionRepoImpl) Update(ctx context.Context, referralCommission *entity.ReferralCommission) bool {
	req := referralCommission
	ub := pgq.Update("referral_commissions")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("commission_no", req.CommissionNo)
	ub = ub.Set("referrer_user_id", req.ReferrerUserId)
	ub = ub.Set("referee_tenant_id", req.RefereeTenantId)
	ub = ub.Set("order_id", req.OrderId)
	ub = ub.Set("order_amount", req.OrderAmount)
	ub = ub.Set("rate", req.Rate)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("settled_at", req.SettledAt)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ReferralCommission](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ReferralCommissionRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("referral_commissions")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
