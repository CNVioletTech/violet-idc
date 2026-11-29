// 此文件由 protoc-gen-repo 自动生成，请勿手动修改
// 来源: idl/entity/service_instance.proto
//
// 本文件包含自动生成的基础仓储代码
// 如需添加自定义方法:
//   1. 创建 service_instance_repo.go 文件（如果不存在）
//   2. 定义 ServiceInstanceRepo 接口并嵌入 ServiceInstanceRepoBase
//   3. 在接口中添加自定义方法并实现
//
// 如需覆盖已生成的方法:
//   1. 在 service_instance_repo.go 中实现该方法，接收者为 (*ServiceInstanceRepoImpl)
//   2. 重新运行代码生成，该方法将自动被跳过
//
// 示例:
//   type ServiceInstanceRepo interface {
//       ServiceInstanceRepoBase  // 嵌入自动生成的方法
//       FindWithRelations(ctx, id) (*ServiceInstanceWithRelations, error)  // 自定义方法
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

type ServiceInstanceFindListReq struct {
	Page              int32   `db:"page" json:"page"`
	Limit             int32   `db:"limit" json:"limit"`
	TenantId          *int64  `db:"tenant_id" json:"tenant_id"`
	ProductId         *int64  `db:"product_id" json:"product_id"`
	DomainId          *int64  `db:"domain_id" json:"domain_id"`
	Name              *string `db:"name" json:"name"`
	Identifier        *string `db:"identifier" json:"identifier"`
	Status            *int32  `db:"status" json:"status"`
	BillingType       *string `db:"billing_type" json:"billing_type"`
	BillingCycle      *string `db:"billing_cycle" json:"billing_cycle"`
	PricingSnapshotId *int64  `db:"pricing_snapshot_id" json:"pricing_snapshot_id"`
	CurrentPrice      *string `db:"current_price" json:"current_price"`
	AutoRenew         *bool   `db:"auto_renew" json:"auto_renew"`
	PurchasedAt       *int64  `db:"purchased_at" json:"purchased_at"`
	ExpiresAt         *int64  `db:"expires_at" json:"expires_at"`
	NextBillingAt     *int64  `db:"next_billing_at" json:"next_billing_at"`
	CurrentCycleStart *int64  `db:"current_cycle_start" json:"current_cycle_start"`
	CurrentCycleEnd   *int64  `db:"current_cycle_end" json:"current_cycle_end"`
	BillingStatus     *string `db:"billing_status" json:"billing_status"`
	SuspendedAt       *int64  `db:"suspended_at" json:"suspended_at"`
	TerminatedAt      *int64  `db:"terminated_at" json:"terminated_at"`
	TerminationReason *string `db:"termination_reason" json:"termination_reason"`
	AdminNotes        *string `db:"admin_notes" json:"admin_notes"`
}

type ServiceInstanceFindListResp struct {
	List  []entity.ServiceInstance `db:"list" json:"list"`
	Count int64                    `db:"count" json:"count"`
}

// ServiceInstanceRepoBase 是自动生成的基础仓储接口
// 请勿直接实现此接口，应使用 service_instance_repo.go 中的 ServiceInstanceRepo 接口
type ServiceInstanceRepoBase interface {
	FindByID(ctx context.Context, id int64) *entity.ServiceInstance
	FindList(ctx context.Context, req *ServiceInstanceFindListReq) *ServiceInstanceFindListResp
	Create(ctx context.Context, serviceInstance *entity.ServiceInstance) bool
	Update(ctx context.Context, serviceInstance *entity.ServiceInstance) bool
	Delete(ctx context.Context, id int64) bool
}

// ServiceInstanceRepoImpl 仓储实现
type ServiceInstanceRepoImpl struct {
}

