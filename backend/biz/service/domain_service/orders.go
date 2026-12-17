package domain_service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/order_service"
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
//	结算/续费建单 → domain_order_items(status=unpaid)
//	订单付款 → ProvisionFromOrder → 本包的履约器 fulfillOrder：
//	    行置 queued，注册/转入先建 domain_names 行（pending / transferring），每行建一个 domain_tasks
//	任务运行器（tasks.go）逐个提交上游、轮询到出结果：
//	    成功 → 行 success、域名生效
//	    失败 → 行 failed → 自动退回余额（refunded）
//	    上游余额不足 → 行 suspended，通知管理员，后台一键重试
//	订单的履约状态写在 orders.extra.fulfillment：processing / done / partial（部分完成）/ failed
//	（orders.status 不动：付了款就是已支付；钱退了多少看退款单）。

func init() {
	service_instance_service.RegisterExtFulfiller("domain", fulfillOrder)
	order_service.RegisterExtOrderSummarizer(orderSummaries)
}

// insertOrderItem 在建单事务里写一条域名订单行。
func insertOrderItem(ctx context.Context, tx pgx.Tx, ord *entity.Order, domainID int64, p cartPayload, registrarName, amount, discount string, st itemSettings) error {
	paid := money.SubFloor0(amount, discount)
	_, err := tx.Exec(ctx, `INSERT INTO domain_order_items
		(order_id, tenant_id, domain_id, name, unicode_name, suffix, registrar, action, years, amount, discount, paid_amount,
		 status, settings, created_at, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,'unpaid',$13::jsonb,NOW(),NOW())`,
		ord.Id, ord.TenantId, domainID, p.Name, p.UnicodeName, p.Suffix, registrarName, p.Action, p.Years,
		money.Normalize(amount), money.Normalize(discount), paid, jsonStr(st))
	return err
}

func loadItems(ctx context.Context, q string, args ...any) []entity.DomainOrderItem {
	rows, err := globals.DB.Pool.Query(ctx, q, args...)
	if err != nil {
		hlog.CtxWarnf(ctx, "domain items query: %v", err)
		return nil
	}
	list, err := pgx.CollectRows(rows, postgres.RowToStructByNameLax[entity.DomainOrderItem])
	if err != nil {
		hlog.CtxWarnf(ctx, "domain items scan: %v", err)
		return nil
	}
	return list
}

const itemCols = `id, order_id, tenant_id, domain_id, name, unicode_name, suffix, registrar, action, years,
	amount::text AS amount, discount::text AS discount, paid_amount::text AS paid_amount, status, settings,
	refund_amount::text AS refund_amount, refund_no, fail_reason, created_at, updated_at`

func parseItemSettings(v any) itemSettings {
	m := toMap(v)
	return itemSettings{ContactID: int64Of(m, "contact_id"), DNSMode: strOf(m, "dns_mode"),
		NameServers: toStrings(m["name_servers"]), AutoRenew: boolOf(m, "auto_renew"), AuthCode: strOf(m, "auth_code")}
}

