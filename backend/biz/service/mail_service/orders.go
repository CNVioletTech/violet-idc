package mail_service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 订单履约：
//
//	结算（新购）/ 续费 / 加用户 / 升级建单 → mail_order_items(status=unpaid)
//	订单付款 → ProvisionFromOrder → 本包的履约器 fulfillOrder：
//	    新购：建 mail_mailboxes 行；填了域名的 → 行 queued + 建开通任务；没填的 → 邮箱「待绑定域名」、行 awaiting_domain，
//	          客户绑定域名时才建开通任务（bind.go）
//	    续费 / 加用户 / 升级：行 queued + 建任务
//	任务运行器（tasks.go）逐个提交上游、轮询到出结果：
//	    成功 → 行 success、邮箱生效 / 更新
//	    失败 → 行 failed → 自动退回余额（refunded）
//	    开通时域名不能用（domain_unavailable）→ 不退款，邮箱退回「待绑定域名」让客户换域名
//	    上游余额不足 → 行 suspended，通知管理员，后台一键重试
//	订单的履约状态：本业务的分项写进 orders.extra.fulfillment_parts.mail，总状态由 order_service 合出来。

func init() {
	service_instance_service.RegisterExtFulfiller(CartKind, fulfillOrder)
	order_service.RegisterExtOrderSummarizer(orderSummaries)
}

// refundHook 退款入口（测试可替换）。
var refundHook = payment_service.RefundOrderPartToBalance

type orderItem struct {
	action, provider, edition, editionTitle, domain string
	editionID, targetEditionID, mailboxID           int64
	users, addUsers, years, days                    int
	amount, discount                                string
	settings                                        itemSettings
}

// insertOrderItem 在建单事务里写一条邮箱订单行。
func insertOrderItem(ctx context.Context, tx pgx.Tx, ord *entity.Order, it orderItem) error {
	paid := money.SubFloor0(it.amount, it.discount)
	_, err := tx.Exec(ctx, `INSERT INTO mail_order_items
		(order_id, tenant_id, mailbox_id, provider, edition_id, edition, edition_title, target_edition_id, action, domain,
		 users, add_users, years, days, amount, discount, paid_amount, status, settings, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,$17,'unpaid',$18::jsonb,NOW(),NOW())`,
		ord.Id, ord.TenantId, it.mailboxID, it.provider, it.editionID, it.edition, it.editionTitle, it.targetEditionID,
		it.action, it.domain, it.users, it.addUsers, it.years, it.days,
		money.Normalize(it.amount), money.Normalize(it.discount), paid, jsonStr(it.settings))
	return err
}

const itemCols = `id, order_id, tenant_id, mailbox_id, provider, edition_id, edition, edition_title, target_edition_id,
	action, domain, users, add_users, years, days,
	amount::text AS amount, discount::text AS discount, paid_amount::text AS paid_amount, status, settings,
	refund_amount::text AS refund_amount, refund_no, fail_reason, created_at, updated_at`

func loadItems(ctx context.Context, q string, args ...any) []entity.MailOrderItem {
	rows, err := globals.DB.Pool.Query(ctx, q, args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "mail items query: %v", err)
		return nil
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.MailOrderItem])
	if err != nil {
		hlog.CtxWarnf(ctx, "mail items scan: %v", err)
		return nil
	}
	return list
}

func loadItem(ctx context.Context, id int64) (*entity.MailOrderItem, bool) {
	list := loadItems(ctx, `SELECT `+itemCols+` FROM mail_order_items WHERE id = $1`, id)
	if len(list) == 0 {
		return nil, false
	}
	return &list[0], true
}

