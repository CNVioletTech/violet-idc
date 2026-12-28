package transfer_service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// CheckResult 发起前的预检结果（前端据此决定「过户」按钮是否可点、置灰时显示原因）。
type CheckResult struct {
	Transferable bool  `json:"transferable"`
	Reasons      []int `json:"reasons"`
	// MayRestart 过户时上游要跟着改归属：机器会关机重启一次，内网 IP 也可能变。页面要在发起前写明
	MayRestart bool `json:"may_restart"`
}

// Check 这台实例现在能不能过户（不落库）。
func Check(ctx context.Context, a Actor, siID int64) (*CheckResult, int) {
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, code.TransferIdentityMissing
	}
	res := &CheckResult{Reasons: []int{}}
	if !Enabled(ctx) {
		res.Reasons = append(res.Reasons, code.TransferFeatureDisabled)
		return res, code.Success
	}
	si, err := loadInstance(ctx, globals.DB.Pool, siID, false)
	if err != nil || si.TenantID != a.TenantID {
		return nil, code.TransferInstanceNotFound
	}
	if r := eligibility(ctx, globals.DB.Pool, si, a.TenantID, false); len(r) > 0 {
		res.Reasons = r
	}
	if !isManager(a.Role) {
		res.Reasons = append(res.Reasons, code.TransferForbidden)
	}
	res.Transferable = len(res.Reasons) == 0
	res.MayRestart = service_instance_service.PlanOwnerChange(ctx, si.ID).Needed
	return res, code.Success
}

// CreateReq 发起过户。
type CreateReq struct {
	ServiceInstanceID int64  `json:"service_instance_id"`
	Target            string `json:"target"` // 对方的登录账号 / 手机号 / 邮箱
	Remark            string `json:"remark"`
}

// resolveTarget 按账号 / 手机 / 邮箱定位对方，返回对方用户与其个人租户。
//
// 找不到、对方是别家的子账号、对方账号不正常（冻结 / 注销 / 未激活），一律回同一个
// 「未找到可接收过户的账号」——发起方不应该借这个接口探出对方账号的状态。
func resolveTarget(ctx context.Context, input string) (userID, tenantID int64, ret int) {
	s := strings.TrimSpace(input)
	if s == "" {
		return 0, 0, code.TransferTargetRequired
	}
	if utf8.RuneCountInString(s) > 128 {
		return 0, 0, code.TransferTargetNotFound
	}
	find := func(where, arg string) (int64, string, bool) {
		rows, err := globals.DB.Pool.Query(ctx,
			`SELECT id, username FROM users WHERE deleted_at IS NULL AND status = 1 AND `+where+` LIMIT 2`, arg)
		if err != nil {
			hlog.CtxWarnf(ctx, "transfer: resolve target: %v", err)
			return 0, "", false
		}
		defer rows.Close()
		var ids []int64
		var name string
		for rows.Next() {
			var id int64
			if rows.Scan(&id, &name) == nil {
				ids = append(ids, id)
			}
		}
		if len(ids) != 1 {
			return 0, "", false
		}
		return ids[0], name, true
	}
	var (
		uid   int64
		uname string
		ok    bool
	)
	switch {
	case strings.Contains(s, "@"):
		uid, uname, ok = find(`lower(email) = lower($1)`, s)
	case isPhoneLike(normalizePhone(s)):
		uid, uname, ok = find(`phone = $1`, normalizePhone(s))
		if !ok { // 纯数字的登录名也常见
			uid, uname, ok = find(`username = $1`, s)
		}
	default:
		uid, uname, ok = find(`username = $1`, s)
	}
	if !ok {
		return 0, 0, code.TransferTargetNotFound
	}
	// 别家的子账号不能单独接收（它没有自己的租户，资产只能归团队所有者）
	var memberOf int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT tenant_id FROM tenant_members WHERE user_id = $1`, uid).Scan(&memberOf); err == nil && memberOf > 0 {
		return 0, 0, code.TransferTargetNotFound
	}
	var status int16
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT id, COALESCE(status, 1) FROM tenants WHERE user_id = $1 AND deleted_at IS NULL`, uid).Scan(&tenantID, &status)
	if errors.Is(err, pgx.ErrNoRows) {
		// 对方注册后还没进过控制台：租户是首个请求时惰性建的，这里提前建好
		tenantID, status = middleware.EnsureTenantForUser(ctx, uid, uname), 1
	} else if err != nil {
		return 0, 0, code.TransferFailed
	}
	if tenantID <= 0 || status != 1 {
		return 0, 0, code.TransferTargetNotFound
	}
	return uid, tenantID, code.Success
}