// FindByID 根据ID查询单条记录
func (r *ServiceInstanceRepoImpl) FindByID(ctx context.Context, id int64) *entity.ServiceInstance {
	sb := pgq.Select("*").From("service_instances")
	sb = sb.Where(pgq.Expr("id = ?", id))
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	result, ok := postgres.Get[entity.ServiceInstance](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// FindList 分页查询记录列表
func (r *ServiceInstanceRepoImpl) FindList(ctx context.Context, req *ServiceInstanceFindListReq) *ServiceInstanceFindListResp {
	sb := pgq.Select("*").From("service_instances")
	countSb := pgq.Select("COUNT(*)").From("service_instances")
	sb = sb.Where(pgq.Expr("deleted_at IS NULL"))
	countSb = countSb.Where(pgq.Expr("deleted_at IS NULL"))
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.ProductId != nil {
		sb = sb.Where(pgq.Expr("product_id = ?", *req.ProductId))
		countSb = countSb.Where(pgq.Expr("product_id = ?", *req.ProductId))
	}
	if req.DomainId != nil {
		sb = sb.Where(pgq.Expr("domain_id = ?", *req.DomainId))
		countSb = countSb.Where(pgq.Expr("domain_id = ?", *req.DomainId))
	}
	if req.Name != nil && *req.Name != "" {
		sb = sb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
		countSb = countSb.Where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}
	if req.Identifier != nil && *req.Identifier != "" {
		sb = sb.Where(pgq.Expr("identifier ILIKE ?", "%"+*req.Identifier+"%"))
		countSb = countSb.Where(pgq.Expr("identifier ILIKE ?", "%"+*req.Identifier+"%"))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.BillingType != nil && *req.BillingType != "" {
		sb = sb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
		countSb = countSb.Where(pgq.Expr("billing_type ILIKE ?", "%"+*req.BillingType+"%"))
	}
	if req.BillingCycle != nil && *req.BillingCycle != "" {
		sb = sb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
		countSb = countSb.Where(pgq.Expr("billing_cycle ILIKE ?", "%"+*req.BillingCycle+"%"))
	}
	if req.PricingSnapshotId != nil {
		sb = sb.Where(pgq.Expr("pricing_snapshot_id = ?", *req.PricingSnapshotId))
		countSb = countSb.Where(pgq.Expr("pricing_snapshot_id = ?", *req.PricingSnapshotId))
	}
	if req.CurrentPrice != nil && *req.CurrentPrice != "" {
		sb = sb.Where(pgq.Expr("current_price::text ILIKE ?", "%"+*req.CurrentPrice+"%"))
		countSb = countSb.Where(pgq.Expr("current_price::text ILIKE ?", "%"+*req.CurrentPrice+"%"))
	}
	if req.AutoRenew != nil {
		sb = sb.Where(pgq.Expr("auto_renew = ?", *req.AutoRenew))
		countSb = countSb.Where(pgq.Expr("auto_renew = ?", *req.AutoRenew))
	}
	if req.PurchasedAt != nil {
		sb = sb.Where(pgq.Expr("purchased_at = ?", *req.PurchasedAt))
		countSb = countSb.Where(pgq.Expr("purchased_at = ?", *req.PurchasedAt))
	}
	if req.ExpiresAt != nil {
		sb = sb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
		countSb = countSb.Where(pgq.Expr("expires_at = ?", *req.ExpiresAt))
	}
	if req.NextBillingAt != nil {
		sb = sb.Where(pgq.Expr("next_billing_at = ?", *req.NextBillingAt))
		countSb = countSb.Where(pgq.Expr("next_billing_at = ?", *req.NextBillingAt))
	}
	if req.CurrentCycleStart != nil {
		sb = sb.Where(pgq.Expr("current_cycle_start = ?", *req.CurrentCycleStart))
		countSb = countSb.Where(pgq.Expr("current_cycle_start = ?", *req.CurrentCycleStart))
	}
	if req.CurrentCycleEnd != nil {
		sb = sb.Where(pgq.Expr("current_cycle_end = ?", *req.CurrentCycleEnd))
		countSb = countSb.Where(pgq.Expr("current_cycle_end = ?", *req.CurrentCycleEnd))
	}
	if req.BillingStatus != nil && *req.BillingStatus != "" {
		sb = sb.Where(pgq.Expr("billing_status ILIKE ?", "%"+*req.BillingStatus+"%"))
		countSb = countSb.Where(pgq.Expr("billing_status ILIKE ?", "%"+*req.BillingStatus+"%"))
	}
	if req.SuspendedAt != nil {
		sb = sb.Where(pgq.Expr("suspended_at = ?", *req.SuspendedAt))
		countSb = countSb.Where(pgq.Expr("suspended_at = ?", *req.SuspendedAt))
	}
	if req.TerminatedAt != nil {
		sb = sb.Where(pgq.Expr("terminated_at = ?", *req.TerminatedAt))
		countSb = countSb.Where(pgq.Expr("terminated_at = ?", *req.TerminatedAt))
	}
	if req.TerminationReason != nil && *req.TerminationReason != "" {
		sb = sb.Where(pgq.Expr("termination_reason ILIKE ?", "%"+*req.TerminationReason+"%"))
		countSb = countSb.Where(pgq.Expr("termination_reason ILIKE ?", "%"+*req.TerminationReason+"%"))
	}
	if req.AdminNotes != nil && *req.AdminNotes != "" {
		sb = sb.Where(pgq.Expr("admin_notes ILIKE ?", "%"+*req.AdminNotes+"%"))
		countSb = countSb.Where(pgq.Expr("admin_notes ILIKE ?", "%"+*req.AdminNotes+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ServiceInstanceFindListResp{List: []entity.ServiceInstance{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ServiceInstanceFindListResp{List: []entity.ServiceInstance{}, Count: 0}
	}

	// 分页参数来自请求，必须钳制上限，否则 limit 可以是任意大的数（全表扫描）
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC")
	sb = sb.Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.ServiceInstance](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ServiceInstanceFindListResp{List: []entity.ServiceInstance{}, Count: total}
	}
	return &ServiceInstanceFindListResp{List: list, Count: total}
}

// Create 创建新记录
func (r *ServiceInstanceRepoImpl) Create(ctx context.Context, serviceInstance *entity.ServiceInstance) bool {
	req := serviceInstance
	ib := pgq.Insert("service_instances").Columns(
		"tenant_id", "product_id", "domain_id", "name", "identifier", "specs", "status", "billing_type", "billing_cycle", "pricing_snapshot_id", "current_price", "auto_renew", "purchased_at", "expires_at", "next_billing_at", "current_cycle_start", "current_cycle_end", "billing_status", "suspended_at", "terminated_at", "termination_reason", "admin_notes", "extra",
	).Values(
		req.TenantId, req.ProductId, req.DomainId, req.Name, req.Identifier, req.Specs, req.Status, req.BillingType, req.BillingCycle, req.PricingSnapshotId, req.CurrentPrice, req.AutoRenew, req.PurchasedAt, req.ExpiresAt, req.NextBillingAt, req.CurrentCycleStart, req.CurrentCycleEnd, req.BillingStatus, req.SuspendedAt, req.TerminatedAt, req.TerminationReason, req.AdminNotes, req.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ServiceInstance])
	if err != nil {
		return false
	}
	// 把 RETURNING * 的整行写回调用方的实体：id / 默认值 / 触发器填的列都在这里，
	// 调用方创建完直接读 .Id，不用再按唯一键查一遍。
	*req = created
	return true
}

// Update 更新记录
func (r *ServiceInstanceRepoImpl) Update(ctx context.Context, serviceInstance *entity.ServiceInstance) bool {
	req := serviceInstance
	ub := pgq.Update("service_instances")
	ub = ub.Where(pgq.Expr("id = ?", req.Id))
	ub = ub.Where(pgq.Expr("deleted_at IS NULL"))

	ub = ub.Set("tenant_id", req.TenantId)
	ub = ub.Set("product_id", req.ProductId)
	ub = ub.Set("domain_id", req.DomainId)
	ub = ub.Set("name", req.Name)
	ub = ub.Set("identifier", req.Identifier)
	ub = ub.Set("specs", req.Specs)
	ub = ub.Set("status", req.Status)
	ub = ub.Set("billing_type", req.BillingType)
	ub = ub.Set("billing_cycle", req.BillingCycle)
	ub = ub.Set("pricing_snapshot_id", req.PricingSnapshotId)
	ub = ub.Set("current_price", req.CurrentPrice)
	ub = ub.Set("auto_renew", req.AutoRenew)
	ub = ub.Set("purchased_at", req.PurchasedAt)
	ub = ub.Set("expires_at", req.ExpiresAt)
	ub = ub.Set("next_billing_at", req.NextBillingAt)
	ub = ub.Set("current_cycle_start", req.CurrentCycleStart)
	ub = ub.Set("current_cycle_end", req.CurrentCycleEnd)
	ub = ub.Set("billing_status", req.BillingStatus)
	ub = ub.Set("suspended_at", req.SuspendedAt)
	ub = ub.Set("terminated_at", req.TerminatedAt)
	ub = ub.Set("termination_reason", req.TerminationReason)
	ub = ub.Set("admin_notes", req.AdminNotes)
	ub = ub.Set("extra", req.Extra)
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	ub = ub.Returning("*")

	_, ok := postgres.UpdateRet[entity.ServiceInstance](globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}

// Delete 删除记录
func (r *ServiceInstanceRepoImpl) Delete(ctx context.Context, id int64) bool {
	ub := pgq.Update("service_instances")
	ub = ub.Where(pgq.Expr("id = ?", id))
	ok := postgres.SoftDelete(globals.DB.Pool, ctx, ub)
	if !ok {
		return false
	}
	return true
}
