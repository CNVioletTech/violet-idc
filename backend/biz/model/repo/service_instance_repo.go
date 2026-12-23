// ServiceInstance 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"Printf/backend_template/pkg/live"
	"context"
	"errors"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/billingcycle"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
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
	// RenewServiceInstanceOutcome 用户端：续费，返回这次实际改了什么（续费前后的状态、到期日）
	RenewServiceInstanceOutcome(ctx context.Context, id int64, billingCycle string, periods int32) (RenewOutcome, error)

	// UpgradeServiceInstance 用户端：立即升配，更新 specs，更新 current_price
	// dropped 是升配以后不再生效、要从机器上去掉的规格编码
	UpgradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string, dropped ...string) bool

	// DowngradeServiceInstance 用户端：降配，写入 extra.pending_specs/pending_price
	// （下周期生效，由 billing_cycle_check / 手动续费在周期滚动点应用）。
	// newPrice 为下周期单价（元字符串），空串表示价格不变。
	// dropped 是降配生效时要从机器上去掉的规格编码
	DowngradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string, dropped ...string) bool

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
	// AdminUnsuspendClearOverdue 管理员在后台点「恢复」：恢复服务，欠费已经没有依据的一起清（exec-10）
	AdminUnsuspendClearOverdue(ctx context.Context, id int64) (kept string, ok bool)

	// DownstreamSuspendServiceInstance 下游对接系统请求暂停：只对运行中的生效（见 downstream_suspend.go）
	DownstreamSuspendServiceInstance(ctx context.Context, id int64, note, suspension string) bool
	// DownstreamUnsuspendServiceInstance 下游对接系统请求恢复：只解它自己停的、账单正常的
	DownstreamUnsuspendServiceInstance(ctx context.Context, id int64) bool

	// AdminTerminateServiceInstance 管理端：终止服务（status=terminated, terminated_at=now）
	AdminTerminateServiceInstance(ctx context.Context, id int64, reason string) bool

	// AdminUpdateServiceInstance 管理端：更新部分字段
	AdminUpdateServiceInstance(ctx context.Context, instance *entity.ServiceInstance) bool

	// AdminRenewServiceInstance 管理端：手动续费。expect 非 nil 时只在到期日还是它时续（弹窗里看到的到期日，E9）
	AdminRenewServiceInstance(ctx context.Context, id int64, billingCycle string, periods int32, reason string, expect *time.Time) (RenewOutcome, error)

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
// 算法是 pkg/billingcycle.Add，和续费预览、自动续费共用一个（#116 R11）：以前这里只认规范值，
// 迁移来的半年付（semiannually）落到 default 按「月」延期——收半年的钱只续 1 个月；按天付（daily）也按 1 个月。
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
	return billingcycle.Add(base, billingCycle, int(periods))
}

// RenewOutcome 一次续费实际改了什么（renewExtend 条件更新成功的那一次读到的旧值和写进去的新值）。
// 调用方按它决定要不要去上游解除暂停、续费同步带哪个旧到期日——不能再自己另读一次：
// 另读的那一次和真正写库之间，到期处理可能已经把它置成「已过期」（E3）。
type RenewOutcome struct {
	PrevStatus  int16
	PrevExpires time.Time // 续费前的到期日（零值 = 原来没有到期日）
	NewStatus   int16
	NewExpires  time.Time
	// AdminSuspended 续费时暂停标记是管理员暂停（extra.suspension.code=admin，E6）
	AdminSuspended bool
	// ClearedOverdue 这次续费把欠费标记（billing_status overdue / grace_period）清回了 normal（A1）
	ClearedOverdue bool
	// OverdueKept 欠着费、这次续费没清的原因（R2c：欠费不是这台到期没续上引起的，或起因不明）；清了或本来不欠费是空串
	OverdueKept string
	// LegacySuspendKept 清了欠费，但它是没有暂停标记的老暂停（2.6.0.0 以前停的），没有自动恢复运行（R2j）
	LegacySuspendKept bool
	// Early 到期前就提前续的：付过钱的旧周期还没用完。客户约了降配的，这次没有马上生效，等原到期日过了再降
	Early bool
}

