// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/operation_record.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 operation_record_repo.go 文件（如果不存在）
//   2. 定义 OperationRecordRepo 接口并嵌入 OperationRecordRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 operation_record_repo.go 中实现该方法，接收者为 (*OperationRecordRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type OperationRecordRepo interface {
//       OperationRecordRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*OperationRecordWithRelations, error)  // 自定义方法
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

type OperationRecordFindListReq struct {
	Page          int32   `db:"page" json:"page"`
	Limit         int32   `db:"limit" json:"limit"`
	UserId        *int64  `db:"user_id" json:"user_id"`
	Module        *string `db:"module" json:"module"`
	Description   *string `db:"description" json:"description"`
	Url           *string `db:"url" json:"url"`
	RequestMethod *string `db:"request_method" json:"request_method"`
	Method        *string `db:"method" json:"method"`
	Params        *string `db:"params" json:"params"`
	Result        *string `db:"result" json:"result"`
	Error         *string `db:"error" json:"error"`
	Comments      *string `db:"comments" json:"comments"`
	SpendTime     *int32  `db:"spend_time" json:"spend_time"`
	Os            *string `db:"os" json:"os"`
	Device        *string `db:"device" json:"device"`
	Browser       *string `db:"browser" json:"browser"`
	Ip            *string `db:"ip" json:"ip"`
	Status        *int32  `db:"status" json:"status"`
	TenantId      *int64  `db:"tenant_id" json:"tenant_id"`
}

type OperationRecordFindListResp struct {
	List  []entity.OperationRecord `db:"list" json:"list"`
	Count int64                    `db:"count" json:"count"`
}

// OperationRecordRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 operation_record_repo.go 中的 OperationRecordRepo 接口
type OperationRecordRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.OperationRecord
	FindList(ctx context.Context, req *OperationRecordFindListReq) *OperationRecordFindListResp
	Create(ctx context.Context, operationRecord *entity.OperationRecord) bool
	Update(ctx context.Context, operationRecord *entity.OperationRecord) bool
	Delete(ctx context.Context, id int64) bool
}