// Create 发起过户。返回值第三项是不能过户时的全部原因（第一条同时作为错误码）。
func Create(ctx context.Context, a Actor, req CreateReq) (*View, int, []int) {
	if !Enabled(ctx) {
		return nil, code.TransferFeatureDisabled, nil
	}
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, code.TransferIdentityMissing, nil
	}
	if !isManager(a.Role) {
		return nil, code.TransferForbidden, nil
	}
	remark := strings.TrimSpace(req.Remark)
	if utf8.RuneCountInString(remark) > maxRemarkRunes {
		return nil, code.TransferRemarkTooLong, nil
	}
	toUser, toTenant, ret := resolveTarget(ctx, req.Target)
	if ret != code.Success {
		return nil, ret, nil
	}
	if toTenant == a.TenantID {
		return nil, code.TransferToSelf, nil
	}

	var (
		created *entity.InstanceTransfer
		si      *instRow
		reasons []int
	)
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		var err error
		si, err = loadInstance(ctx, tx, req.ServiceInstanceID, true)
		if err != nil || si.TenantID != a.TenantID {
			result = code.TransferInstanceNotFound
			return nil
		}
		if reasons = eligibility(ctx, tx, si, a.TenantID, false); len(reasons) > 0 {
			result = reasons[0]
			return nil
		}
		var expires *time.Time
		if si.ExpiresAt != nil {
			expires = si.ExpiresAt
		}
		rows, err := tx.Query(ctx, `
			INSERT INTO instance_transfers
			    (transfer_no, service_instance_id, from_tenant_id, to_tenant_id, from_user_id, to_user_id,
			     target_hint, status, remark, instance_name, instance_no, renewal_price, billing_cycle,
			     instance_expires_at, expires_at, created_at, updated_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, 'pending', $8, $9, $10, $11::numeric, $12, $13, NOW() + make_interval(hours => $14::int), NOW(), NOW())
			RETURNING *`,
			newTransferNo(), si.ID, a.TenantID, toTenant, a.UserID, toUser,
			maskIdentifier(req.Target), remark, si.Name, si.instanceNo(), si.renewalPrice(ctx, tx), si.BillingCycle,
			expires, int(PendingTTL/time.Hour))
		if err != nil {
			return err
		}
		row, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
		if err != nil {
			return err
		}
		created = &row
		return nil
	})
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return nil, code.TransferPendingExists, []int{code.TransferPendingExists}
		}
		hlog.CtxErrorf(ctx, "transfer: create si=%d: %v", req.ServiceInstanceID, err)
		return nil, code.TransferFailed, nil
	}
	if result != code.Success {
		return nil, result, reasons
	}
	logAction(ctx, created, created.FromTenantId, actorUser(a), "transfer.create", map[string]any{"transfer_no": created.TransferNo})
	notifyCreated(ctx, created)
	live.Notify(live.ModuleInstances, created.FromTenantId, created.ServiceInstanceId)
	v := buildView(ctx, created, a.TenantID, a.Role, "")
	return v, code.Success, nil
}

// loadTransfer 取一条过户（可加行锁）。
func loadTransfer(ctx context.Context, q querier, id int64, lock bool) (*entity.InstanceTransfer, error) {
	sql := `SELECT * FROM instance_transfers WHERE id = $1`
	if lock {
		sql += ` FOR UPDATE`
	}
	rows, err := q.Query(ctx, sql, id)
	if err != nil {
		return nil, err
	}
	row, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
	if err != nil {
		return nil, err
	}
	return &row, nil
}