// fulfillOrder 订单付款后的履约器（幂等）：把这张单的未付款行转成上游任务。
func fulfillOrder(ctx context.Context, ord *entity.Order) (bool, error) {
	if ord == nil || !dbReady() {
		return false, nil
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_order_items WHERE order_id = $1`, ord.Id).Scan(&n); err != nil {
		return false, err
	}
	if n == 0 {
		return false, nil
	}
	items := loadItems(ctx, `SELECT `+itemCols+` FROM domain_order_items WHERE order_id = $1 AND status = 'unpaid' ORDER BY id`, ord.Id)
	var firstErr error
	for i := range items {
		if err := fulfillItem(ctx, ord, &items[i]); err != nil {
			hlog.CtxErrorf(ctx, "domain fulfill: order=%d item=%d: %v", ord.Id, items[i].Id, err)
			if firstErr == nil {
				firstErr = err
			}
		}
	}
	setFulfillment(ctx, ord.Id)
	KickTasks(ctx)
	return true, firstErr
}

// fulfillItem 一条行：建域名记录（注册/转入）+ 建任务，同一事务；行从 unpaid 抢到 queued 才做。
func fulfillItem(ctx context.Context, ord *entity.Order, it *entity.DomainOrderItem) error {
	st := parseItemSettings(it.Settings)
	var conflict bool
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		tag, err := tx.Exec(ctx, `UPDATE domain_order_items SET status = 'queued', updated_at = NOW() WHERE id = $1 AND status = 'unpaid'`, it.Id)
		if err != nil {
			return err
		}
		if tag.RowsAffected() == 0 {
			return nil // 别的路径已经处理过
		}
		domainID := it.DomainId
		switch it.Action {
		case entity.DomainActionRegister, entity.DomainActionTransfer:
			status, source := entity.DomainStatusPending, "register"
			if it.Action == entity.DomainActionTransfer {
				status, source = entity.DomainStatusTransferring, "transfer"
			}
			if _, err := tx.Exec(ctx, `SAVEPOINT dom`); err != nil {
				return err
			}
			err := tx.QueryRow(ctx, `INSERT INTO domain_names (tenant_id, name, unicode_name, suffix, registrar, contact_id, status, source,
				auto_renew, dns_mode, name_servers, created_at, updated_at)
				VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11::jsonb,NOW(),NOW()) RETURNING id`,
				it.TenantId, it.Name, it.UnicodeName, it.Suffix, it.Registrar, st.ContactID, status, source,
				st.AutoRenew, nonEmpty(st.DNSMode, "default"), jsonStr(nonNilStrings(st.NameServers))).Scan(&domainID)
			if err != nil {
				var pe *pgconn.PgError
				if errors.As(err, &pe) && pe.Code == "23505" {
					// 平台上已有这个域名（别人刚注册成功 / 同一域名两张单）：这一行直接判失败退款
					if _, err := tx.Exec(ctx, `ROLLBACK TO SAVEPOINT dom`); err != nil {
						return err
					}
					conflict = true
					return nil
				}
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE domain_order_items SET domain_id = $2 WHERE id = $1`, it.Id, domainID); err != nil {
				return err
			}
		}
		req := map[string]any{"years": it.Years, "contact_id": st.ContactID, "dns_mode": nonEmpty(st.DNSMode, "default"),
			"name_servers": nonNilStrings(st.NameServers)}
		if st.AuthCode != "" {
			req["auth_code"] = st.AuthCode
		}
		_, err = tx.Exec(ctx, `INSERT INTO domain_tasks (task_no, tenant_id, domain_id, order_item_id, order_id, registrar, action,
			name, status, request, next_run_at, actor_type, created_at, updated_at)
			VALUES ($1,$2,$3,$4,$5,$6,$7,$8,'queued',$9::jsonb,NOW(),'system',NOW(),NOW())
			ON CONFLICT (order_item_id) WHERE order_item_id > 0 DO NOTHING`,
			newTaskNo(), it.TenantId, domainID, it.Id, it.OrderId, it.Registrar, it.Action, it.Name, jsonStr(req))
		return err
	})
	if err != nil {
		return err
	}
	if conflict {
		failItem(ctx, it.Id, "", "域名已在平台上，无法重复注册", true)
	}
	return nil
}

func nonEmpty(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}

func nonNilStrings(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}

