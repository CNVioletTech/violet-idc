// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/transaction_record.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 transaction_record_repo.go 文件（如果不存在）
//   2. 定义 TransactionRecordRepo 接口并嵌入 TransactionRecordRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 transaction_record_repo.go 中实现该方法，接收者为 (*TransactionRecordRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type TransactionRecordRepo interface {
//       TransactionRecordRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*TransactionRecordWithRelations, error)  // 自定义方法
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

type TransactionRecordFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	TenantId       *int64  `db:"tenant_id" json:"tenant_id"`
	Type           *string `db:"type" json:"type"`
	Amount         *string `db:"amount" json:"amount"`
	PaymentId      *int64  `db:"payment_id" json:"payment_id"`
	AssetAccountId *int64  `db:"asset_account_id" json:"asset_account_id"`
	RelatedType    *string `db:"related_type" json:"related_type"`
	RelatedId      *int64  `db:"related_id" json:"related_id"`
	Description    *string `db:"description" json:"description"`
	OperatorId     *int64  `db:"operator_id" json:"operator_id"`
	IpAddress      *string `db:"ip_address" json:"ip_address"`
}

type TransactionRecordFindListResp struct {
	List  []entity.TransactionRecord `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// TransactionRecordRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 transaction_record_repo.go 中的 TransactionRecordRepo 接口
type TransactionRecordRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.TransactionRecord
	FindList(ctx context.Context, req *TransactionRecordFindListReq) *TransactionRecordFindListResp
	Create(ctx context.Context, transactionRecord *entity.TransactionRecord) bool
	Update(ctx context.Context, transactionRecord *entity.TransactionRecord) bool
	Delete(ctx context.Context, id int64) bool
}

// TransactionRecordRepoImpl 仓储实现
type TransactionRecordRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *TransactionRecordRepoImpl) FindByID(ctx context.Context, id int64) *entity.TransactionRecord {
	sb := pgq.Select("*").From("transaction_records")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.TransactionRecord](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *TransactionRecordRepoImpl) FindList(ctx context.Context, req *TransactionRecordFindListReq) *TransactionRecordFindListResp {
	sb := pgq.Select("*").From("transaction_records")
	countSb := pgq.Select("COUNT(*)").From("transaction_records")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
		countSb = countSb.Where(pgq.Expr("type ILIKE ?", "%"+*req.Type+"%"))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.PaymentId != nil {
		sb = sb.Where(pgq.Expr("payment_id = ?", *req.PaymentId))
		countSb = countSb.Where(pgq.Expr("payment_id = ?", *req.PaymentId))
	}
	if req.AssetAccountId != nil {
		sb = sb.Where(pgq.Expr("asset_account_id = ?", *req.AssetAccountId))
		countSb = countSb.Where(pgq.Expr("asset_account_id = ?", *req.AssetAccountId))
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
	if req.IpAddress != nil && *req.IpAddress != "" {
		sb = sb.Where(pgq.Expr("ip_address ILIKE ?", "%"+*req.IpAddress+"%"))
		countSb = countSb.Where(pgq.Expr("ip_address ILIKE ?", "%"+*req.IpAddress+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &TransactionRecordFindListResp{List: []entity.TransactionRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &TransactionRecordFindListResp{List: []entity.TransactionRecord{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.TransactionRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &TransactionRecordFindListResp{List: []entity.TransactionRecord{}, Count: total}
	}
	return &TransactionRecordFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *TransactionRecordRepoImpl) Create(ctx context.Context, transactionRecord *entity.TransactionRecord) bool {
	req := transactionRecord
	ib := pgq.Insert("transaction_records").Columns(
		"tenant_id", "type", "amount", "payment_id", "asset_account_id", "related_type", "related_id", "description", "operator_id", "ip_address",
	).Values(
		req.TenantId, req.Type, req.Amount, req.PaymentId, req.AssetAccountId, req.RelatedType, req.RelatedId, req.Description, req.OperatorId, req.IpAddress,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.TransactionRecord])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *TransactionRecordRepoImpl) Update(ctx context.Context, transactionRecord *entity.TransactionRecord) bool {
	req := transactionRecord
	ub := pgq.Update("transaction_records")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("payment_id", req.PaymentId)
	ub = ub.Set("asset_account_id", req.AssetAccountId)
	ub = ub.Set("related_type", req.RelatedType)
	ub = ub.Set("related_id", req.RelatedId)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("operator_id", req.OperatorId)
	ub = ub.Set("ip_address", req.IpAddress)
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.TransactionRecord](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *TransactionRecordRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("transaction_records")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
