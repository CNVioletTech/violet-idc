// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/tenant.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 tenant_repo.go 文件（如果不存在）
//   2. 定义 TenantRepo 接口并嵌入 TenantRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 tenant_repo.go 中实现该方法，接收者为 (*TenantRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type TenantRepo interface {
//       TenantRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*TenantWithRelations, error)  // 自定义方法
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

type TenantFindListReq struct {
	Page                  int32   `db:"page" json:"page"`
	Limit                 int32   `db:"limit" json:"limit"`
	Name                  *string `db:"name" json:"name"`
	Type                  *int32  `db:"type" json:"type"`
	Status                *int32  `db:"status" json:"status"`
	RealNameStatus        *int32  `db:"real_name_status" json:"real_name_status"`
	ContactEmail          *string `db:"contact_email" json:"contact_email"`
	ContactPhone          *string `db:"contact_phone" json:"contact_phone"`
	CreditLimit           *string `db:"credit_limit" json:"credit_limit"`
	BalanceAlertThreshold *string `db:"balance_alert_threshold" json:"balance_alert_threshold"`
	Remark                *string `db:"remark" json:"remark"`
	CompanyName           *string `db:"company_name" json:"company_name"`
	Currency              *string `db:"currency" json:"currency"`
	BillingCycleDay       *int32  `db:"billing_cycle_day" json:"billing_cycle_day"`
	TaxId                 *string `db:"tax_id" json:"tax_id"`
	Level                 *int32  `db:"level" json:"level"`
	TotalSpent            *string `db:"total_spent" json:"total_spent"`
	SalesAdminId          *int64  `db:"sales_admin_id" json:"sales_admin_id"`
	GroupId               *int64  `db:"group_id" json:"group_id"`
}

type TenantFindListResp struct {
	List  []entity.Tenant `db:"list" json:"list"`
	Count int64           `db:"count" json:"count"`
}

// TenantRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 tenant_repo.go 中的 TenantRepo 接口
type TenantRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.Tenant
	FindByUserId(ctx context.Context, userId int64) *entity.Tenant
	FindList(ctx context.Context, req *TenantFindListReq) *TenantFindListResp
	Create(ctx context.Context, tenant *entity.Tenant) bool
	Update(ctx context.Context, tenant *entity.Tenant) bool
	Delete(ctx context.Context, id int64) bool
}