// closeTransfer 把一条待处理过户置为终态（同一事务里），返回更新后的行。
func closeTransfer(ctx context.Context, q querier, id int64, status, byType string, byID int64, note string) (*entity.InstanceTransfer, error) {
	rows, err := q.Query(ctx, `
		UPDATE instance_transfers
		   SET status = $2, handled_at = NOW(), handled_by_type = $3, handled_by_id = $4, handle_note = $5, updated_at = NOW()
		 WHERE id = $1 AND status = 'pending'
		 RETURNING *`, id, status, byType, byID, note)
	if err != nil {
		return nil, err
	}
	row, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
	if err != nil {
		return nil, err
	}
	return &row, nil
}

func expiredNow(t *entity.InstanceTransfer) bool {
	return t.Status == entity.TransferStatusPending && !time.Time(t.ExpiresAt).After(time.Now())
}

// partyAction 收方 / 发起方对一条待处理过户的通用前置：加锁、校验身份与状态、顺手处理超时。
// side = "from"（只有发起方能做）或 "to"（只有接收方能做）。
func partyAction(ctx context.Context, tx pgx.Tx, a Actor, id int64, side string) (*entity.InstanceTransfer, int) {
	t, err := loadTransfer(ctx, tx, id, true)
	if err != nil {
		return nil, code.TransferNotFound
	}
	if t.FromTenantId != a.TenantID && t.ToTenantId != a.TenantID {
		return nil, code.TransferNotFound
	}
	if (side == "from" && t.FromTenantId != a.TenantID) || (side == "to" && t.ToTenantId != a.TenantID) {
		return nil, code.TransferForbidden
	}
	if !isManager(a.Role) {
		return nil, code.TransferForbidden
	}
	if t.Status != entity.TransferStatusPending {
		return nil, code.TransferStateInvalid
	}
	if expiredNow(t) {
		return t, code.TransferExpired
	}
	return t, code.Success
}

// Cancel 发起方撤回。
func Cancel(ctx context.Context, a Actor, id int64) (*View, int) {
	return finishByParty(ctx, a, id, "from", entity.TransferStatusCancelled)
}

// Reject 接收方拒绝。
func Reject(ctx context.Context, a Actor, id int64) (*View, int) {
	return finishByParty(ctx, a, id, "to", entity.TransferStatusRejected)
}

func finishByParty(ctx context.Context, a Actor, id int64, side, status string) (*View, int) {
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, code.TransferIdentityMissing
	}
	var closed *entity.InstanceTransfer
	result := code.Success
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		t, ret := partyAction(ctx, tx, a, id, side)
		if ret == code.TransferExpired {
			var err error
			if closed, err = closeTransfer(ctx, tx, t.Id, entity.TransferStatusExpired, "system", 0, ""); err != nil {
				return err
			}
			result = ret
			return nil
		}
		if ret != code.Success {
			result = ret
			return nil
		}
		var err error
		closed, err = closeTransfer(ctx, tx, t.Id, status, "user", a.UserID, "")
		return err
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "transfer: %s id=%d: %v", status, id, err)
		return nil, code.TransferFailed
	}
	if closed != nil {
		afterClosed(ctx, closed, actorUser(a))
	}
	if result != code.Success {
		return nil, result
	}
	return buildView(ctx, closed, a.TenantID, a.Role, ""), code.Success
}