// Resumed 这次续费把实例拉回了运行中：从「已过期」（到期时上游已停机），或者从欠费暂停（A1，上游也停着）。
// 两种都要去上游解除暂停。
func (o RenewOutcome) Resumed() bool {
	return o.NewStatus == ServiceInstanceStatusActive &&
		(o.PrevStatus == ServiceInstanceStatusExpired || o.PrevStatus == ServiceInstanceStatusSuspended)
}

// KeptAdminSuspend 续费以后实例仍是管理员暂停（E6）：管理员暂停期间到期的被放回「已暂停」（renew-05），
// 或者本来就是管理员暂停的「已暂停」（续费不动状态）。两种都没有恢复运行，后台续费回包据此提示。
func (o RenewOutcome) KeptAdminSuspend() bool {
	return o.NewStatus == ServiceInstanceStatusSuspended && o.AdminSuspended
}

var (
	// ErrRenewNotFound 实例不存在（或已软删）。
	ErrRenewNotFound = errors.New("renew: 实例不存在")
	// ErrRenewTerminated 实例已终止，不能续费。
	ErrRenewTerminated = errors.New("renew: 实例已终止")
	// ErrRenewExpiryChanged 调用方指定了「只在到期日还是这个时续」，而库里的到期日已经变了（E9）。
	ErrRenewExpiryChanged = errors.New("renew: 到期日已被别的续费 / 到期处理改过")
	// ErrRenewContended 同一台机器同时被好几笔写，重读重算 renewCASAttempts 次都没写进去（极少见）。
	ErrRenewContended = errors.New("renew: 这台机器同时被别的操作改动，重试几次都没写进去")
)

// renewCASAttempts 续费条件更新改不到（别的续费、到期处理、自动续费刚改过这一台）时最多重读重算几次。
// 一台机器同一时刻能撞上的写不过两三笔（客户续费单、后台手工续费、每分钟的到期处理），5 次足够。
const renewCASAttempts = 5