// fulfillOrder 订单付款后的履约器（幂等）：把这张单的未付款行转成邮箱 / 上游任务。
func fulfillOrder(ctx context.Context, ord *entity.Order) (bool, error) {
	if ord == nil || !dbReady() {
		return false, nil
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_order_items WHERE order_id = $1`, ord.Id).Scan(&n); err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	items := loadItems(ctx, `SELECT `+itemCols+` FROM mail_order_items WHERE order_id = $1 AND status = 'unpaid' ORDER BY id`, ord.Id)
	var firstErr error
	for i := range items {
		if err := fulfillItem(ctx, &items[i]); err != nil {
			hlog.CtxErrorf(ctx, "mail fulfill: order=%d item=%d: %v", ord.Id, items[i].Id, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	setFulfillment(ctx, ord.Id)
	KickTasks(ctx)
	return true, firstErr
}

// taskRequest 一条订单行对应的任务入参。
func taskRequest(it *entity.MailOrderItem, mb *entity.MailMailbox) map[string]any {
	req := map[string]any{"users": it.Users, "edition": it.Edition}
	switch it.Action {
	case entity.MailActionCreate:
		req["years"] = it.Years
		req["domain"] = it.Domain
	case entity.MailActionRenew:
		req["years"] = it.Years
	case entity.MailActionAddUsers:
		req["add_users"] = it.AddUsers
	case entity.MailActionUpgrade:
		req["target_edition_id"] = it.TargetEditionId
		if mb != nil {
			req["from_edition"] = mb.Edition
		}
	}
	return req
}

func insertTask(ctx context.Context, tx pgx.Tx, it *entity.MailOrderItem, mailboxID int64, domain string, req map[string]any) error {
	_, err := tx.Exec(ctx, `INSERT INTO mail_tasks (task_no, tenant_id, mailbox_id, order_item_id, order_id, provider, action,
		domain, status, request, next_run_at, actor_type, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'queued',$9::jsonb,NOW(),'system',NOW(),NOW())
		ON CONFLICT (order_item_id) WHERE order_item_id > 0 DO NOTHING`,
		newTaskNo(), it.TenantId, mailboxID, it.Id, it.OrderId, it.Provider, it.Action, domain, jsonStr(req))
	return err
}

// fulfillItem 一条行：新购建邮箱（+ 有域名就建开通任务），其余建任务；同一事务，行从 unpaid 抢到才做。
func fulfillItem(ctx context.Context, it *entity.MailOrderItem) error {
	st := parseItemSettings(it.Settings)
	conflict := false
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE mail_order_items SET status = 'queued', updated_at = NOW() WHERE id = $1 AND status = 'unpaid'`, it.Id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // 别的路径已经处理过
		}
		if it.Action != entity.MailActionCreate {
			mb, _ := loadMailboxIn(ctx, tx, 0, it.MailboxId)
			return insertTask(ctx, tx, it, it.MailboxId, it.Domain, taskRequest(it, mb))
		}
		var mailboxID int64
		insert := func(domain, uni, status, reason string) error {
			return tx.QueryRow(ctx, `INSERT INTO mail_mailboxes (tenant_id, provider, edition_id, edition, edition_title, domain,
				unicode_domain, users, years, status, auto_renew, fail_reason, live, created_at, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,NOW(),NOW()) RETURNING id`,
				it.TenantId, it.Provider, it.EditionId, it.Edition, it.EditionTitle, domain, uni, it.Users, it.Years,
				status, st.AutoRenew, reason, domain != "").Scan(&mailboxID)
		}
		domain := it.Domain
		if domain != "" {
			if _, err := tx.Exec(ctx, `SAVEPOINT mb`); err != nil {
				return err
			}
			err := insert(domain, nonEmpty(st.UnicodeDomain, domain), entity.MailStatusOpening, "")
			if err != nil {
				var pe *pgconn.PgError
				if !errors.As(err, &pe) || pe.Code != "23505" {
					return err
				}
				// 付款前后这个域名被别的邮箱占了：邮箱照建，退回「待绑定域名」让客户换一个，不退款
				if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT mb`); err != nil {
					return err
				}
				domain, conflict = "", true
				if err := insert("", "", entity.MailStatusPendingDomain,
					fmt.Sprintf("域名 %s 已被别的企业邮箱使用，请换一个域名绑定", nonEmpty(st.UnicodeDomain, it.Domain))); err != nil {
					return err
				}
			}
		} else if err := insert("", "", entity.MailStatusPendingDomain, ""); err != nil {
			return err
		}
		if domain == "" {
			_, err := tx.Exec(ctx, `UPDATE mail_order_items SET mailbox_id = $2, domain = '', status = 'awaiting_domain', updated_at = NOW()
				WHERE id = $1`, it.Id, mailboxID)
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE mail_order_items SET mailbox_id = $2 WHERE id = $1`, it.Id, mailboxID); err != nil {
			return err
		}
		return insertTask(ctx, tx, it, mailboxID, domain, taskRequest(it, nil))
	})
	if err == nil && conflict {
		sendTenant(ctx, it.TenantId, EventDomainRejected, "mail_domain_rejected", map[string]string{
			"domain": nonEmpty(st.UnicodeDomain, it.Domain), "reason": "已被别的企业邮箱使用"})
	}
	return err
}