// Accept 接收方接受：一个事务里作废转出方未付账单、改实例归属、关单。
func Accept(ctx context.Context, a Actor, id int64) (*View, int, []int) {
	if !Enabled(ctx) {
		return nil, code.TransferFeatureDisabled, nil
	}
	if a.TenantID <= 0 || a.UserID <= 0 {
		return nil, code.TransferIdentityMissing, nil
	}
	var (
		done      *entity.InstanceTransfer
		reasons   []int
		voided    []int64
		ownerTask int64
	)
	closedOther := false
	result := code.Success
	// 要不要到上游改归属：读主机行和接入点配置，放在事务外面
	var siID int64
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT service_instance_id FROM instance_transfers WHERE id = $1`, id).Scan(&siID); err != nil {
		hlog.CtxWarnf(ctx, "transfer: accept id=%d: load instance id: %v", id, err)
	}
	ownerPlan := service_instance_service.PlanOwnerChange(ctx, siID)
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		t, ret := partyAction(ctx, tx, a, id, "to")
		if ret == code.TransferExpired {
			var err error
			if done, err = closeTransfer(ctx, tx, t.Id, entity.TransferStatusExpired, "system", 0, ""); err != nil {
				return err
			}
			closedOther, result = true, ret
			return nil
		}
		if ret != code.Success {
			result = ret
			return nil
		}
		si, err := loadInstance(ctx, tx, t.ServiceInstanceId, true)
		if err != nil || si.TenantID != t.FromTenantId {
			// 实例已不在发起方名下（管理员转走 / 删掉了）：这条过户没法再生效，按平台关单处理
			if done, err = closeTransfer(ctx, tx, t.Id, entity.TransferStatusAdminCancelled, "system", 0, "instance_owner_changed"); err != nil {
				return err
			}
			closedOther, result = true, code.TransferStateInvalid
			return nil
		}
		if reasons = eligibility(ctx, tx, si, t.FromTenantId, true); len(reasons) > 0 {
			result = reasons[0]
			return nil
		}
		// ① 作废转出方名下这台实例未付的续费账单（预检已保证只含这台、分文未付）
		rows, err := tx.Query(ctx, `
			UPDATE invoices
			   SET status = 3,
			       remark = CASE WHEN COALESCE(remark, '') = '' THEN $3 ELSE remark || E'\n' || $3 END,
			       updated_at = NOW()
			 WHERE tenant_id = $1 AND status = 0 AND paid_amount = 0
			   AND id IN (SELECT invoice_id FROM invoice_items WHERE service_instance_id = $2)
			 RETURNING id`, t.FromTenantId, si.ID, "[void] 实例过户 "+t.TransferNo)
		if err != nil {
			return err
		}
		for rows.Next() {
			var vid int64
			if rows.Scan(&vid) == nil {
				voided = append(voided, vid)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		// ② 实例改归 B。附加资源（规格里的 _addons、附加 IP、配置项）和自动续费开关
		// 都挂在实例上，随实例一起走；租户冗余列跟着改。
		tag, err := tx.Exec(ctx, `UPDATE service_instances SET tenant_id = $2, updated_at = NOW() WHERE id = $1 AND tenant_id = $3`,
			si.ID, t.ToTenantId, t.FromTenantId)
		if err != nil {
			return err
		}
		if tag.RowsAffected() != 1 {
			return errors.New("instance owner changed concurrently")
		}
		if _, err := tx.Exec(ctx, `UPDATE instance_metrics SET tenant_id = $2 WHERE service_instance_id = $1`, si.ID, t.ToTenantId); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE optimization_advices SET tenant_id = $2, updated_at = NOW() WHERE service_instance_id = $1`, si.ID, t.ToTenantId); err != nil {
			return err
		}
		// 机器开在客户自己的上游用户名下的：同一个事务里落任务，提交后到上游改归属
		if ownerTask, err = ownerPlan.EnqueueTx(ctx, tx, si.ID, t.FromTenantId, t.ToTenantId, service_instance_service.TaskActor{Type: entity.ActorUser, ID: a.UserID}); err != nil {
			return err
		}
		// ③ 关单
		raw, _ := sonic.MarshalString(voidedOrEmpty(voided))
		rows, err = tx.Query(ctx, `
			UPDATE instance_transfers
			   SET status = 'accepted', handled_at = NOW(), handled_by_type = 'user', handled_by_id = $2,
			       voided_invoice_ids = $3::jsonb, updated_at = NOW()
			 WHERE id = $1 AND status = 'pending'
			 RETURNING *`, t.Id, a.UserID, raw)
		if err != nil {
			return err
		}
		row, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
		if err != nil {
			return err
		}
		done = &row
		return nil
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "transfer: accept id=%d: %v", id, err)
		return nil, code.TransferFailed, nil
	}
	if closedOther && done != nil {
		afterClosed(ctx, done, logActor{Type: entity.ActorSystem})
	}
	if result != code.Success {
		return nil, result, reasons
	}
	service_instance_service.KickTask(ownerTask)
	// 留痕：A 侧记"已转出"（操作人记系统，不把 B 的名字写进 A 的记录），B 侧记"已转入"
	logAction(ctx, done, done.FromTenantId, logActor{Type: entity.ActorSystem}, "transfer.out",
		map[string]any{"transfer_no": done.TransferNo, "voided_invoice_ids": voidedOrEmpty(voided)})
	logAction(ctx, done, done.ToTenantId, actorUser(a), "transfer.in", map[string]any{"transfer_no": done.TransferNo})
	notifyAccepted(ctx, done)
	live.Notify(live.ModuleInstances, done.FromTenantId, done.ServiceInstanceId)
	live.Notify(live.ModuleInstances, done.ToTenantId, done.ServiceInstanceId)
	return buildView(ctx, done, a.TenantID, a.Role, ""), code.Success, nil
}