// renewExtend 在 expires_at / next_billing_at 之上叠加新的周期。
//
// 写库是条件更新（E3、E9）：带上这一次读到的到期日和状态，库里的已经变了就改不到。以前先读后按 id 整列写回，
// 和别的续费、自动续费、到期处理同时落到一台机器上时：两笔续费读到同一个旧到期日、后写的覆盖先写的（客户付了两期
// 只续上一期）；到期处理刚把它置成「已过期」并去上游停机，续费按读到的「运行中」只改了到期日，实例停在「已过期」、
// 到期日却在未来。现在改不到就重读重算（最多 renewCASAttempts 次），两笔都续上、状态按最新的算。
//
// expect 非 nil（后台手工续费带了弹窗里看到的到期日，E9）：只在到期日还是它时续；到期日变了返回 ErrRenewExpiryChanged
// ——管理员按旧到期日决定续一期，到期日变了要刷新重看，不能在别人刚续上的那一期上再白送一期。写库时改不到也照样
// 重读：到期日变了按上面拒绝；只是状态 / 欠费标记变了（到期处理刚把它置成已过期、自动续费刚标了欠费），到期日没动，
// 按新状态再写一次（C3：以前一律回「到期日已被改过」，提示和实际不符，管理员刷新后看到的到期日还是原来那个）。
//
// 管理员暂停（违规 / 风控）期间到期的实例（到期时留着 extra.suspension.code=admin，见 billing_cycle_check）：
// 不论客户自己续费还是后台手工续费，续费后都回到「已暂停」，不解封（renew-05、E6）。以前后台手工续费会回到运行中、
// 还去上游解除暂停：另一位管理员续一下费就绕过了管理员的暂停，弹窗还没有任何提示。要恢复运行，管理员另外点「恢复」。
//
// 欠费标记同一句清掉（A1），和自动续费扣款成功那一句（billing_cycle_check）同一口径：billing_status 是 overdue /
// grace_period 的恢复成 normal；因欠费暂停的（status=2，暂停标记是欠费）改回运行中、清掉暂停标记，
// 调用方据 Resumed() 去上游解除暂停；管理员 / 流量 / 下游暂停的状态不动。auto_renew_tried_at、
// auto_renew_fail_notified 是上一期的，一律清掉。以前续费只延到期日：自动续费扣款失败进了欠费的机器，客户自己付了
// 续费单，欠费标记还在，宽限期满照样被暂停、保留期满被终止并去上游退订；已经欠费暂停的，付了钱也不恢复。
//
// 只清这台到期没续上引起的欠费（R2c，见 DecideOverdueOnRenew）：欠费是租户的逾期账单、按量扣不上引起的，或者租户还有
// 和这台有关的逾期账单，续费只延到期日，不清欠费、不解封（已过期的回到欠费暂停），原因记进日志、回包（OverdueKept）；
// 升级前标的欠费没记起因、分不清的也不清，发提醒人工核对。写库时带上读到的起因，读和写之间起因变了的重读重算。
// 没有暂停标记的老暂停（2.6.0.0 以前停的，可能是流量超额或管理员停的）清了欠费也不自动解封，发提醒（R2j）。
func (r *ServiceInstanceRepoImpl) renewExtend(ctx context.Context, id int64, billingCycle string, periods int32, reason string, expect *time.Time, deferPending bool) (RenewOutcome, error) {
	conflicts := 0
	for attempt := 1; attempt <= renewCASAttempts; attempt++ {
		var (
			out     RenewOutcome
			dec     OverdueOnRenew
			written bool
		)
		// 读、判断、写在同一个事务里，先锁住这一台（R3-1）。以前不加锁、只靠写库时比对旧值：判断「租户还有和这台有关的
		// 逾期账单、不清欠费」以后，那张账单刚好被付清、付清账单的恢复对这台写回了原样的起因（到期没续上的保留），
		// 比对拦不住，照样写进「起因 invoice」，之后没有没付的账单、恢复不会再跑，机器一直挂着欠费，宽限期满被停、
		// 保留期满被删。写库那句再核对一次账单也不够：写库那句要是已经在等这一台的行锁，等到以后只按新的这一行重新比对，
		// 账单表还是按这句开始时看到的（PostgreSQL 读已提交的规矩）。锁住以后，恢复要么排在前面（这边判断时看到账单
		// 已付）、要么排在后面（恢复看到这边写的起因 invoice，照常清掉）。
		err := pgx.BeginFunc(ctx, globals.DB.Pool, func(tx pgx.Tx) error {
			var (
				status      int16
				expires     *time.Time
				billingSt   string
				extra       map[string]any
				tenantID    int64
				billingType string
				causesRaw   *string
			)
			err := tx.QueryRow(ctx, `
			SELECT status, expires_at, COALESCE(billing_status, ''), COALESCE(extra, '{}'::jsonb), tenant_id,
			       COALESCE(billing_type, ''), (extra->'`+OverdueCausesKey+`')::text
			  FROM service_instances
			 WHERE id = $1 AND deleted_at IS NULL
			   FOR UPDATE`, id).Scan(&status, &expires, &billingSt, &extra, &tenantID, &billingType, &causesRaw)
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrRenewNotFound
			}
			if err != nil {
				return err
			}
			if status == ServiceInstanceStatusTerminated {
				return ErrRenewTerminated
			}
			var base time.Time
			if expires != nil {
				base = *expires
			}
			if expect != nil && !base.Equal(*expect) {
				return ErrRenewExpiryChanged
			}

			newExpire := addCycle(base, billingCycle, periods)
			overdue := billingSt == "overdue" || billingSt == "grace_period"
			if overdue {
				dec = DecideOverdueOnRenew(ctx, tx, id, tenantID, billingType, extra)
			}
			clear := overdue && dec.Clear
			code := suspensionCode(extra)
			out = RenewOutcome{PrevStatus: status, PrevExpires: base, NewStatus: status, NewExpires: newExpire,
				AdminSuspended: code == suspendreason.CodeAdmin, ClearedOverdue: clear, Early: base.After(time.Now())}
			if overdue && !clear {
				out.OverdueKept = dec.Why
			}
			// 条件里也带上读到的 billing_status、欠费起因：读和写之间自动续费扣款失败刚标了欠费的，重读后一起算
			ub := pgq.Update("service_instances").
				Set("expires_at", types.ZeroNullJsonTime(newExpire)).
				Set("next_billing_at", types.ZeroNullJsonTime(newExpire)).
				Set("updated_at", pgq.Expr("NOW()")).
				Where(pgq.Expr("id = ?", id)).
				Where(pgq.Expr("deleted_at IS NULL")).
				Where(pgq.Expr("status = ?", status)).
				Where(pgq.Expr("COALESCE(billing_status, '') = ?", billingSt)).
				Where(pgq.Expr("(extra->'"+OverdueCausesKey+"')::text IS NOT DISTINCT FROM ?::text", causesRaw))
			if overdue {
				if cond, args := dec.guardSQL(tenantID, id); cond != "" {
					ub = ub.Where(pgq.Expr(cond, args...))
				}
			}
			if expires != nil {
				ub = ub.Where(pgq.Expr("expires_at = ?", *expires))
			} else {
				ub = ub.Where(pgq.Expr("expires_at IS NULL"))
			}

			// 续费只负责延长到期时间。只有"因过期而停"的实例才因续费回到运行中；
			// 无条件置 1 会把管理员刚暂停（欠费/违规）的实例静默解封，也会把待开通(0)当成已开通。
			// 管理员暂停期间到期的：只延长到期、回到「已暂停」（见函数注释）。回到运行中的，留着的暂停标记一起清掉。
			// 欠费没清的（R2c）：已过期的回到欠费暂停（到期时上游已停机，付清账单后由结清恢复解封），其余状态不动。
			clearSuspension, markOverdueSuspend, retainFromNow, uncover := false, false, false, false
			switch {
			case status == ServiceInstanceStatusExpired:
				switch {
				case out.AdminSuspended:
					out.NewStatus = ServiceInstanceStatusSuspended
				case extra[LegacySuspendKey] == true:
					// 没有暂停标记的老暂停到期了（R3-3，到期时记的 legacy_suspend）：和到期前付的（R2j）同一口径，
					// 回到已暂停、不自动解封；欠费清了（或本来不欠）的发提醒，没清的照旧欠着，付清账单时由恢复发提醒
					out.NewStatus = ServiceInstanceStatusSuspended
					out.LegacySuspendKept = !overdue || clear
				case overdue && !clear:
					out.NewStatus = ServiceInstanceStatusSuspended
					markOverdueSuspend = true
					ub = ub.Set("suspended_at", pgq.Expr("NOW()"))
				default:
					out.NewStatus = ServiceInstanceStatusActive
					clearSuspension = true
				}
				// 回到已暂停、欠费没清的：保留期从这一刻算（R3-4）。过期期间不进欠费检查第 3 步，不能回来以后
				// 按早就过去的暂停时间（管理员暂停的）、欠费时间算，第二天就被终止
				retainFromNow = out.NewStatus == ServiceInstanceStatusSuspended && overdue && !clear
				ub = ub.Set("status", out.NewStatus)
			case status == ServiceInstanceStatusSuspended && clear && code == suspendreason.CodeOverdue && SuspensionCovered(extra):
				// 欠费暂停之前下游自己就停着的：欠费清了，回到下游自己的暂停，由下游恢复
				uncover = true
			case status == ServiceInstanceStatusSuspended && clear && code == suspendreason.CodeOverdue:
				// 欠费暂停的：钱付了就恢复运行（A1）
				out.NewStatus = ServiceInstanceStatusActive
				clearSuspension = true
				ub = ub.Set("status", out.NewStatus).Set("suspended_at", nil)
			case status == ServiceInstanceStatusSuspended && clear && code == "":
				// 没有暂停标记的老暂停（R2j）：不知道是不是欠费停的（流量超额、管理员停的也没有标记），不自动解封
				out.LegacySuspendKept = true
			}
			if clear {
				ub = ub.Set("billing_status", "normal")
			}

			// 续费原因写进 extra.last_renew，不能写 admin_notes ——
			// admin_notes 是编辑弹窗那个"备注"字段，写进去等于每次续费都顶掉运营填的备注。
			// 上一期的自动续费失败记录一律清掉（A1）；欠费清了的连同 overdue_since、起因一起清，没清的留着、起因改成剩下的
			// 老暂停标记只在「已过期」时有用，续费以后一律删掉（R3-3）
			extraExpr := `(COALESCE(extra, '{}'::jsonb) - 'auto_renew_tried_at' - 'auto_renew_fail_notified' - '` + LegacySuspendKey + `')`
			extraArgs := []any{}
			switch {
			case clear || !overdue:
				extraExpr = `(` + extraExpr + ` - 'overdue_since' - '` + OverdueCausesKey + `' - '` + OverdueRetainFromKey + `')`
			default:
				causesJSON, _ := sonic.MarshalString(dec.Causes)
				extraExpr, extraArgs = `jsonb_set(`+extraExpr+`, '{`+OverdueCausesKey+`}', ?::jsonb)`, append(extraArgs, causesJSON)
			}
			if clearSuspension {
				extraExpr, extraArgs = `(`+extraExpr+` - ?::text)`, append(extraArgs, suspendreason.ExtraKey)
			}
			if uncover {
				extraExpr = UncoverSuspensionSQL(extraExpr)
			}
			if markOverdueSuspend {
				extraExpr = `jsonb_set(` + extraExpr + `, ARRAY[?::text], ?::jsonb)`
				extraArgs = append(extraArgs, suspendreason.ExtraKey, suspendreason.JSON(suspendreason.CodeOverdue, ""))
			}
			if retainFromNow {
				extraExpr = `jsonb_set(` + extraExpr + `, '{` + OverdueRetainFromKey + `}', to_jsonb(NOW()))`
			}
			if reason != "" {
				extraExpr += ` || jsonb_build_object('last_renew',
					     jsonb_build_object('at', NOW(), 'reason', ?::text,
					                        'billing_cycle', ?::text, 'periods', ?::int))`
				extraArgs = append(extraArgs, reason, billingCycle, periods)
			}
			// 客户约了降配、又提前续了费：和自动续费提前续（billing_engine.autoRenewWriteTx）同一个标记，原到期日过了由
			// 每分钟的到期任务应用
			if deferPending && out.Early {
				extraExpr += DeferPendingSQL("?")
				extraArgs = append(extraArgs, base, base)
			}
			ub = ub.Set("extra", pgq.Expr(extraExpr, extraArgs...))

			sqlStr, args, err := ub.SQL()
			if err != nil {
				return err
			}
			tag, err := tx.Exec(ctx, sqlStr, args...)
			if err != nil {
				postgres.ExecErr(err, "", "ServiceInstanceRepo.renewExtend")
				return err
			}
			written = tag.RowsAffected() == 1
			return nil
		})
		if err != nil {
			// 死锁 / 串行化失败（第四轮复核 P2①）：整个事务被数据库回滚了，什么都没写，稍等重做（不占重读重算的次数）。
			// 以前直接返回，续费单就成了「付了钱没续上、转人工」
			if IsTxConflict(err) && conflicts < TxConflictRetries {
				conflicts++
				hlog.CtxWarnf(ctx, "renew si=%d: 撞上死锁 / 串行化失败，第 %d 次重做: %v", id, conflicts, err)
				if TxConflictBackoff(ctx, conflicts) {
					attempt--
					continue
				}
			}
			return RenewOutcome{}, err
		}
		if written {
			noteRenewOverdueKept(ctx, id, out, dec)
			return out, nil
		}
		// 改不到：锁住以后不会再被别的写改动，只剩写库那句的账单核对（guardSQL）没过——判断和写库之间账单刚逾期、
		// 刚付清。重读重算：到期日变了的，带 expect 的在上面拒绝（ErrRenewExpiryChanged）
		hlog.CtxInfof(ctx, "renew si=%d: 读到的到期日 / 状态在写库前已被改过（第 %d 次），重读重算", id, attempt)
	}
	hlog.CtxWarnf(ctx, "renew si=%d: 重读重算 %d 次都没写进去", id, renewCASAttempts)
	return RenewOutcome{}, ErrRenewContended
}