// failItem 一条订单行失败：置 failed，钱退回余额（refund=true 且实付 > 0），订单履约状态刷新。
func failItem(ctx context.Context, itemID int64, reason string, refund bool) {
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'failed', fail_reason = $2, updated_at = NOW()
		WHERE id = $1 AND status NOT IN ('failed','refunded','success','cancelled')`, itemID, truncate(reason, 500))
	if err != nil {
		hlog.CtxErrorf(ctx, "mail failItem %d: %v", itemID, err)
		return
	}
	it, ok := loadItem(ctx, itemID)
	if !ok {
		return
	}
	// 开通失败：邮箱置 failed（释放域名唯一约束，可以再买）
	if it.MailboxId > 0 && it.Action == entity.MailActionCreate {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_mailboxes SET status = 'failed', live = false, fail_reason = $2, updated_at = NOW()
			WHERE id = $1 AND status IN ('opening','pending_domain')`, it.MailboxId, truncate(reason, 500))
	}
	refundNote := "无需退款"
	if refund && it.Status == entity.MailItemFailed {
		if n := refundItem(ctx, it); n != "" {
			refundNote = n
		}
	}
	setFulfillment(ctx, it.OrderId)
	if tag.RowsAffected() > 0 {
		sendTenant(ctx, it.TenantId, EventTaskFailed, "mail_task_failed", map[string]string{
			"domain": domainOrPending(it.Domain), "action": ActionLabel(it.Action), "reason": reason, "refund": refundNote,
		})
	}
}

func domainOrPending(d string) string {
	if d == "" {
		return "（未绑定域名）"
	}
	return d
}

// refundItem 把一条失败行的实付退回余额（幂等，tag = [mail_item:<id>]）。返回给用户看的退款说明。
func refundItem(ctx context.Context, it *entity.MailOrderItem) string {
	if !money.IsPositive(it.PaidAmount) {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'refunded', updated_at = NOW() WHERE id = $1 AND status = 'failed'`, it.Id)
		return "本行实付 0 元，无需退款"
	}
	reason := fmt.Sprintf("企业邮箱%s失败自动退款 %s", ActionLabel(it.Action), domainOrPending(it.Domain))
	res, err := refundHook(ctx, it.OrderId, it.PaidAmount, reason, fmt.Sprintf("[mail_item:%d]", it.Id))
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] mail refund item=%d order=%d amount=%s: %v", it.Id, it.OrderId, it.PaidAmount, err)
		amt, nos := "0.00", ""
		if res != nil {
			amt, nos = res.Amount, strings.Join(res.RefundNos, ",")
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET refund_amount = $2, refund_no = $3,
			fail_reason = fail_reason || '；自动退款未完成：' || $4, updated_at = NOW() WHERE id = $1`, it.Id, amt, nos, truncate(err.Error(), 200))
		return "退款未自动完成，客服会尽快处理"
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_order_items SET status = 'refunded', refund_amount = $2, refund_no = $3, updated_at = NOW()
		WHERE id = $1`, it.Id, res.Amount, strings.Join(res.RefundNos, ","))
	return "已退回余额 " + res.Amount + " 元"
}

// setFulfillment 按订单里邮箱行的状态算出本业务的履约分项（待绑定域名的算已交付）。
func setFulfillment(ctx context.Context, orderID int64) {
	var total, success, failed, suspended, pending int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*),
		COUNT(*) FILTER (WHERE status IN ('success','awaiting_domain')),
		COUNT(*) FILTER (WHERE status IN ('failed','refunded')),
		COUNT(*) FILTER (WHERE status = 'suspended'),
		COUNT(*) FILTER (WHERE status IN ('queued','processing'))
		FROM mail_order_items WHERE order_id = $1 AND status NOT IN ('unpaid','cancelled')`, orderID).
		Scan(&total, &success, &failed, &suspended, &pending); err != nil || total == 0 {
		return
	}
	st := order_service.FulfillProcessing
	switch {
	case pending > 0:
	case suspended > 0:
		st = order_service.FulfillSuspended
	case failed == 0:
		st = order_service.FulfillDone
	case success == 0:
		st = order_service.FulfillFailed
	default:
		st = order_service.FulfillPartial
	}
	order_service.SetExtFulfillment(ctx, orderID, CartKind, st)
}