func voidedOrEmpty(v []int64) []int64 {
	if v == nil {
		return []int64{}
	}
	return v
}

// afterClosed 非接受类终态（拒绝 / 撤回 / 超时 / 管理员取消）的留痕与通知。
func afterClosed(ctx context.Context, t *entity.InstanceTransfer, by logActor) {
	action := "transfer." + map[string]string{
		entity.TransferStatusRejected:       "rejected",
		entity.TransferStatusCancelled:      "cancel",
		entity.TransferStatusExpired:        "expired",
		entity.TransferStatusAdminCancelled: "admin_cancel",
	}[t.Status]
	// 发起方的实例记录里：撤回是自己做的，记自己；其余是对方 / 系统 / 平台，记系统
	actor := logActor{Type: entity.ActorSystem}
	if t.Status == entity.TransferStatusCancelled && by.Type == entity.ActorUser {
		actor = by
	}
	logAction(ctx, t, t.FromTenantId, actor, action, map[string]any{"transfer_no": t.TransferNo})
	notifyClosed(ctx, t)
	live.Notify(live.ModuleInstances, t.FromTenantId, t.ServiceInstanceId)
}

// logActor 写实例操作记录用的操作人。
type logActor struct {
	Type string
	ID   int64
	Name string
	IP   string
}

func actorUser(a Actor) logActor {
	return logActor{Type: entity.ActorUser, ID: a.UserID, Name: a.Name, IP: a.IP}
}

func logAction(ctx context.Context, t *entity.InstanceTransfer, tenantID int64, by logActor, action string, params map[string]any) {
	service_instance_service.RecordAction(ctx, t.ServiceInstanceId, tenantID,
		service_instance_service.LogActor{Type: by.Type, ID: by.ID, Name: by.Name, IP: by.IP},
		action, params, true, "", 0, 0)
}

// SweepExpired 把超过 72 小时没人处理的过户置为失效并通知双方。返回处理条数。
func SweepExpired(ctx context.Context) int {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		UPDATE instance_transfers
		   SET status = 'expired', handled_at = NOW(), handled_by_type = 'system', updated_at = NOW()
		 WHERE id IN (SELECT id FROM instance_transfers WHERE status = 'pending' AND expires_at <= NOW() LIMIT 200)
		   AND status = 'pending'
		 RETURNING *`)
	if err != nil {
		hlog.CtxWarnf(ctx, "transfer: sweep expired: %v", err)
		return 0
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.InstanceTransfer])
	if err != nil {
		hlog.CtxWarnf(ctx, "transfer: sweep scan: %v", err)
		return 0
	}
	for i := range list {
		afterClosed(ctx, &list[i], logActor{Type: entity.ActorSystem})
	}
	return len(list)
}