// RenewServiceInstance 用户端续费
func (r *ServiceInstanceRepoImpl) RenewServiceInstance(ctx context.Context, id int64, billingCycle string, periods int32) bool {
	_, err := r.RenewServiceInstanceOutcome(ctx, id, billingCycle, periods)
	return err == nil
}

// RenewServiceInstanceOutcome 用户端续费，返回这次实际改了什么（provisionRenew 据此决定要不要去上游解除暂停）。
func (r *ServiceInstanceRepoImpl) RenewServiceInstanceOutcome(ctx context.Context, id int64, billingCycle string, periods int32) (RenewOutcome, error) {
	defer live.Notify(live.ModuleInstances, 0, id)
	// TODO: integrate with pricing_service/order_service: 通过 pricing_snapshot 计算金额并生成续费订单
	return r.renewExtend(ctx, id, billingCycle, periods, "", nil, true)
}

// suspensionCode extra.suspension.code（暂停标记的原因分类）；没有标记（2.6.0.0 以前暂停的）是空串。
// 只有 overdue（欠费暂停）是付了钱能自动解封的；管理员、流量、下游对接、迁移来的、没有标记的都不自动解封（A1、R2a、R2j）。
func suspensionCode(extra any) string {
	m, _ := extra.(map[string]any)
	s, _ := m[suspendreason.ExtraKey].(map[string]any)
	c, _ := s["code"].(string)
	return c
}