// failItem 一条订单行失败：置 failed，钱退回余额（refund=true 且实付 > 0），订单履约状态刷新。
// taskID 给了就一并写进通知；refund=false 用于「挂起后管理员放弃并退款」以外的场景不会出现，保留参数便于测试。
func failItem(ctx context.Context, itemID int64, taskNo, reason string, refund bool) {
	// 转移码失败了也不留：要重试得重新下单、重新填
	tag, err := globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'failed', fail_reason = $2,
		settings = settings - 'auth_code', updated_at = NOW()
		WHERE id = $1 AND status NOT IN ('failed','refunded','success','cancelled')`, itemID, truncate(reason, 500))
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET request = request - 'auth_code' WHERE order_item_id = $1 AND status IN ('failed','cancelled')`, itemID)
	if err != nil {
		hlog.CtxErrorf(ctx, "domain failItem %d: %v", itemID, err)
		return
	}
	items := loadItems(ctx, `SELECT `+itemCols+` FROM domain_order_items WHERE id = $1`, itemID)
	if len(items) == 0 {
		return
	}
	it := items[0]
	// 注册/转入失败：域名记录置 failed（释放唯一约束，域名可以再买）
	if it.DomainId > 0 && (it.Action == entity.DomainActionRegister || it.Action == entity.DomainActionTransfer) {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_names SET status = 'failed', live = false, updated_at = NOW()
			WHERE id = $1 AND status IN ('pending','transferring')`, it.DomainId)
	}
	refundNote := "无需退款"
	if refund && it.Status == entity.DomainItemFailed {
		if n := refundItem(ctx, &it); n != "" {
			refundNote = n
		}
	}
	setFulfillment(ctx, it.OrderId)
	if tag.RowsAffected() > 0 {
		sendTenant(ctx, it.TenantId, EventTaskFailed, "domain_task_failed", map[string]string{
			"name": displayName(it.UnicodeName, it.Name), "action": ActionLabel(it.Action), "reason": reason, "refund": refundNote,
		})
	}
}

// refundItem 把一条失败行的实付退回余额（幂等，tag = [domain_item:<id>]）。返回给用户看的退款说明。
func refundItem(ctx context.Context, it *entity.DomainOrderItem) string {
	if !money.IsPositive(it.PaidAmount) {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'refunded', updated_at = NOW() WHERE id = $1 AND status = 'failed'`, it.Id)
		return "本行实付 0 元，无需退款"
	}
	reason := fmt.Sprintf("域名%s失败自动退款 %s", ActionLabel(it.Action), displayName(it.UnicodeName, it.Name))
	res, err := refundHook(ctx, it.OrderId, it.PaidAmount, reason, fmt.Sprintf("[domain_item:%d]", it.Id))
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] domain refund item=%d order=%d amount=%s: %v", it.Id, it.OrderId, it.PaidAmount, err)
		amt := "0.00"
		nos := ""
		if res != nil {
			amt, nos = res.Amount, strings.Join(res.RefundNos, ",")
		}
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET refund_amount = $2, refund_no = $3,
			fail_reason = fail_reason || '；自动退款未完成：' || $4, updated_at = NOW() WHERE id = $1`, it.Id, amt, nos, truncate(err.Error(), 200))
		return "退款未自动完成，客服会尽快处理"
	}
	_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_order_items SET status = 'refunded', refund_amount = $2, refund_no = $3, updated_at = NOW()
		WHERE id = $1`, it.Id, res.Amount, strings.Join(res.RefundNos, ","))
	return "已退回余额 " + res.Amount + " 元"
}

func displayName(uni, ascii string) string {
	if uni != "" {
		return uni
	}
	return ascii
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// 订单履约状态（orders.extra.fulfillment）。
const (
	FulfillProcessing = "processing"
	FulfillDone       = "done"
	FulfillPartial    = "partial" // 部分完成：有的成功、有的失败（失败的已退款）
	FulfillFailed     = "failed"  // 全部失败（已退款）
	FulfillSuspended  = "suspended"
)

// setFulfillment 按订单里域名行的状态算出履约状态写回 orders.extra。
func setFulfillment(ctx context.Context, orderID int64) {
	var total, success, failed, suspended, pending int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*),
		COUNT(*) FILTER (WHERE status = 'success'),
		COUNT(*) FILTER (WHERE status IN ('failed','refunded')),
		COUNT(*) FILTER (WHERE status = 'suspended'),
		COUNT(*) FILTER (WHERE status IN ('queued','processing'))
		FROM domain_order_items WHERE order_id = $1 AND status NOT IN ('unpaid','cancelled')`, orderID).
		Scan(&total, &success, &failed, &suspended, &pending); err != nil || total == 0 {
		return
	}
	st := FulfillProcessing
	switch {
	case pending > 0:
		st = FulfillProcessing
	case suspended > 0:
		st = FulfillSuspended
	case failed == 0:
		st = FulfillDone
	case success == 0:
		st = FulfillFailed
	default:
		st = FulfillPartial
	}
	// 同一张订单里可能还有企业邮箱等别的非商品行：写分项，总状态由 order_service 合出来
	order_service.SetExtFulfillment(ctx, orderID, CartKind, st)
}

// orderSummaries 订单列表里纯域名订单的展示名：「域名注册 example.com」「域名续费 example.com 等 3 个」。
func orderSummaries(ctx context.Context, orderIDs []int64) map[int64]string {
	out := map[int64]string{}
	if len(orderIDs) == 0 || !dbReady() {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT order_id, MIN(action), MIN(COALESCE(NULLIF(unicode_name, ''), name)), COUNT(*)
		FROM domain_order_items WHERE order_id = ANY($1) GROUP BY order_id`, orderIDs)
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
		label := "域名" + ActionLabel(action) + " " + name
		if n > 1 {
			label += fmt.Sprintf(" 等 %d 个", n)
		}
		out[id] = label
	}
	return out
}

