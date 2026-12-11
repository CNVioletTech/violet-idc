// ServiceInstance 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"Printf/backend_template/pkg/live"
	"context"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// 服务实例状态枚举
const (
	ServiceInstanceStatusPending    int16 = 0 // 待开通
	ServiceInstanceStatusActive     int16 = 1 // 运行中
	ServiceInstanceStatusSuspended  int16 = 2 // 已暂停
	ServiceInstanceStatusExpired    int16 = 3 // 已过期
	ServiceInstanceStatusTerminated int16 = 4 // 已终止
)

// ServiceInstanceRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type ServiceInstanceRepo interface {
	ServiceInstanceRepoBase // 嵌入 service_instance_repo.gen.go 中自动生成的 CRUD 方法

	// ListServiceInstance 用户端：按租户列表（分页）。
	// excludeTerminated=true 时不返回已终止(status=4)的实例；默认（false）全部返回，
	// 退订/终止的机器仍要留在租户端列表里可追溯（2026-09-13 内测反馈）。
	ListServiceInstance(ctx context.Context, req *ServiceInstanceFindListReq, excludeTerminated bool) *ServiceInstanceFindListResp
	// ListServiceInstanceInLine 用户端：同上，再按开通渠道（商品的资源类型，一条业务线对应一组）筛
	ListServiceInstanceInLine(ctx context.Context, req *ServiceInstanceFindListReq, excludeTerminated bool, resourceTypeIDs []int64) *ServiceInstanceFindListResp

	// GetServiceInstance 用户端：按 id 获取（带租户校验）
	GetServiceInstance(ctx context.Context, id int64, tenantId int64) *entity.ServiceInstance

	// RenewServiceInstance 用户端：续费（延长 expires_at / next_billing_at）
	RenewServiceInstance(ctx context.Context, id int64, billingCycle string, periods int32) bool

	// UpgradeServiceInstance 用户端：立即升配，更新 specs，更新 current_price
	UpgradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string) bool

	// DowngradeServiceInstance 用户端：降配，写入 extra.pending_specs/pending_price
	// （下周期生效，由 billing_cycle_check / 手动续费在周期滚动点应用）。
	// newPrice 为下周期单价（元字符串），空串表示价格不变。
	DowngradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string) bool

	// DeleteServiceInstance 用户端：退订（软删除：status=terminated, terminated_at=now）
	DeleteServiceInstance(ctx context.Context, id int64, reason string) bool

	// SetAutoRenew 用户端：开关自动续费（tenantId 参与 WHERE，越权直接 0 行）
	SetAutoRenew(ctx context.Context, id int64, tenantId int64, on bool) bool

	// AdminListServiceInstance 管理端：列表查询
	AdminListServiceInstance(ctx context.Context, req *ServiceInstanceFindListReq) *ServiceInstanceFindListResp

	// AdminGetServiceInstance 管理端：详情查询
	AdminGetServiceInstance(ctx context.Context, id int64) *entity.ServiceInstance

	// AdminSuspendServiceInstance 管理端：暂停服务（status=suspended）。reason 是管理员内部备注（admin_notes），
	// suspension 是给客户看的暂停原因（JSON，写进 extra.suspension，见 pkg/suspendreason）
	AdminSuspendServiceInstance(ctx context.Context, id int64, reason, suspension string) bool

	// AdminUnsuspendServiceInstance 管理端：恢复服务（status=active）
	AdminUnsuspendServiceInstance(ctx context.Context, id int64) bool

	// AdminTerminateServiceInstance 管理端：终止服务（status=terminated, terminated_at=now）
	AdminTerminateServiceInstance(ctx context.Context, id int64, reason string) bool

	// AdminUpdateServiceInstance 管理端：更新部分字段
	AdminUpdateServiceInstance(ctx context.Context, instance *entity.ServiceInstance) bool

	// AdminRenewServiceInstance 管理端：手动续费
	AdminRenewServiceInstance(ctx context.Context, id int64, billingCycle string, periods int32, reason string) bool

	// CreateReturning 插入并返回带 ID 的完整实体（provisioning 开通流程用）
	CreateReturning(ctx context.Context, instance *entity.ServiceInstance) *entity.ServiceInstance
}