// OperationRecordRepoImpl 仓储实现
type OperationRecordRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *OperationRecordRepoImpl) FindByID(ctx context.Context, id int64) *entity.OperationRecord {
	sb := pgq.Select("*").From("operation_records")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.OperationRecord](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *OperationRecordRepoImpl) FindList(ctx context.Context, req *OperationRecordFindListReq) *OperationRecordFindListResp {
	sb := pgq.Select("*").From("operation_records")
	countSb := pgq.Select("COUNT(*)").From("operation_records")
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.Module != nil && *req.Module != "" {
		sb = sb.Where(pgq.Expr("module ILIKE ?", "%"+*req.Module+"%"))
		countSb = countSb.Where(pgq.Expr("module ILIKE ?", "%"+*req.Module+"%"))
	}
	if req.Description != nil && *req.Description != "" {
		sb = sb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
		countSb = countSb.Where(pgq.Expr("description ILIKE ?", "%"+*req.Description+"%"))
	}
	if req.Url != nil && *req.Url != "" {
		sb = sb.Where(pgq.Expr("url ILIKE ?", "%"+*req.Url+"%"))
		countSb = countSb.Where(pgq.Expr("url ILIKE ?", "%"+*req.Url+"%"))
	}
	if req.RequestMethod != nil && *req.RequestMethod != "" {
		sb = sb.Where(pgq.Expr("request_method ILIKE ?", "%"+*req.RequestMethod+"%"))
		countSb = countSb.Where(pgq.Expr("request_method ILIKE ?", "%"+*req.RequestMethod+"%"))
	}
	if req.Method != nil && *req.Method != "" {
		sb = sb.Where(pgq.Expr("method ILIKE ?", "%"+*req.Method+"%"))
		countSb = countSb.Where(pgq.Expr("method ILIKE ?", "%"+*req.Method+"%"))
	}
	if req.Params != nil && *req.Params != "" {
		sb = sb.Where(pgq.Expr("params ILIKE ?", "%"+*req.Params+"%"))
		countSb = countSb.Where(pgq.Expr("params ILIKE ?", "%"+*req.Params+"%"))
	}
	if req.Result != nil && *req.Result != "" {
		sb = sb.Where(pgq.Expr("result ILIKE ?", "%"+*req.Result+"%"))
		countSb = countSb.Where(pgq.Expr("result ILIKE ?", "%"+*req.Result+"%"))
	}
	if req.Error != nil && *req.Error != "" {
		sb = sb.Where(pgq.Expr("error ILIKE ?", "%"+*req.Error+"%"))
		countSb = countSb.Where(pgq.Expr("error ILIKE ?", "%"+*req.Error+"%"))
	}
	if req.Comments != nil && *req.Comments != "" {
		sb = sb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
		countSb = countSb.Where(pgq.Expr("comments ILIKE ?", "%"+*req.Comments+"%"))
	}
	if req.SpendTime != nil {
		sb = sb.Where(pgq.Expr("spend_time = ?", *req.SpendTime))
		countSb = countSb.Where(pgq.Expr("spend_time = ?", *req.SpendTime))
	}
	if req.Os != nil && *req.Os != "" {
		sb = sb.Where(pgq.Expr("os ILIKE ?", "%"+*req.Os+"%"))
		countSb = countSb.Where(pgq.Expr("os ILIKE ?", "%"+*req.Os+"%"))
	}
	if req.Device != nil && *req.Device != "" {
		sb = sb.Where(pgq.Expr("device ILIKE ?", "%"+*req.Device+"%"))
		countSb = countSb.Where(pgq.Expr("device ILIKE ?", "%"+*req.Device+"%"))
	}
	if req.Browser != nil && *req.Browser != "" {
		sb = sb.Where(pgq.Expr("browser ILIKE ?", "%"+*req.Browser+"%"))
		countSb = countSb.Where(pgq.Expr("browser ILIKE ?", "%"+*req.Browser+"%"))
	}
	if req.Ip != nil && *req.Ip != "" {
		sb = sb.Where(pgq.Expr("ip ILIKE ?", "%"+*req.Ip+"%"))
		countSb = countSb.Where(pgq.Expr("ip ILIKE ?", "%"+*req.Ip+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &OperationRecordFindListResp{List: []entity.OperationRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &OperationRecordFindListResp{List: []entity.OperationRecord{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.OperationRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &OperationRecordFindListResp{List: []entity.OperationRecord{}, Count: total}
	}
	return &OperationRecordFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *OperationRecordRepoImpl) Create(ctx context.Context, operationRecord *entity.OperationRecord) bool {
	req := operationRecord
	ib := pgq.Insert("operation_records").Columns(
		"user_id", "module", "description", "url", "request_method", "method", "params", "result", "error", "comments", "spend_time", "os", "device", "browser", "ip", "status", "tenant_id",
	).Values(
		req.UserId, req.Module, req.Description, req.Url, req.RequestMethod, req.Method, req.Params, req.Result, req.Error, req.Comments, req.SpendTime, req.Os, req.Device, req.Browser, req.Ip, req.Status, req.TenantId,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.OperationRecord])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *OperationRecordRepoImpl) Update(ctx context.Context, operationRecord *entity.OperationRecord) bool {
	req := operationRecord
	ub := pgq.Update("operation_records")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("module", req.Module)
	ub = ub.Set("description", req.Description)
	ub = ub.Set("url", req.Url)
	ub = ub.Set("request_method", req.RequestMethod)
	ub = ub.Set("method", req.Method)
	ub = ub.Set("params", req.Params)
	ub = ub.Set("result", req.Result)
	ub = ub.Set("error", req.Error)
	ub = ub.Set("comments", req.Comments)
	ub = ub.Set("spend_time", req.SpendTime)
	ub = ub.Set("os", req.Os)
	ub = ub.Set("device", req.Device)
	ub = ub.Set("browser", req.Browser)
	ub = ub.Set("ip", req.Ip)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.OperationRecord](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *OperationRecordRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("operation_records")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
