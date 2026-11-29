// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/asset_account.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 asset_account_repo.go 文件（如果不存在）
//   2. 定义 AssetAccountRepo 接口并嵌入 AssetAccountRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 asset_account_repo.go 中实现该方法，接收者为 (*AssetAccountRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type AssetAccountRepo interface {
//       AssetAccountRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*AssetAccountWithRelations, error)  // 自定义方法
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

type AssetAccountFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	TenantId       *int64  `db:"tenant_id" json:"tenant_id"`
	Type           *string `db:"type" json:"type"`
	Currency       *string `db:"currency" json:"currency"`
	Name           *string `db:"name" json:"name"`
	Balance        *string `db:"balance" json:"balance"`
	FrozenAmount   *string `db:"frozen_amount" json:"frozen_amount"`
	TotalRecharged *string `db:"total_recharged" json:"total_recharged"`
	TotalConsumed  *string `db:"total_consumed" json:"total_consumed"`
	CreditLimit    *string `db:"credit_limit" json:"credit_limit"`
	Priority       *int32  `db:"priority" json:"priority"`
	Status         *int32  `db:"status" json:"status"`
	ExpiresAt      *int64  `db:"expires_at" json:"expires_at"`
}

type AssetAccountFindListResp struct {
	List  []entity.AssetAccount `db:"list" json:"list"`
	Count int64                 `db:"count" json:"count"`
}

// AssetAccountRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 asset_account_repo.go 中的 AssetAccountRepo 接口
type AssetAccountRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.AssetAccount
	FindList(ctx context.Context, req *AssetAccountFindListReq) *AssetAccountFindListResp
	Create(ctx context.Context, assetAccount *entity.AssetAccount) bool
	Update(ctx context.Context, assetAccount *entity.AssetAccount) bool
	Delete(ctx context.Context, id int64) bool
}

// AssetAccountRepoImpl 仓储实现
type AssetAccountRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *AssetAccountRepoImpl) FindByID(ctx context.Context, id int64) *entity.AssetAccount {
	sb := pgq.Select("*").From("asset_accounts")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.AssetAccount](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *AssetAccountRepoImpl) FindList(ctx context.Context, req *AssetAccountFindListReq) *AssetAccountFindListResp {
	sb := pgq.Select("*").From("asset_accounts")
	countSb := pgq.Select("COUNT(*)").From("asset_accounts")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Currency != nil && *req.Currency != "" {
		sb = sb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
		countSb = countSb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Balance != nil && *req.Balance != "" {
		sb = sb.Where(pgq.Expr("balance::text ILIKE ?", "%"+*req.Balance+"%"))
		countSb = countSb.Where(pgq.Expr("balance::text ILIKE ?", "%"+*req.Balance+"%"))
	}
	if req.FrozenAmount != nil && *req.FrozenAmount != "" {
		sb = sb.Where(pgq.Expr("frozen_amount::text ILIKE ?", "%"+*req.FrozenAmount+"%"))
		countSb = countSb.Where(pgq.Expr("frozen_amount::text ILIKE ?", "%"+*req.FrozenAmount+"%"))
	}
	if req.TotalRecharged != nil && *req.TotalRecharged != "" {
		sb = sb.Where(pgq.Expr("total_recharged::text ILIKE ?", "%"+*req.TotalRecharged+"%"))
		countSb = countSb.Where(pgq.Expr("total_recharged::text ILIKE ?", "%"+*req.TotalRecharged+"%"))
	}
	if req.TotalConsumed != nil && *req.TotalConsumed != "" {
		sb = sb.Where(pgq.Expr("total_consumed::text ILIKE ?", "%"+*req.TotalConsumed+"%"))
		countSb = countSb.Where(pgq.Expr("total_consumed::text ILIKE ?", "%"+*req.TotalConsumed+"%"))
	}
	if req.CreditLimit != nil && *req.CreditLimit != "" {
		sb = sb.Where(pgq.Expr("credit_limit::text ILIKE ?", "%"+*req.CreditLimit+"%"))
		countSb = countSb.Where(pgq.Expr("credit_limit::text ILIKE ?", "%"+*req.CreditLimit+"%"))
	}
	if req.Priority != nil {
		sb = sb.Where(pgq.Expr("priority = ?", *req.Priority))
		countSb = countSb.Where(pgq.Expr("priority = ?", *req.Priority))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.ExpiresAt != nil {
		sb = sb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
		countSb = countSb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AssetAccountFindListResp{List: []entity.AssetAccount{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &AssetAccountFindListResp{List: []entity.AssetAccount{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.AssetAccount](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AssetAccountFindListResp{List: []entity.AssetAccount{}, Count: total}
	}
	return &AssetAccountFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *AssetAccountRepoImpl) Create(ctx context.Context, assetAccount *entity.AssetAccount) bool {
	req := assetAccount
	ib := pgq.Insert("asset_accounts").Columns(
		"tenant_id", "type", "currency", "name", "balance", "frozen_amount", "total_recharged", "total_consumed", "credit_limit", "priority", "status", "expires_at", "extra",
	).Values(
		req.TenantId, req.Type, req.Currency, req.Name, req.Balance, req.FrozenAmount, req.TotalRecharged, req.TotalConsumed, req.CreditLimit, req.Priority, req.Status, req.ExpiresAt, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.AssetAccount])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *AssetAccountRepoImpl) Update(ctx context.Context, assetAccount *entity.AssetAccount) bool {
	req := assetAccount
	ub := pgq.Update("asset_accounts")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("currency", req.Currency)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("balance", req.Balance)
	ub = ub.Set("frozen_amount", req.FrozenAmount)
	ub = ub.Set("total_recharged", req.TotalRecharged)
	ub = ub.Set("total_consumed", req.TotalConsumed)
	ub = ub.Set("credit_limit", req.CreditLimit)
	ub = ub.Set("priority", req.Priority)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("expires_at", req.ExpiresAt)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.AssetAccount](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *AssetAccountRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("asset_accounts")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