// NewServiceInstanceRepo 返回默认的仓储实现
// 实现来自 service_instance_repo.gen.go
func NewServiceInstanceRepo() ServiceInstanceRepo {
	return &ServiceInstanceRepoImpl{}
}

// 验证 ServiceInstanceRepoImpl 实现了 ServiceInstanceRepo 接口
var _ ServiceInstanceRepo = (*ServiceInstanceRepoImpl)(nil)

// ============ 自定义方法实现 ============

// CreateReturning 与生成的 Create 等价，但把 RETURNING * 的结果（含自增 ID）返回给调用方
func (r *ServiceInstanceRepoImpl) CreateReturning(ctx context.Context, instance *entity.ServiceInstance) *entity.ServiceInstance {
	ib := pgq.Insert("service_instances").Columns(
		"tenant_id", "product_id", "domain_id", "name", "identifier", "specs", "status", "billing_type", "billing_cycle", "pricing_snapshot_id", "current_price", "auto_renew", "purchased_at", "expires_at", "next_billing_at", "current_cycle_start", "current_cycle_end", "billing_status", "suspended_at", "terminated_at", "termination_reason", "admin_notes", "extra",
	).Values(
		instance.TenantId, instance.ProductId, instance.DomainId, instance.Name, instance.Identifier, instance.Specs, instance.Status, instance.BillingType, instance.BillingCycle, instance.PricingSnapshotId, instance.CurrentPrice, instance.AutoRenew, instance.PurchasedAt, instance.ExpiresAt, instance.NextBillingAt, instance.CurrentCycleStart, instance.CurrentCycleEnd, instance.BillingStatus, instance.SuspendedAt, instance.TerminatedAt, instance.TerminationReason, instance.AdminNotes, instance.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return nil
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		return nil
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.ServiceInstance])
	if err != nil {
		return nil
	}
	return &created
}

// ListServiceInstance 用户端列表。
//
// 不排除已终止时直接复用基础 FindList；排除时 FindList 的过滤条件是等值单值
// （生成代码，改不了），只能在这里按用户端会传的几个条件自己拼一遍并追加
// status <> terminated。排序/分页口径与 FindList 保持一致（id DESC + ClampPage）。
func (r *ServiceInstanceRepoImpl) ListServiceInstance(ctx context.Context, req *ServiceInstanceFindListReq, excludeTerminated bool) *ServiceInstanceFindListResp {
	if !excludeTerminated {
		return r.FindList(ctx, req)
	}
	return r.listFiltered(ctx, req, excludeTerminated, nil)
}

// ListServiceInstanceInLine 按开通渠道筛：product_id 落在这些资源类型的商品里（走 idx_products_resource_type_id）。
// 一条业务线对应多个渠道，所以收一组；空切片 = 一个渠道都没有，返回空列表。
func (r *ServiceInstanceRepoImpl) ListServiceInstanceInLine(ctx context.Context, req *ServiceInstanceFindListReq, excludeTerminated bool, resourceTypeIDs []int64) *ServiceInstanceFindListResp {
	if len(resourceTypeIDs) == 0 {
		return &ServiceInstanceFindListResp{List: []entity.ServiceInstance{}, Count: 0}
	}
	return r.listFiltered(ctx, req, excludeTerminated, resourceTypeIDs)
}

