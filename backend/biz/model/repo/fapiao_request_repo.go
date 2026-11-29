// FapiaoRequest 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"
	"errors"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5/pgconn"
)

// FapiaoRequestRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type FapiaoRequestRepo interface {
	FapiaoRequestRepoBase // 嵌入 fapiao_request_repo.gen.go 中自动生成的 CRUD 方法

	// CreateChecked 插入并返回原始错误（用于区分唯一键冲突）
	CreateChecked(ctx context.Context, req *entity.FapiaoRequest) error
}

// NewFapiaoRequestRepo 返回默认的仓储实现
// 实现来自 fapiao_request_repo.gen.go
func NewFapiaoRequestRepo() FapiaoRequestRepo {
	return &FapiaoRequestRepoImpl{}
}

// 验证 FapiaoRequestRepoImpl 实现了 FapiaoRequestRepo 接口
var _ FapiaoRequestRepo = (*FapiaoRequestRepoImpl)(nil)

// ============ 自定义方法实现 ============

// 在此处添加自定义方法的实现
// 示例:
//
// import (
//     "context"
//
//     "Printf/backend_template/biz/model/entity"
// )
//
// type FapiaoRequestWithRelations struct {
//     FapiaoRequest entity.FapiaoRequest
//     Relations []Related
// }
//
// func (r *FapiaoRequestRepoImpl) FindWithRelations(ctx context.Context, id int64) (*FapiaoRequestWithRelations, error) {
//     // 你的自定义实现
//     return nil, nil
// }

// CreateChecked 插入开票申请并把数据库错误原样返回。
//
// 生成的 Create 只回 bool，唯一键冲突和连接错误在调用方眼里长得一模一样；
// 而「一张账单只允许一个有效申请」的唯一保证正是库上的部分唯一索引
// uk_fapiao_requests_invoice_active（service 层那次 COUNT 是先查后插、并发必穿透），
// 所以这条路径必须能把 23505 分辨出来，才能回「已申请」而不是「创建失败」。
func (r *FapiaoRequestRepoImpl) CreateChecked(ctx context.Context, req *entity.FapiaoRequest) error {
	ib := pgq.Insert("fapiao_requests").Columns(
		"request_no", "tenant_id", "user_id", "invoice_id", "invoice_no", "fapiao_type",
		"amount", "title_snapshot", "status", "reject_reason", "file_url",
		"express_company", "express_no", "remark", "issued_at",
	).Values(
		req.RequestNo, req.TenantId, req.UserId, req.InvoiceId, req.InvoiceNo, req.FapiaoType,
		req.Amount, req.TitleSnapshot, req.Status, req.RejectReason, req.FileUrl,
		req.ExpressCompany, req.ExpressNo, req.Remark, req.IssuedAt,
	)
	sqlStr, args, err := ib.SQL()
	if err != nil {
		return err
	}
	_, err = globals.DB.Pool.Exec(ctx, sqlStr, args...)
	return err
}

// IsUniqueViolation 判断错误是否为 PostgreSQL 唯一键冲突（SQLSTATE 23505）。
func IsUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) {
		return pgErr.Code == "23505"
	}
	return false
}
