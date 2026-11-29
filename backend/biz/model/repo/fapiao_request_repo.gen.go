// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/fapiao_request.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 fapiao_request_repo.go 文件（如果不存在）
//   2. 定义 FapiaoRequestRepo 接口并嵌入 FapiaoRequestRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 fapiao_request_repo.go 中实现该方法，接收者为 (*FapiaoRequestRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type FapiaoRequestRepo interface {
//       FapiaoRequestRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*FapiaoRequestWithRelations, error)  // 自定义方法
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

type FapiaoRequestFindListReq struct {
	Page           int32   `db:"page" json:"page"`
	Limit          int32   `db:"limit" json:"limit"`
	RequestNo      *string `db:"request_no" json:"request_no"`
	TenantId       *int64  `db:"tenant_id" json:"tenant_id"`
	UserId         *int64  `db:"user_id" json:"user_id"`
	InvoiceId      *int64  `db:"invoice_id" json:"invoice_id"`
	InvoiceNo      *string `db:"invoice_no" json:"invoice_no"`
	FapiaoType     *int32  `db:"fapiao_type" json:"fapiao_type"`
	Amount         *string `db:"amount" json:"amount"`
	Status         *int32  `db:"status" json:"status"`
	RejectReason   *string `db:"reject_reason" json:"reject_reason"`
	FileUrl        *string `db:"file_url" json:"file_url"`
	ExpressCompany *string `db:"express_company" json:"express_company"`
	ExpressNo      *string `db:"express_no" json:"express_no"`
	Remark         *string `db:"remark" json:"remark"`
	IssuedAt       *int64  `db:"issued_at" json:"issued_at"`
}

type FapiaoRequestFindListResp struct {
	List  []entity.FapiaoRequest `db:"list" json:"list"`
	Count int64                  `db:"count" json:"count"`
}

// FapiaoRequestRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 fapiao_request_repo.go 中的 FapiaoRequestRepo 接口
type FapiaoRequestRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.FapiaoRequest
	FindList(ctx context.Context, req *FapiaoRequestFindListReq) *FapiaoRequestFindListResp
	Create(ctx context.Context, fapiaoRequest *entity.FapiaoRequest) bool
	Update(ctx context.Context, fapiaoRequest *entity.FapiaoRequest) bool
	Delete(ctx context.Context, id int64) bool
}