// noteRenewOverdueKept 续费写进去以后：欠费没清、老暂停没解封的打日志；要人工核对的发提醒（R2c、R2j）。
func noteRenewOverdueKept(ctx context.Context, id int64, out RenewOutcome, dec OverdueOnRenew) {
	if out.OverdueKept != "" {
		if dec.Alert {
			alert.Moneyf(ctx, alert.ScenarioRenewOverdueKept, "实例 %d 已付续费，只延长了到期日，欠费未清除：%s", id, out.OverdueKept)
		} else {
			hlog.CtxInfof(ctx, "renew si=%d: 只延长了到期日，欠费未清除、没解封：%s", id, out.OverdueKept)
		}
	}
	if out.LegacySuspendKept {
		alert.Moneyf(ctx, alert.ScenarioRenewOverdueKept,
			"实例 %d 已付续费，欠费已清除，但因没有暂停原因记录（2.6.0.0 以前暂停的，可能是流量超额或管理员暂停的），"+
				"没有自动恢复运行。请人工核对，确认可以恢复的，在后台点击「恢复」", id)
	}
}

// UpgradeServiceInstance 用户端立即升配
func (r *ServiceInstanceRepoImpl) UpgradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string, dropped ...string) bool {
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
		// dropped 是升配以后不再生效的规格（显示条件不满足了），没算进价钱，不能留在机器上。
		Set("specs", pgq.Expr(`(COALESCE(specs, '{}'::jsonb) || ?::jsonb) - ?::text[]`, string(specsJSON), append([]string{}, dropped...))).
		// 升配立即生效，作废还没轮到的降配（否则下周期会被旧 pending 覆盖回去）
		Set("extra", pgq.Expr(
			`COALESCE(extra, '{}'::jsonb) - 'pending_specs' - 'pending_price' - 'pending_since' - 'pending_drop' - 'pending_currency'`)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id)).
		Where(pgq.Expr("deleted_at IS NULL"))
	if newPrice != "" {
		ub = ub.Set("current_price", newPrice)
	}
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// DowngradeServiceInstance 用户端降配（pending：下周期生效）
func (r *ServiceInstanceRepoImpl) DowngradeServiceInstance(ctx context.Context, id int64, specs types.ANY, newPrice string, dropped ...string) bool {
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
	// pending_currency：pending_price 是哪个币种，一律本位币。以前没记这一项，外币标价的方案存进去的是方案币种的数字，
	// 没有它的要先折算（见 billing_engine.convertLegacyPendingPrices）
	ub := pgq.Update("service_instances").
		Set("extra", pgq.Expr(
			`COALESCE(extra, '{}'::jsonb) || jsonb_build_object(
				'pending_specs', ?::jsonb,
				'pending_drop', to_jsonb(?::text[]),
				'pending_price', ?::text,
				'pending_currency', ?::text,
				'pending_since', to_char(NOW(), 'YYYY-MM-DD"T"HH24:MI:SSOF'))`,
			string(specsJSON), append([]string{}, dropped...), newPrice, currency.Base())).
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

// 管理员点「恢复」以后欠费没有一起清的原因（回包 overdue_kept，前端按它提示还会再停）。
const (
	OverdueKeptInvoice = "invoice" // 租户还有逾期账单
	OverdueKeptExpired = "expired" // 这台自己到期了，还没续费
)

// AdminUnsuspendClearOverdue 管理员在后台点「恢复」（exec-10）。
//
// 以前只改运行状态、不清欠费：欠费起点还停在当初那一刻，下一次 06:00 的欠费检查又把它停了，「恢复」只管一天。
// 现在同一句里看欠费还有没有依据：
//   - 租户还有逾期账单（kept=invoice）、或者预付费的这台自己到期没续（kept=expired）：照旧恢复，欠费不清——账单逾期
//     只在逾期那一刻标一次，清了就再也没人催；由调用方在回包里写明还会再停；
//   - 其余一起清。按小时、按量计费扣不上引起的也清：下一轮扣费还扣不上会重新标欠费、重新给一个宽限期。
//
// 欠着费的按小时机器，停机那几天的小时不收（HourlyResumeBillingAtSQL）。没欠费的（管理员停的）和
// AdminUnsuspendServiceInstance 一样。ok=false：没找到、或者这一刻已经不是已暂停。
func (r *ServiceInstanceRepoImpl) AdminUnsuspendClearOverdue(ctx context.Context, id int64) (kept string, ok bool) {
	defer live.Notify(live.ModuleInstances, 0, id)
	err := globals.DB.Pool.QueryRow(ctx, `
		WITH lk AS MATERIALIZED (
		    SELECT si.id, x.od,
		           CASE WHEN x.od AND EXISTS (SELECT 1 FROM invoices WHERE tenant_id = si.tenant_id AND status = 2) THEN '`+OverdueKeptInvoice+`'
		                WHEN x.od AND si.billing_type = 'prepaid' AND si.expires_at <= NOW() THEN '`+OverdueKeptExpired+`'
		                ELSE '' END AS kept
		      FROM service_instances si,
		           LATERAL (SELECT COALESCE(si.billing_status, 'normal') IN ('overdue', 'grace_period') AS od) x
		     WHERE si.id = $1 AND si.deleted_at IS NULL AND si.status = 2
		       FOR UPDATE OF si)
		UPDATE service_instances s
		   SET status = 1, suspended_at = NULL,
		       next_billing_at = CASE WHEN lk.od THEN `+HourlyResumeBillingAtSQL("s")+` ELSE s.next_billing_at END,
		       billing_status = CASE WHEN lk.od AND lk.kept = '' THEN 'normal' ELSE s.billing_status END,
		       extra = CASE WHEN lk.od AND lk.kept = ''
		                    THEN COALESCE(s.extra, '{}'::jsonb) - ARRAY['overdue_since', '`+OverdueCausesKey+`', '`+OverdueRetainFromKey+`', $2::text]
		                    ELSE COALESCE(s.extra, '{}'::jsonb) - $2::text END,
		       updated_at = NOW()
		  FROM lk WHERE s.id = lk.id
		RETURNING lk.kept`, id, suspendreason.ExtraKey).Scan(&kept)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			postgres.ExecErr(err, "", "ServiceInstanceRepo.AdminUnsuspendClearOverdue")
		}
		return "", false
	}
	return kept, true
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

// AdminRenewServiceInstance 管理端续费。expect 非 nil 时只在到期日还是它时续（E9，见 renewExtend）。
func (r *ServiceInstanceRepoImpl) AdminRenewServiceInstance(ctx context.Context, id int64, billingCycle string, periods int32, reason string, expect *time.Time) (RenewOutcome, error) {
	defer live.Notify(live.ModuleInstances, 0, id)
	return r.renewExtend(ctx, id, billingCycle, periods, reason, expect, false)
}