// orderSummaries 订单列表里纯邮箱订单的展示名：「企业邮箱开通 example.com」「企业邮箱续费 example.com 等 2 个」。
func orderSummaries(ctx context.Context, orderIDs []int64) map[int64]string {
	out := map[int64]string{}
	if len(orderIDs) == 0 || !dbReady() {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT order_id, MIN(action), MIN(COALESCE(NULLIF(domain, ''), edition_title)), COUNT(*)
		FROM mail_order_items WHERE order_id = ANY($1) GROUP BY order_id`, orderIDs)
	if err != nil {
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		var action, name string
		var n int
		if rows.Scan(&id, &action, &name, &n) != nil {
			continue
		}
		label := "企业邮箱" + ActionLabel(action) + " " + name
		if n > 1 {
			label += fmt.Sprintf(" 等 %d 个", n)
		}
		out[id] = label
	}
	return out
}

// ---------------------------------------------------------------- 订单视图

// TaskBrief 任务摘要。
type TaskBrief struct {
	Id             int64  `json:"id"`
	TaskNo         string `json:"task_no"`
	Status         string `json:"status"`
	UpstreamTaskId string `json:"upstream_task_id"`
	FailCode       string `json:"fail_code"`
	LastError      string `json:"last_error"`
	SubmitSeq      int    `json:"submit_seq"`
}

// OrderItemView 邮箱订单行（接口用）。
type OrderItemView struct {
	entity.MailOrderItem
	ActionLabel       string     `json:"action_label"`
	UnicodeDomain     string     `json:"unicode_domain"`
	OrderNo           string     `json:"order_no"`
	OrderStatus       int16      `json:"order_status"`
	AutoRenew         bool       `json:"auto_renew"`
	TargetEditionName string     `json:"target_edition_title,omitempty"`
	Task              *TaskBrief `json:"task,omitempty"`
	TenantName        string     `json:"tenant_name,omitempty"`
}

// OrderView 一张订单的企业邮箱部分。
type OrderView struct {
	OrderId       int64           `json:"order_id"`
	OrderNo       string          `json:"order_no"`
	OrderStatus   int16           `json:"order_status"` // 0 待支付 1 已支付 2 已取消 3 已退款 4 已关闭
	PayableAmount string          `json:"payable_amount"`
	PaidAt        string          `json:"paid_at,omitempty"`
	Fulfillment   string          `json:"fulfillment"` // 整张订单的履约状态（含同单的域名等）
	MailPart      string          `json:"mail_fulfillment"`
	Items         []OrderItemView `json:"items"`
}

func itemViews(ctx context.Context, items []entity.MailOrderItem, withTenant bool) []OrderItemView {
	out := make([]OrderItemView, 0, len(items))
	if len(items) == 0 {
		return out
	}
	ids, oids, tids := []int64{}, []int64{}, []int64{}
	for _, it := range items {
		ids = append(ids, it.Id)
		oids = append(oids, it.OrderId)
		tids = append(tids, it.TenantId)
	}
	tasks := map[int64]*TaskBrief{}
	if rows, err := globals.DB.Pool.Query(ctx, `SELECT order_item_id, id, task_no, status, upstream_task_id, fail_code, last_error, submit_seq
		FROM mail_tasks WHERE order_item_id = ANY($1)`, ids); err == nil {
		for rows.Next() {
			var iid int64
			t := &TaskBrief{}
			if rows.Scan(&iid, &t.Id, &t.TaskNo, &t.Status, &t.UpstreamTaskId, &t.FailCode, &t.LastError, &t.SubmitSeq) == nil {
				tasks[iid] = t
			}
		}
		rows.Close()
	}
	type ordInfo struct {
		no string
		st int16
	}
	orders := map[int64]ordInfo{}
	if rows, err := globals.DB.Pool.Query(ctx, `SELECT id, order_no, status FROM orders WHERE id = ANY($1)`, oids); err == nil {
		for rows.Next() {
			var id int64
			var o ordInfo
			if rows.Scan(&id, &o.no, &o.st) == nil {
				orders[id] = o
			}
		}
		rows.Close()
	}
	var names map[int64]string
	if withTenant {
		names = tenantNames(ctx, tids)
	}
	for _, it := range items {
		st := parseItemSettings(it.Settings)
		v := OrderItemView{MailOrderItem: it, ActionLabel: ActionLabel(it.Action), UnicodeDomain: nonEmpty(st.UnicodeDomain, it.Domain),
			AutoRenew: st.AutoRenew, Task: tasks[it.Id]}
		if it.TargetEditionId > 0 {
			if t, ok := editionByID(ctx, it.TargetEditionId); ok {
				p, _ := providerForExisting(ctx, t.Provider)
				v.TargetEditionName = editionTitle(t, p)
			}
		}
		if o, ok := orders[it.OrderId]; ok {
			v.OrderNo, v.OrderStatus = o.no, o.st
			if v.Status == entity.MailItemUnpaid && (o.st == 2 || o.st == 4) {
				v.Status = entity.MailItemCancelled
			}
		}
		if withTenant {
			v.TenantName = names[it.TenantId]
		}
		out = append(out, v)
	}
	return out
}

// GetOrder 一张订单的企业邮箱部分（tenantID=0 管理端）。
func GetOrder(ctx context.Context, tenantID, orderID int64) (*OrderView, *Err) {
	var (
		tid      int64
		no       string
		status   int16
		payable  string
		paidAt   *time.Time
		fulfill  string
		mailPart string
	)
	err := globals.DB.Pool.QueryRow(ctx, `SELECT tenant_id, order_no, status, payable_amount::text, paid_at,
		COALESCE(extra->>'fulfillment', ''), COALESCE(extra->'fulfillment_parts'->>'mail', '')
		FROM orders WHERE id = $1`, orderID).Scan(&tid, &no, &status, &payable, &paidAt, &fulfill, &mailPart)
	if err != nil || (tenantID > 0 && tid != tenantID) {
		return nil, fail(code.OrderNotFound)
	}
	v := &OrderView{OrderId: orderID, OrderNo: no, OrderStatus: status, PayableAmount: money.Normalize(payable),
		Fulfillment: fulfill, MailPart: mailPart}
	if paidAt != nil {
		v.PaidAt = fmtTime(*paidAt)
	}
	v.Items = itemViews(ctx, loadItems(ctx, `SELECT `+itemCols+` FROM mail_order_items WHERE order_id = $1 ORDER BY id`, orderID), tenantID == 0)
	return v, nil
}

// ItemFilter 邮箱订单行列表筛选。
type ItemFilter struct {
	TenantID  int64
	OrderID   int64
	MailboxID int64
	Status    string
	Action    string
	Keyword   string
	Page      int
	Limit     int
}

// ListOrderItems 邮箱订单行（客户端「邮箱订单」/ 管理端「订单与上游任务」）。
func ListOrderItems(ctx context.Context, f ItemFilter) ([]OrderItemView, int64) {
	page, limit := clampPage(f.Page, f.Limit)
	where := []string{"1=1"}
	args := []any{}
	arg := func(v any) string { args = append(args, v); return "$" + itoa(len(args)) }
	if f.TenantID > 0 {
		where = append(where, "i.tenant_id = "+arg(f.TenantID))
	}
	if f.OrderID > 0 {
		where = append(where, "i.order_id = "+arg(f.OrderID))
	}
	if f.MailboxID > 0 {
		where = append(where, "i.mailbox_id = "+arg(f.MailboxID))
	}
	if f.Status != "" {
		where = append(where, "i.status = "+arg(f.Status))
	}
	if f.Action != "" {
		where = append(where, "i.action = "+arg(f.Action))
	}
	if kw := strings.ToLower(strings.TrimSpace(f.Keyword)); kw != "" {
		p := arg("%" + kw + "%")
		where = append(where, "(i.domain ILIKE "+p+" OR EXISTS (SELECT 1 FROM orders o WHERE o.id = i.order_id AND o.order_no ILIKE "+p+"))")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM mail_order_items i WHERE `+cond, args...).Scan(&total)
	q := `SELECT ` + prefixCols(itemCols, "i.") + ` FROM mail_order_items i WHERE ` + cond +
		` ORDER BY i.id DESC LIMIT ` + itoa(limit) + ` OFFSET ` + itoa((page-1)*limit)
	return itemViews(ctx, loadItems(ctx, q, args...), f.TenantID == 0), total
}

func prefixCols(cols, prefix string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		parts[i] = prefix + strings.TrimSpace(p)
	}
	return strings.Join(parts, ", ")
}

// kickMu 防止并发的 KickTasks 堆起来。
var kickMu sync.Mutex

// kickDisabled 测试里关掉异步踢任务，由测试自己同步调 RunDueTasks。
var kickDisabled bool

// KickTasks 异步跑一轮到期任务（付款 / 绑定域名后马上提交上游，不用等定时任务）。
// 不是常驻协程：一轮跑完就退出，常规调度在定时任务 mail_task_runner 里。
func KickTasks(ctx context.Context) {
	if kickDisabled || !kickMu.TryLock() {
		return
	}
	c := bg(ctx)
	go func() {
		defer kickMu.Unlock()
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("mail kick tasks panic: %v", r)
			}
		}()
		cctx, cancel := context.WithTimeout(c, 2*time.Minute)
		defer cancel()
		RunDueTasks(cctx)
	}()
}