// ---------------------------------------------------------------- 订单视图

// OrderItemView 域名订单行（接口用）。
type OrderItemView struct {
	entity.DomainOrderItem
	OrderNo     string `json:"order_no"`
	OrderStatus int16  `json:"order_status"`
	// ContactID / DNSMode / AutoRenew 结算时的域名设置
	ContactID   int64    `json:"contact_id"`
	DNSMode     string   `json:"dns_mode"`
	NameServers []string `json:"name_servers"`
	AutoRenew   bool     `json:"auto_renew"`
	// Task 对应的上游任务（付款后才有）
	Task       *TaskBrief `json:"task,omitempty"`
	TenantName string     `json:"tenant_name,omitempty"`
}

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

// OrderView 一张订单的域名部分。
type OrderView struct {
	OrderId       int64           `json:"order_id"`
	OrderNo       string          `json:"order_no"`
	OrderStatus   int16           `json:"order_status"` // 0 待支付 1 已支付 2 已取消 3 已退款 4 已关闭
	PayableAmount string          `json:"payable_amount"`
	PaidAt        string          `json:"paid_at,omitempty"`
	Fulfillment   string          `json:"fulfillment"` // 空（未付款）/ processing / done / partial / failed / suspended
	Items         []OrderItemView `json:"items"`
}