func (r *ServiceInstanceRepoImpl) listFiltered(ctx context.Context, req *ServiceInstanceFindListReq, excludeTerminated bool, resourceTypeIDs []int64) *ServiceInstanceFindListResp {
	sb := pgq.Select("*").From("service_instances")
	countSb := pgq.Select("COUNT(*)").From("service_instances")
	where := func(e pgq.SQLizer) {
		sb = sb.Where(e)
		countSb = countSb.Where(e)
	}
	where(pgq.Expr("deleted_at IS NULL"))
	if excludeTerminated {
		where(pgq.Expr("status <> ?", ServiceInstanceStatusTerminated))
	}
	if len(resourceTypeIDs) > 0 {
		where(pgq.Expr("product_id IN (SELECT id FROM products WHERE resource_type_id = ANY(?))", resourceTypeIDs))
	}
	if req.TenantId != nil {
		where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.ProductId != nil {
		where(pgq.Expr("product_id = ?", *req.ProductId))
	}
	if req.Status != nil {
		where(pgq.Expr("status = ?", *req.Status))
	}
	if req.Name != nil && *req.Name != "" {
		where(pgq.Expr("name ILIKE ?", "%"+*req.Name+"%"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ServiceInstanceFindListResp{List: []entity.ServiceInstance{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ServiceInstanceFindListResp{List: []entity.ServiceInstance{}, Count: 0}
	}
	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))
	list, ok := postgres.Select[entity.ServiceInstance](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ServiceInstanceFindListResp{List: []entity.ServiceInstance{}, Count: total}
	}
	return &ServiceInstanceFindListResp{List: list, Count: total}
}

// GetServiceInstance 用户端详情（带租户校验）
func (r *ServiceInstanceRepoImpl) GetServiceInstance(ctx context.Context, id int64, tenantId int64) *entity.ServiceInstance {
	// 租户条件无条件生效：tenantId<=0 时不能退化成全表查询（匿名读任意实例）。
	// 管理端请走 AdminGetServiceInstance。
	sb := pgq.Select("*").From("service_instances").
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL")).
		Where(pgq.Expr("tenant_id = ?", tenantId))
	result, ok := postgres.Get[entity.ServiceInstance](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// addCycle 计算续费后的新到期时间。billingCycle 走 service_instances.billing_cycle
// 的字符串口径（hourly/monthly/quarterly/semi_annually/annually/biennially/triennially），
// 与新购路径 service_instance_service.addBillingCycle 保持一致。
//
// 这里原来收的是「协议整型 1月 2季 3半年 4年」，而实例真实周期是字符串：
// hourly / biennially / triennially 三档在整型里没有对应值，转换时全部落到
// default 按「月」延期 —— 两年期客户付了两年的钱只拿到一个月，是直接资损。
// 所以整型中转被删掉，续费全程只认字符串。
//
// 若 base 为零值，则以当前时刻为基准。
func addCycle(base time.Time, billingCycle string, periods int32) time.Time {
	if base.IsZero() {
		base = time.Now()
	}
	if periods <= 0 {
		periods = 1
	}
	switch billingCycle {
	case "hourly":
		return base.Add(time.Duration(periods) * time.Hour)
	case "quarterly":
		return base.AddDate(0, int(3*periods), 0)
	case "semi_annually":
		return base.AddDate(0, int(6*periods), 0)
	case "annually", "yearly", "year":
		return base.AddDate(int(periods), 0, 0)
	case "biennially":
		return base.AddDate(int(2*periods), 0, 0)
	case "triennially":
		return base.AddDate(int(3*periods), 0, 0)
	default: // monthly / 空值
		return base.AddDate(0, int(periods), 0)
	}
}

// renewExtend 在 expires_at / next_billing_at 之上叠加新的周期。
// keepAdminSuspend：客户自己续费时为 true——管理员暂停（违规 / 风控）期间到期的实例续费后回到「已暂停」，不解封（renew-05）。
func (r *ServiceInstanceRepoImpl) renewExtend(ctx context.Context, id int64, billingCycle string, periods int32, reason string, keepAdminSuspend bool) bool {
	existing := r.FindByID(ctx, id)
	if existing == nil {
		return false
	}
	if existing.Status == ServiceInstanceStatusTerminated {
		return false
	}

	base := time.Time(existing.ExpiresAt)
	newExpire := addCycle(base, billingCycle, periods)
	newNextBilling := newExpire

	ub := pgq.Update("service_instances").
		Set("expires_at", types.ZeroNullJsonTime(newExpire)).
		Set("next_billing_at", types.ZeroNullJsonTime(newNextBilling)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))

	// 续费只负责延长到期时间。只有"因过期而停"的实例才因续费回到运行中；
	// 无条件置 1 会把管理员刚暂停（欠费/违规）的实例静默解封，也会把待开通(0)当成已开通。
	// 管理员暂停期间到期的（到期时留着 extra.suspension.code=admin，见 billing_cycle_check）：客户自己续费只延长到期、
	// 回到「已暂停」（renew-05）——以前回到运行中，provisionRenew 还会去上游解除暂停，客户付一次续费就绕过了管理员的暂停。
	// 回到运行中的，留着的暂停标记一起清掉。
	clearSuspension := false
	if existing.Status == ServiceInstanceStatusExpired {
		if keepAdminSuspend && suspendedByAdmin(existing.Extra) {
			ub = ub.Set("status", ServiceInstanceStatusSuspended)
		} else {
			ub = ub.Set("status", ServiceInstanceStatusActive)
			clearSuspension = true
		}
	}

	// 续费原因写进 extra.last_renew，不能写 admin_notes ——
	// admin_notes 是编辑弹窗那个"备注"字段，写进去等于每次续费都顶掉运营填的备注。
	extraExpr, extraArgs := `COALESCE(extra, '{}'::jsonb)`, []any{}
	if clearSuspension {
		extraExpr, extraArgs = `(`+extraExpr+` - ?::text)`, append(extraArgs, suspendreason.ExtraKey)
	}
	if reason != "" {
		extraExpr += ` || jsonb_build_object('last_renew',
			     jsonb_build_object('at', NOW(), 'reason', ?::text,
			                        'billing_cycle', ?::text, 'periods', ?::int))`
		extraArgs = append(extraArgs, reason, billingCycle, periods)
	}
	if len(extraArgs) > 0 {
		ub = ub.Set("extra", pgq.Expr(extraExpr, extraArgs...))
	}
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// RenewServiceInstance 用户端续费
func (r *ServiceInstanceRepoImpl) RenewServiceInstance(ctx context.Context, id int64, billingCycle string, periods int32) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	// TODO: integrate with pricing_service/order_service: 通过 pricing_snapshot 计算金额并生成续费订单
	return r.renewExtend(ctx, id, billingCycle, periods, "", true)
}

// suspendedByAdmin extra.suspension.code 是不是管理员暂停（违规 / 风控）。
func suspendedByAdmin(extra any) bool {
	m, _ := extra.(map[string]any)
	s, _ := m[suspendreason.ExtraKey].(map[string]any)
	c, _ := s["code"].(string)
	return c == suspendreason.CodeAdmin
}

// UpgradeServiceInstance 用户端立即升配
func (r *ServiceInstanceRepoImpl) UpgradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	// TODO: integrate with pricing_service/order_service: 计算价差并创建升配订单 (order_type=upgrade)
	existing := r.FindByID(ctx, id)
	if existing == nil {
		return false
	}
	if existing.Status != ServiceInstanceStatusActive {
		return false
	}
	// specs 用 jsonb 合并而不是整列覆盖：入参只带本次变更的 spec_code，
	// 整列覆盖会连带抹掉服务端自己写入的配额/接入类键（*_limit 等）。
	specsJSON, err := sonic.Marshal(specs)
	if err != nil {
		return false
	}
	ub := pgq.Update("service_instances").
		Set("specs", pgq.Expr(`COALESCE(specs, '{}'::jsonb) || ?::jsonb`, string(specsJSON))).
		// 升配立即生效，作废还没轮到的降配（否则下周期会被旧 pending 覆盖回去）
		Set("extra", pgq.Expr(
			`COALESCE(extra, '{}'::jsonb) - 'pending_specs' - 'pending_price' - 'pending_since'`)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	if newPrice != "" {
		ub = ub.Set("current_price", newPrice)
	}
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// DowngradeServiceInstance 用户端降配（pending：下周期生效）
func (r *ServiceInstanceRepoImpl) DowngradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	// TODO: integrate with pricing_service/order_service: 校验已用资源，写入 pending pricing_snapshot
	existing := r.FindByID(ctx, id)
	if existing == nil {
		return false
	}
	if existing.Status != ServiceInstanceStatusActive {
		return false
	}
	// 暂存 pending_specs/pending_price 到 extra 字段，待周期滚动点切换
	// （billing_cycle_check 自动续费 / provisionRenew 手动续费，见
	// service_instance_service.ApplyPendingSpecs）。
	// 必须用 jsonb 合并只写这几个 key，不能整列覆盖——
	// 否则会抹掉 provisioner 回写的 external_id / access 接入信息和 last_renew 痕迹
	// （与 renewExtend 保持同一合并范式）。
	specsJSON, err := sonic.Marshal(specs)
	if err != nil {
		return false
	}
	ub := pgq.Update("service_instances").
		Set("extra", pgq.Expr(
			`COALESCE(extra, '{}'::jsonb) || jsonb_build_object(
				'pending_specs', ?::jsonb,
				'pending_price', ?::text,
				'pending_since', to_char(NOW(), 'YYYY-MM-DD"T"HH24:MI:SSOF'))`,
			string(specsJSON), newPrice)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// DeleteServiceInstance 用户端退订（软删除）
func (r *ServiceInstanceRepoImpl) DeleteServiceInstance(ctx context.Context, id int64, reason string) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	// TODO: integrate with refund/payment 服务做退款评估
	now := time.Now()
	ub := pgq.Update("service_instances").
		Set("status", ServiceInstanceStatusTerminated).
		Set("terminated_at", types.ZeroNullJsonTime(now)).
		Set("termination_reason", reason).
		Set("deleted_at", types.ZeroNullJsonTime(now)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// AdminListServiceInstance 管理端列表
func (r *ServiceInstanceRepoImpl) AdminListServiceInstance(ctx context.Context, req *ServiceInstanceFindListReq) *ServiceInstanceFindListResp {
	return r.FindList(ctx, req)
}

// AdminGetServiceInstance 管理端详情
func (r *ServiceInstanceRepoImpl) AdminGetServiceInstance(ctx context.Context, id int64) *entity.ServiceInstance {
	return r.FindByID(ctx, id)
}

// AdminSuspendServiceInstance 管理端暂停。给客户看的暂停原因和状态在同一句里写（extra.suspension），
// 管理员内部备注照旧进 admin_notes。
func (r *ServiceInstanceRepoImpl) AdminSuspendServiceInstance(ctx context.Context, id int64, reason, suspension string) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	now := time.Now()
	ub := pgq.Update("service_instances").
		Set("status", ServiceInstanceStatusSuspended).
		Set("suspended_at", types.ZeroNullJsonTime(now)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	if reason != "" {
		ub = ub.Set("admin_notes", reason)
	}
	if suspension != "" {
		ub = ub.Set("extra", pgq.Expr("jsonb_set(COALESCE(extra, '{}'::jsonb), '{"+suspendreason.ExtraKey+"}', ?::jsonb)", suspension))
	}
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// AdminUnsuspendServiceInstance 管理端恢复（给客户看的暂停原因一起清掉）
func (r *ServiceInstanceRepoImpl) AdminUnsuspendServiceInstance(ctx context.Context, id int64) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	ub := pgq.Update("service_instances").
		Set("status", ServiceInstanceStatusActive).
		Set("suspended_at", types.ZeroNullJsonTime(time.Time{})).
		Set("extra", pgq.Expr("COALESCE(extra, '{}'::jsonb) - ?::text", suspendreason.ExtraKey)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// AdminTerminateServiceInstance 管理端终止
func (r *ServiceInstanceRepoImpl) AdminTerminateServiceInstance(ctx context.Context, id int64, reason string) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	now := time.Now()
	ub := pgq.Update("service_instances").
		Set("status", ServiceInstanceStatusTerminated).
		Set("terminated_at", types.ZeroNullJsonTime(now)).
		Set("termination_reason", reason).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// AdminUpdateServiceInstance 管理端更新（仅落入指定字段）
func (r *ServiceInstanceRepoImpl) AdminUpdateServiceInstance(ctx context.Context, instance *entity.ServiceInstance) bool {
	defer live.Notify(live.ModuleInstances, instance.TenantId, instance.Id)
	if instance == nil || instance.Id == 0 {
		return false
	}
	ub := pgq.Update("service_instances").
		Where(pgq.Expr("id = ?", instance.Id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	if instance.Status != 0 {
		ub = ub.Set("status", instance.Status)
	}
	if string(instance.AdminNotes) != "" {
		ub = ub.Set("admin_notes", instance.AdminNotes)
	}
	// auto_renew 不在这里改。
	//
	// 这里原本是 `if instance.AutoRenew { ub.Set(...) }`，而 entity 里 AutoRenew 是
	// 普通 bool —— false 与「没传这个字段」完全不可区分，于是这个分支只会开、
	// 永远关不掉，管理端把开关拨到「否」保存后毫无反应。
	// （和 utils.Copy 静默丢字段、pgq 值接收者是同一类坑：零值当成了未提供。）
	//
	// 改由 service 层按 req.AutoRenew != nil 判定是否要改，再调 SetAutoRenew
	// 无条件写入 —— 意图只有调用方知道，就该由调用方表达。
	if !time.Time(instance.ExpiresAt).IsZero() {
		ub = ub.Set("expires_at", instance.ExpiresAt)
	}
	if instance.Extra != nil {
		ub = ub.Set("extra", instance.Extra)
	}
	ub = ub.Set("updated_at", pgq.Expr("NOW()"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// SetAutoRenew 开关自动续费。
//
// 两点刻意的写法：
//  1. tenant_id 进 WHERE 而不是先查后写 —— 越权请求直接命中 0 行，
//     不依赖调用方记得校验（本项目已经出过 5 处越权）；
//  2. 走裸 SQL 而不是 postgres.Update：后者不看 RowsAffected，0 行也返回 true，
//     用户点了"关闭"却什么都没发生仍会提示成功。
//     同理不能复用 AdminUpdateServiceInstance —— 那里是
//     `if instance.AutoRenew { Set(...) }`，压根写不进 false（管理端也关不掉，见报告）。
func (r *ServiceInstanceRepoImpl) SetAutoRenew(ctx context.Context, id int64, tenantId int64, on bool) bool {
	defer live.Notify(live.ModuleInstances, tenantId, id)
	if id <= 0 || tenantId <= 0 {
		return false
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE service_instances
		SET auto_renew = $3, updated_at = NOW()
		WHERE id = $1 AND tenant_id = $2 AND deleted_at IS NULL`, id, tenantId, on)
	if err != nil {
		postgres.ExecErr(err, "", "ServiceInstanceRepo.SetAutoRenew")
		return false
	}
	return tag.RowsAffected() > 0
}

// AdminRenewServiceInstance 管理端续费
func (r *ServiceInstanceRepoImpl) AdminRenewServiceInstance(ctx context.Context, id int64, billingCycle string, periods int32, reason string) bool {
	defer live.Notify(live.ModuleInstances, 0, id)
	return r.renewExtend(ctx, id, billingCycle, periods, reason, false)
}