// FapiaoRequestRepoImpl 仓储实现
type FapiaoRequestRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *FapiaoRequestRepoImpl) FindByID(ctx context.Context, id int64) *entity.FapiaoRequest {
	sb := pgq.Select("*").From("fapiao_requests")
	sb = sb.Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.FapiaoRequest](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *FapiaoRequestRepoImpl) FindList(ctx context.Context, req *FapiaoRequestFindListReq) *FapiaoRequestFindListResp {
	sb := pgq.Select("*").From("fapiao_requests")
	countSb := pgq.Select("COUNT(*)").From("fapiao_requests")
	if req.RequestNo != nil && *req.RequestNo != "" {
		sb = sb.Where(pgq.Expr("request_no ILIKE ?", "%"+*req.RequestNo+"%"))
		countSb = countSb.Where(pgq.Expr("request_no ILIKE ?", "%"+*req.RequestNo+"%"))
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.UserId != nil {
		sb = sb.Where(pgq.Expr("user_id = ?", *req.UserId))
		countSb = countSb.Where(pgq.Expr("user_id = ?", *req.UserId))
	}
	if req.InvoiceId != nil {
		sb = sb.Where(pgq.Expr("invoice_id = ?", *req.InvoiceId))
		countSb = countSb.Where(pgq.Expr("invoice_id = ?", *req.InvoiceId))
	}
	if req.InvoiceNo != nil && *req.InvoiceNo != "" {
		sb = sb.Where(pgq.Expr("invoice_no ILIKE ?", "%"+*req.InvoiceNo+"%"))
		countSb = countSb.Where(pgq.Expr("invoice_no ILIKE ?", "%"+*req.InvoiceNo+"%"))
	}
	if req.FapiaoType != nil {
		sb = sb.Where(pgq.Expr("fapiao_type = ?", *req.FapiaoType))
		countSb = countSb.Where(pgq.Expr("fapiao_type = ?", *req.FapiaoType))
	}
	if req.Amount != nil && *req.Amount != "" {
		sb = sb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
		countSb = countSb.Where(pgq.Expr("amount::text ILIKE ?", "%"+*req.Amount+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.RejectReason != nil && *req.RejectReason != "" {
		sb = sb.Where(pgq.Expr("reject_reason ILIKE ?", "%"+*req.RejectReason+"%"))
		countSb = countSb.Where(pgq.Expr("reject_reason ILIKE ?", "%"+*req.RejectReason+"%"))
	}
	if req.FileUrl != nil && *req.FileUrl != "" {
		sb = sb.Where(pgq.Expr("file_url ILIKE ?", "%"+*req.FileUrl+"%"))
		countSb = countSb.Where(pgq.Expr("file_url ILIKE ?", "%"+*req.FileUrl+"%"))
	}
	if req.ExpressCompany != nil && *req.ExpressCompany != "" {
		sb = sb.Where(pgq.Expr("express_company ILIKE ?", "%"+*req.ExpressCompany+"%"))
		countSb = countSb.Where(pgq.Expr("express_company ILIKE ?", "%"+*req.ExpressCompany+"%"))
	}
	if req.ExpressNo != nil && *req.ExpressNo != "" {
		sb = sb.Where(pgq.Expr("express_no ILIKE ?", "%"+*req.ExpressNo+"%"))
		countSb = countSb.Where(pgq.Expr("express_no ILIKE ?", "%"+*req.ExpressNo+"%"))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}
	if req.IssuedAt != nil {
		sb = sb.Where(pgq.Expr("issued_at = ?", *req.IssuedAt))
		countSb = countSb.Where(pgq.Expr("issued_at = ?", *req.IssuedAt))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &FapiaoRequestFindListResp{List: []entity.FapiaoRequest{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &FapiaoRequestFindListResp{List: []entity.FapiaoRequest{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.FapiaoRequest](ctx, globals.DB.Pool, sb)
	if !ok {
		return &FapiaoRequestFindListResp{List: []entity.FapiaoRequest{}, Count: total}
	}
	return &FapiaoRequestFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *FapiaoRequestRepoImpl) Create(ctx context.Context, fapiaoRequest *entity.FapiaoRequest) bool {
	req := fapiaoRequest
	ib := pgq.Insert("fapiao_requests").Columns(
		"request_no", "tenant_id", "user_id", "invoice_id", "invoice_no", "fapiao_type", "amount", "title_snapshot", "status", "reject_reason", "file_url", "express_company", "express_no", "remark", "issued_at",
	).Values(
		req.RequestNo, req.TenantId, req.UserId, req.InvoiceId, req.InvoiceNo, req.FapiaoType, req.Amount, req.TitleSnapshot, req.Status, req.RejectReason, req.FileUrl, req.ExpressCompany, req.ExpressNo, req.Remark, req.IssuedAt,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.FapiaoRequest])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *FapiaoRequestRepoImpl) Update(ctx context.Context, fapiaoRequest *entity.FapiaoRequest) bool {
	req := fapiaoRequest
	ub := pgq.Update("fapiao_requests")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))

	ub = ub.Set("request_no", req.RequestNo)
	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("invoice_id", req.InvoiceId)
	ub = ub.Set("invoice_no", req.InvoiceNo)
	ub = ub.Set("fapiao_type", req.FapiaoType)
	ub = ub.Set("amount", req.Amount)
	ub = ub.Set("title_snapshot", req.TitleSnapshot)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("reject_reason", req.RejectReason)
	ub = ub.Set("file_url", req.FileUrl)
	ub = ub.Set("express_company", req.ExpressCompany)
	ub = ub.Set("express_no", req.ExpressNo)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("issued_at", req.IssuedAt)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.FapiaoRequest](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *FapiaoRequestRepoImpl) Delete(ctx context.Context, id int64) bool {
	db := pgq.Delete("fapiao_requests")
	db = db.Where(pgq.Expr("id = ?", id))
	ok := postgres.HardDelete(globals.DB.Pool, ctx, db)
	if !ok {
		return false
	}
	return true
}