func itemViews(ctx context.Context, items []entity.DomainOrderItem, withTenant bool) []OrderItemView {
	out := make([]OrderItemView, 0, len(items))
	if len(items) == 0 {
		return out
	}
	ids := make([]int64, 0, len(items))
	oids := make([]int64, 0, len(items))
	tids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.Id)
		oids = append(oids, it.OrderId)
		tids = append(tids, it.TenantId)
	}
	tasks := map[int64]*TaskBrief{}
	if rows, err := globals.DB.Pool.Query(ctx, `SELECT order_item_id, id, task_no, status, upstream_task_id, fail_code, last_error, submit_seq
		FROM domain_tasks WHERE order_item_id = ANY($1)`, ids); err == nil {
		for rows.Next() {
			var iid int64
			t := &TaskBrief{}
			if rows.Scan(&iid, &t.Id, &t.TaskNo, &t.Status, &t.UpstreamTaskId, &t.FailCode, &t.LastError, &t.SubmitSeq) == nil {
				tasks[iid] = t
			}
		}
		rows.Close()
	}
	orders := map[int64][2]any{}
	if rows, err := globals.DB.Pool.Query(ctx, `SELECT id, order_no, status FROM orders WHERE id = ANY($1)`, oids); err == nil {
		for rows.Next() {
			var id int64
			var no string
			var st int16
			if rows.Scan(&id, &no, &st) == nil {
				orders[id] = [2]any{no, st}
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
		v := OrderItemView{DomainOrderItem: it, ContactID: st.ContactID, DNSMode: st.DNSMode, NameServers: nonNilStrings(st.NameServers),
			AutoRenew: st.AutoRenew, Task: tasks[it.Id]}
		if o, ok := orders[it.OrderId]; ok {
			v.OrderNo, _ = o[0].(string)
			v.OrderStatus, _ = o[1].(int16)
			// 订单取消 / 关闭了，没付款的行展示成已取消（库里保持 unpaid 不动）
			if v.Status == entity.DomainItemUnpaid && (v.OrderStatus == 2 || v.OrderStatus == 4) {
				v.Status = entity.DomainItemCancelled
			}
		}
		if withTenant {
			v.TenantName = names[it.TenantId]
		}
		out = append(out, v)
	}
	return out
}

// GetOrder 一张订单的域名部分（tenantID=0 管理端）。
func GetOrder(ctx context.Context, tenantID, orderID int64) (*OrderView, *Err) {
	var (
		tid     int64
		no      string
		status  int16
		payable string
		paidAt  *time.Time
		fulfill string
	)
	err := globals.DB.Pool.QueryRow(ctx, `SELECT tenant_id, order_no, status, payable_amount::text, paid_at, COALESCE(extra->>'fulfillment', '')
		FROM orders WHERE id = $1`, orderID).Scan(&tid, &no, &status, &payable, &paidAt, &fulfill)
	if err != nil || (tenantID > 0 && tid != tenantID) {
		return nil, fail(code.OrderNotFound)
	}
	v := &OrderView{OrderId: orderID, OrderNo: no, OrderStatus: status, PayableAmount: money.Normalize(payable), Fulfillment: fulfill}
	if paidAt != nil {
		v.PaidAt = paidAt.Format("2006-01-02 15:04:05")
	}
	v.Items = itemViews(ctx, loadItems(ctx, `SELECT `+itemCols+` FROM domain_order_items WHERE order_id = $1 ORDER BY id`, orderID), tenantID == 0)
	return v, nil
}

// ItemFilter 域名订单行列表筛选。
type ItemFilter struct {
	TenantID int64
	OrderID  int64
	Status   string
	Action   string
	Keyword  string
	Page     int
	Limit    int
}

// ListOrderItems 域名订单行（客户端「域名订单」/ 管理端「域名订单与上游任务」）。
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
	if f.Status != "" {
		where = append(where, "i.status = "+arg(f.Status))
	}
	if f.Action != "" {
		where = append(where, "i.action = "+arg(f.Action))
	}
	if kw := strings.ToLower(strings.TrimSpace(f.Keyword)); kw != "" {
		p := arg("%" + kw + "%")
		where = append(where, "(i.name ILIKE "+p+" OR i.unicode_name ILIKE "+p+" OR EXISTS (SELECT 1 FROM orders o WHERE o.id = i.order_id AND o.order_no ILIKE "+p+"))")
	}
	cond := strings.Join(where, " AND ")
	var total int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM domain_order_items i WHERE `+cond, args...).Scan(&total)
	q := `SELECT ` + prefixCols(itemCols, "i.") + ` FROM domain_order_items i WHERE ` + cond +
		` ORDER BY i.id DESC LIMIT ` + itoa(limit) + ` OFFSET ` + itoa((page-1)*limit)
	return itemViews(ctx, loadItems(ctx, q, args...), f.TenantID == 0), total
}

// prefixCols 给列清单里的每个裸列名加表别名前缀（AS 别名保持不变）。
func prefixCols(cols, prefix string) string {
	parts := strings.Split(cols, ",")
	for i, p := range parts {
		p = strings.TrimSpace(p)
		parts[i] = prefix + p
	}
	return strings.Join(parts, ", ")
}

// kickMu 防止并发的 KickTasks 堆起来。
var kickMu sync.Mutex

// kickDisabled 测试里关掉异步踢任务，由测试自己同步调 RunDueTasks（结果可预期）。
var kickDisabled bool

// KickTasks 异步跑一轮到期任务（付款后马上提交上游，不用等定时任务）。
func KickTasks(ctx context.Context) {
	if kickDisabled || !kickMu.TryLock() {
		return
	}
	c := bg(ctx)
	go func() {
		defer kickMu.Unlock()
		defer func() {
			if r := recover(); r != nil {
				hlog.Errorf("domain kick tasks panic: %v", r)
			}
		}()
		cctx, cancel := context.WithTimeout(c, 2*time.Minute)
		defer cancel()
		RunDueTasks(cctx)
	}()
}