// TenantRepoImpl 仓储实现
type TenantRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *TenantRepoImpl) FindByID(ctx context.Context, id int64) *entity.Tenant {
	sb := pgq.Select("*").From("tenants")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Tenant](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindByUserId 根据 user_id 查询单条记录
func (r *TenantRepoImpl) FindByUserId(ctx context.Context, userId int64) *entity.Tenant {
	sb := pgq.Select("*").From("tenants")
	sb = sb.Where(pgq.Expr("user_id = ?", userId))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.Tenant](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *TenantRepoImpl) FindList(ctx context.Context, req *TenantFindListReq) *TenantFindListResp {
	sb := pgq.Select("*").From("tenants")
	countSb := pgq.Select("COUNT(*)").From("tenants")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Type != nil {
		sb = sb.Where(pgq.Expr("type = ?", *req.Type))
		countSb = countSb.Where(pgq.Expr("type = ?", *req.Type))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.RealNameStatus != nil {
		sb = sb.Where(pgq.Expr("real_name_status = ?", *req.RealNameStatus))
		countSb = countSb.Where(pgq.Expr("real_name_status = ?", *req.RealNameStatus))
	}
	if req.ContactEmail != nil && *req.ContactEmail != "" {
		sb = sb.Where(pgq.Expr("contact_email ILIKE ?", "%"+*req.ContactEmail+"%"))
		countSb = countSb.Where(pgq.Expr("contact_email ILIKE ?", "%"+*req.ContactEmail+"%"))
	}
	if req.ContactPhone != nil && *req.ContactPhone != "" {
		sb = sb.Where(pgq.Expr("contact_phone ILIKE ?", "%"+*req.ContactPhone+"%"))
		countSb = countSb.Where(pgq.Expr("contact_phone ILIKE ?", "%"+*req.ContactPhone+"%"))
	}
	if req.CreditLimit != nil && *req.CreditLimit != "" {
		sb = sb.Where(pgq.Expr("credit_limit::text ILIKE ?", "%"+*req.CreditLimit+"%"))
		countSb = countSb.Where(pgq.Expr("credit_limit::text ILIKE ?", "%"+*req.CreditLimit+"%"))
	}
	if req.BalanceAlertThreshold != nil && *req.BalanceAlertThreshold != "" {
		sb = sb.Where(pgq.Expr("balance_alert_threshold::text ILIKE ?", "%"+*req.BalanceAlertThreshold+"%"))
		countSb = countSb.Where(pgq.Expr("balance_alert_threshold::text ILIKE ?", "%"+*req.BalanceAlertThreshold+"%"))
	}
	if req.Remark != nil && *req.Remark != "" {
		sb = sb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
		countSb = countSb.Where(pgq.Expr("remark ILIKE ?", "%"+*req.Remark+"%"))
	}
	if req.CompanyName != nil && *req.CompanyName != "" {
		sb = sb.Where(pgq.Expr("company_name ILIKE ?", "%"+*req.CompanyName+"%"))
		countSb = countSb.Where(pgq.Expr("company_name ILIKE ?", "%"+*req.CompanyName+"%"))
	}
	if req.Currency != nil && *req.Currency != "" {
		sb = sb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
		countSb = countSb.Where(pgq.Expr("currency ILIKE ?", "%"+*req.Currency+"%"))
	}
	if req.BillingCycleDay != nil {
		sb = sb.Where(pgq.Expr("billing_cycle_day = ?", *req.BillingCycleDay))
		countSb = countSb.Where(pgq.Expr("billing_cycle_day = ?", *req.BillingCycleDay))
	}
	if req.TaxId != nil && *req.TaxId != "" {
		sb = sb.Where(pgq.Expr("tax_id ILIKE ?", "%"+*req.TaxId+"%"))
		countSb = countSb.Where(pgq.Expr("tax_id ILIKE ?", "%"+*req.TaxId+"%"))
	}
	if req.Level != nil {
		sb = sb.Where(pgq.Expr("level = ?", *req.Level))
		countSb = countSb.Where(pgq.Expr("level = ?", *req.Level))
	}
	if req.TotalSpent != nil && *req.TotalSpent != "" {
		sb = sb.Where(pgq.Expr("total_spent::text ILIKE ?", "%"+*req.TotalSpent+"%"))
		countSb = countSb.Where(pgq.Expr("total_spent::text ILIKE ?", "%"+*req.TotalSpent+"%"))
	}
	if req.SalesAdminId != nil {
		sb = sb.Where(pgq.Expr("sales_admin_id = ?", *req.SalesAdminId))
		countSb = countSb.Where(pgq.Expr("sales_admin_id = ?", *req.SalesAdminId))
	}
	if req.GroupId != nil {
		sb = sb.Where(pgq.Expr("group_id = ?", *req.GroupId))
		countSb = countSb.Where(pgq.Expr("group_id = ?", *req.GroupId))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &TenantFindListResp{List: []entity.Tenant{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &TenantFindListResp{List: []entity.Tenant{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Tenant](ctx, globals.DB.Pool, sb)
	if !ok {
		return &TenantFindListResp{List: []entity.Tenant{}, Count: total}
	}
	return &TenantFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *TenantRepoImpl) Create(ctx context.Context, tenant *entity.Tenant) bool {
	req := tenant
	ib := pgq.Insert("tenants").Columns(
		"user_id", "name", "type", "status", "real_name_status", "real_name_info", "contact_email", "contact_phone", "credit_limit", "balance_alert_threshold", "remark", "extra", "company_name", "currency", "billing_cycle_day", "tax_id", "level", "total_spent",
	).Values(
		req.UserId, req.Name, req.Type, req.Status, req.RealNameStatus, req.RealNameInfo, req.ContactEmail, req.ContactPhone, req.CreditLimit, req.BalanceAlertThreshold, req.Remark, req.Extra, req.CompanyName, req.Currency, req.BillingCycleDay, req.TaxId, req.Level, req.TotalSpent,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Tenant])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *TenantRepoImpl) Update(ctx context.Context, tenant *entity.Tenant) bool {
	req := tenant
	ub := pgq.Update("tenants")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("user_id", req.UserId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("type", req.Type)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("real_name_status", req.RealNameStatus)
	ub = ub.Set("real_name_info", req.RealNameInfo)
	ub = ub.Set("contact_email", req.ContactEmail)
	ub = ub.Set("contact_phone", req.ContactPhone)
	ub = ub.Set("credit_limit", req.CreditLimit)
	ub = ub.Set("balance_alert_threshold", req.BalanceAlertThreshold)
	ub = ub.Set("remark", req.Remark)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("company_name", req.CompanyName)
	ub = ub.Set("currency", req.Currency)
	ub = ub.Set("billing_cycle_day", req.BillingCycleDay)
	ub = ub.Set("tax_id", req.TaxId)
	ub = ub.Set("level", req.Level)
	ub = ub.Set("total_spent", req.TotalSpent)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.Tenant](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *TenantRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("tenants")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
