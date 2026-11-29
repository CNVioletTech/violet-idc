// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/asset_transaction.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 asset_transaction_repo.go 文件（如果不存在）
//   2. 定义 AssetTransactionRepo 接口并嵌入 AssetTransactionRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 asset_transaction_repo.go 中实现该方法，接收者为 (*AssetTransactionRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type AssetTransactionRepo interface {
//       AssetTransactionRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*AssetTransactionWithRelations, error)  // 自定义方法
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

type AssetTransactionFindListReq struct {
	Page          int32   `db:"page" json:"page"`
	Limit         int32   `db:"limit" json:"limit"`
	AccountId     *int64  `db:"account_id" json:"account_id"`
	Type          *string `db:"type" json:"type"`
	Amount        *string `db:"amount" json:"amount"`
	BalanceBefore *string `db:"balance_before" json:"balance_before"`
	BalanceAfter  *string `db:"balance_after" json:"balance_after"`
	RelatedType   *string `db:"related_type" json:"related_type"`
	RelatedId     *int64  `db:"related_id" json:"related_id"`
	Description   *string `db:"description" json:"description"`
	OperatorId    *int64  `db:"operator_id" json:"operator_id"`
}

type AssetTransactionFindListResp struct {
	List  []entity.AssetTransaction `db:"list" json:"list"`
	Count int64                     `db:"count" json:"count"`
}

// AssetTransactionRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 asset_transaction_repo.go 中的 AssetTransactionRepo 接口
type AssetTransactionRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.AssetTransaction
	FindList(ctx context.Context, req *AssetTransactionFindListReq) *AssetTransactionFindListResp
	Create(ctx context.Context, assetTransaction *entity.AssetTransaction) bool
	Update(ctx context.Context, assetTransaction *entity.AssetTransaction) bool
	Delete(ctx context.Context, id int64) bool
}

// AssetTransactionRepoImpl 仓储实现
type AssetTransactionRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *AssetTransactionRepoImpl) FindByID(ctx context.Context, id int64) *entity.AssetTransaction {
	sb := pgq.Select("*").From("asset_transactions")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.AssetTransaction](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *AssetTransactionRepoImpl) FindList(ctx context.Context, req *AssetTransactionFindListReq) *AssetTransactionFindListResp {
	sb := pgq.Select("*").From("asset_transactions")
	countSb := pgq.Select("COUNT(*)").From("asset_transactions")
	if req.AccountId != nil {
		sb = sb.Where(pgq.Expr("account_id = ?", *req.AccountId))
		countSb = countSb.Where(pgq.Expr("account_id = ?", *req.AccountId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.BalanceBefore != nil && *req.BalanceBefore != "" {
		sb = sb.Where(pgq.Expr("balance_before::text ILIKE ?", "%"+*req.BalanceBefore+"%"))
		countSb = countSb.Where(pgq.Expr("balance_before::text ILIKE ?", "%"+*req.BalanceBefore+"%"))
	}
	if req.BalanceAfter != nil && *req.BalanceAfter != "" {
		sb = sb.Where(pgq.Expr("balance_after::text ILIKE ?", "%"+*req.BalanceAfter+"%"))
		countSb = countSb.Where(pgq.Expr("balance_after::text ILIKE ?", "%"+*req.BalanceAfter+"%"))
	}
	if req.RelatedType != nil && *req.RelatedType != "" {
		sb = sb.Where(pgq.Expr("related_type ILIKE ?", "%"+*req.RelatedType+"%"))
		countSb = countSb.Where(pgq.Expr("related_type ILIKE ?", "%"+*req.RelatedType+"%"))
	}
	if req.RelatedId != nil {
		sb = sb.Where(pgq.Expr("related_id = ?", *req.RelatedId))
		countSb = countSb.Where(pgq.Expr("related_id = ?", *req.RelatedId))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.OperatorId != nil {
		sb = sb.Where(pgq.Expr("operator_id = ?", *req.OperatorId))
		countSb = countSb.Where(pgq.Expr("operator_id = ?", *req.OperatorId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AssetTransactionFindListResp{List: []entity.AssetTransaction{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &AssetTransactionFindListResp{List: []entity.AssetTransaction{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.AssetTransaction](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AssetTransactionFindListResp{List: []entity.AssetTransaction{}, Count: total}
	}
	return &AssetTransactionFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *AssetTransactionRepoImpl) Create(ctx context.Context, assetTransaction *entity.AssetTransaction) bool {
	req := assetTransaction
	ib := pgq.Insert("asset_transactions").Columns(
		"account_id", "type", "amount", "balance_before", "balance_after", "related_type", "related_id", "description", "operator_id",
	).Values(
		req.AccountId, req.Type, req.Amount, req.BalanceBefore, req.BalanceAfter, req.RelatedType, req.RelatedId, req.Description, req.OperatorId,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.AssetTransaction])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *AssetTransactionRepoImpl) Update(ctx context.Context, assetTransaction *entity.AssetTransaction) bool {
	req := assetTransaction
	ub := pgq.Update("asset_transactions")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("account_id", req.AccountId)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("balance_before", req.BalanceBefore)
	ub = ub.Set("balance_after", req.BalanceAfter)
	ub = ub.Set("related_type", req.RelatedType)
	ub = ub.Set("related_id", req.RelatedId)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("operator_id", req.OperatorId)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.AssetTransaction](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *AssetTransactionRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("asset_transactions")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
