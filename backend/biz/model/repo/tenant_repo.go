// Tenant 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/henvic/pgq"
)

// TenantRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type TenantRepo interface {
	TenantRepoBase // 嵌入 tenant_repo.gen.go 中自动生成的 CRUD 方法

	// UpdateStatus 更新租户状态 (1正常 2冻结 3欠费 4注销)
	UpdateStatus(ctx context.Context, id int64, status int16) bool

	// UpdateRealName 提交/更新实名认证信息
	UpdateRealName(ctx context.Context, t *entity.Tenant) bool

	// CountByUserId 统计租户数量(忽略软删除)
	CountByUserId(ctx context.Context, userId int64) int64
}

// NewTenantRepo 返回默认的仓储实现
// 实现来自 tenant_repo.gen.go
func NewTenantRepo() TenantRepo {
	return &TenantRepoImpl{}
}

// 验证 TenantRepoImpl 实现了 TenantRepo 接口
var _ TenantRepo = (*TenantRepoImpl)(nil)

// ============ 自定义方法实现 ============

// UpdateStatus 仅更新状态字段
func (r *TenantRepoImpl) UpdateStatus(ctx context.Context, id int64, status int16) bool {
	ub := pgq.Update("tenants").
		Set("status", status).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// UpdateRealName 更新实名认证相关字段
func (r *TenantRepoImpl) UpdateRealName(ctx context.Context, t *entity.Tenant) bool {
	ub := pgq.Update("tenants").
		Set("type", t.Type).
		Set("real_name_status", t.RealNameStatus).
		Set("real_name_info", t.RealNameInfo).
		Set("contact_phone", t.ContactPhone).
		Set("contact_email", t.ContactEmail).
		Set("extra", t.Extra).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", t.Id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// CountByUserId 统计指定 user_id 已存在租户数量(忽略软删除)
func (r *TenantRepoImpl) CountByUserId(ctx context.Context, userId int64) int64 {
	sb := pgq.Select("COUNT(*)").From("tenants").
		Where(pgq.Expr("user_id = ?", userId)).
		Where(pgq.Expr("deleted_at IS NULL"))
	sqlStr, args, err := sb.SQL()
	if err != nil {
		return 0
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}

// ResolveTenantFilter 把管理端列表里的「user_id / tenant_id」两个筛选合成一个 tenant_id。
//
// 大多数业务表（invoices/payments/refunds/service_instances/transaction_records）
// 只有 tenant_id 没有 user_id；proto 里声明的 user_id 之前在这些列表里全是死参数——
// 传了也不筛。uk_tenants_user_id 是唯一索引，一个用户至多一个租户，反查后直接当 tenant_id 用。
//
// 返回 empty=true 表示筛选无法命中任何行（user_id 非法、没有对应租户、或与 tenant_id 指向
// 不同租户），调用方应直接返回空集而不是退回全量——"筛不到"绝不能看起来像"没筛"。
func ResolveTenantFilter(ctx context.Context, userId, tenantId *int64) (resolved *int64, empty bool) {
	if userId == nil || *userId == 0 {
		return tenantId, false
	}
	if *userId < 0 {
		return nil, true
	}
	t := NewTenantRepo().FindByUserId(ctx, *userId)
	if t == nil {
		return nil, true
	}
	if tenantId != nil && *tenantId != t.Id {
		return nil, true
	}
	id := t.Id
	return &id, false
}
