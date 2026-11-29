package billing_engine

import (
	"Printf/backend_template/pkg/currency"
	"context"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/mq"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// runInvoiceGeneration 周期出账 (architecture §4.4 出账扣费 + §4.5)：
//
//  1. invoice 模式下，把每个实例的未计费用量计价后生成 invoice + invoice_items，
//     并把 usage_records 关联 invoice_item_id、置 billed=true；
//  2. 到期的后付费周期实例 (billing_type=postpaid 且 next_billing_at 已过)
//     追加一条周期费明细，并推进 next_billing_at 一个周期。
//
// 每租户一张账单（本次运行内合并），due_at = 生成时间 + InvoiceDueDays。
func runInvoiceGeneration(ctx context.Context, cfg *config.BillingConfig) {
	now := time.Now()

	// ---- 待出账来源 1：未计费用量（realtime 模式下由 metered_billing 处理，跳过）----
	var groups []*usageGroup
	if cfg.MeteredMode != "realtime" {
		groups = collectUnbilledUsage(ctx, now)
	}

	// ---- 待出账来源 2：到期的后付费周期费 ----
	recurring := collectDueRecurring(ctx, now)

	// 按租户合并
	type draftItem struct {
		serviceInstanceID int64
		description       string
		amount            decimal.Decimal
		usageQuantity     *string
		unitPrice         *string
		unit              string
		billingType       string
		usageRecordIDs    []int64
		advanceCycle      bool      // 周期费明细：出账后推进 next_billing_at（只挂在最后一期上）
		cycleStart        time.Time // 该期的起点（= 推进后的 current_cycle_start）
		cycleEnd          time.Time // 该期的终点（= 推进后的 next_billing_at）
		cycleAnchor       time.Time // 本轮读到的旧 next_billing_at，用作推进的乐观锁
	}
	byTenant := map[int64][]*draftItem{}
	var tenantOrder []int64
	addItem := func(tenantID int64, it *draftItem) {
		if _, ok := byTenant[tenantID]; !ok {
			tenantOrder = append(tenantOrder, tenantID)
		}
		byTenant[tenantID] = append(byTenant[tenantID], it)
	}

	for _, g := range groups {
		for _, m := range g.metrics {
			amount, unitPrice := priceMetric(ctx, g.productID, m.metricName, m.quantity)
			qty := money.Format4(m.quantity)
			up := unitPrice
			addItem(g.tenantID, &draftItem{
				serviceInstanceID: g.serviceInstanceID,
				description:       fmt.Sprintf("用量费用: %s (实例 %d)", m.metricName, g.serviceInstanceID),
				amount:            amount,
				usageQuantity:     &qty,
				unitPrice:         &up,
				unit:              m.unit,
				billingType:       "postpaid",
				usageRecordIDs:    m.recordIDs,
			})
		}
	}
	for _, r := range recurring {
		// 锚点是实例自己的 next_billing_at，不是 now：原来无论游标落后多久都只出
		// 一期的费、然后把游标直接跳到 now + 一个周期，中间所有周期永久收不到钱
		// （出账任务停跑或连续失败几天即触发）。这里逐期补齐到追上 now，每期一条明细。
		// maxRecurringCatchUp 是失控保护：真落后这么多期应当人工介入。
		periods := missedPeriods(r.nextBillingAt, now, r.billingCycle)
		for i, pd := range periods {
			addItem(r.tenantID, &draftItem{
				serviceInstanceID: r.serviceInstanceID,
				description: fmt.Sprintf("周期费用: %s (实例 %d, %s, %s ~ %s)",
					r.name, r.serviceInstanceID, r.billingCycle,
					pd.start.Format("2006-01-02"), pd.end.Format("2006-01-02")),
				amount:      r.price,
				billingType: "postpaid",
				// 游标只在最后一期推进一次，中间期不重复写 service_instances
				advanceCycle: i == len(periods)-1,
				cycleStart:   pd.start,
				cycleEnd:     pd.end,
				cycleAnchor:  r.nextBillingAt,
			})
		}
		if len(periods) > 1 {
			hlog.CtxWarnf(ctx, "invoice_generation: si=%d 周期费落后 %d 期（锚点 %s），本轮一并补出账",
				r.serviceInstanceID, len(periods), r.nextBillingAt.Format(time.RFC3339))
		}
	}

	for _, tenantID := range tenantOrder {
		items := byTenant[tenantID]
		total := decimal.Zero
		for _, it := range items {
			total = total.Add(it.amount)
		}

		// 按当前生效税率计税（价内拆分或价外加税；无税率则税额为 0）
		invTotal, invSubtotal, invTax := applyTax(ctx, total)

		// 单号撞车就换一个重试。
		//
		// 原来是 `INV + 秒级时间戳 + 租户%1000000`，同一秒对同一租户生成两张
		// 必撞 uk_invoices_invoice_no —— 存量 TestBillingLoopE2E 就一直挂在这，
		// 生产上出账任务重跑、或一个租户同秒产生两个计费周期同样会失败，
		// 后果是这个租户当期收不到账单。
		//
		// 现在单号带 6 位 crypto/rand 后缀（与手工出账同一个生成器，只有前缀不同），
		// 撞车概率极低；重试是兜底，因为"极低"不等于不会发生。
		// 重试整段事务而不只是换号：冲突发生在第一条 insert，事务已整体回滚，
		// 后面的 invoice_items / usage 标记 / 周期推进都没写进去，重来是干净的。
		var err error
		var doneInvoiceID int64
		var doneInvoiceNo string
		for attempt := 0; attempt < invoiceNoRetries; attempt++ {
			invoiceNo := newInvoiceNo(invoicePrefixPeriodic, now, tenantID)
			err = withTx(ctx, func(tx pgx.Tx) error {
				var invoiceID int64
				if err := tx.QueryRow(ctx, `
				INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end,
				                      total_amount, paid_amount, adjustment_amount, subtotal, tax_amount,
				                      status, invoice_type, currency, due_at, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, 0, 0, $6, $7, 0, 'periodic', $9, $8, NOW(), NOW())
				RETURNING id`,
					tenantID, invoiceNo, now.AddDate(0, -1, 0), now,
					money.Format(invTotal), money.Format(invSubtotal), money.Format(invTax),
					now.AddDate(0, 0, cfg.InvoiceDueDays), currency.Base(),
				).Scan(&invoiceID); err != nil {
					return fmt.Errorf("insert invoice: %w", err)
				}

				for _, it := range items {
					var itemID int64
					if err := tx.QueryRow(ctx, `
					INSERT INTO invoice_items (invoice_id, service_instance_id, description, amount,
					                           usage_quantity, unit_price, unit, billing_type, created_at)
					VALUES ($1, $2, $3, $4, $5, $6, $7, $8, NOW())
					RETURNING id`,
						invoiceID, it.serviceInstanceID, it.description, money.Format(it.amount),
						it.usageQuantity, it.unitPrice, nullIfEmpty(it.unit), it.billingType,
					).Scan(&itemID); err != nil {
						return fmt.Errorf("insert invoice_item: %w", err)
					}
					if len(it.usageRecordIDs) > 0 {
						// billed=false 守卫：即使有并发运行漏过 advisory lock，也不会把已计费
						// 用量二次计入。若实际标记行数少于预期，说明这批用量已被其它运行出账，
						// 回滚整张账单，避免向租户重复收费。
						tag, err := tx.Exec(ctx,
							`UPDATE usage_records SET billed = true, invoice_item_id = $1 WHERE id = ANY($2) AND billed = false`,
							itemID, it.usageRecordIDs)
						if err != nil {
							return fmt.Errorf("mark usage billed: %w", err)
						}
						if int(tag.RowsAffected()) != len(it.usageRecordIDs) {
							return fmt.Errorf("usage records already billed concurrently (want %d, marked %d)",
								len(it.usageRecordIDs), tag.RowsAffected())
						}
					}
					if it.advanceCycle {
						// 条件带 next_billing_at = 本轮读到的锚点：并发运行/重跑时只有
						// 一方能推进游标，推不动即说明这批周期已被另一次运行出账，
						// 回滚整张账单，避免向租户重复收费（与上面 usage 标记同一守则）。
						tag, err := tx.Exec(ctx, `
						UPDATE service_instances
						SET current_cycle_start = $2,
						    next_billing_at = $3,
						    current_cycle_end = $3,
						    updated_at = NOW()
						WHERE id = $1 AND next_billing_at = $4`,
							it.serviceInstanceID, it.cycleStart, it.cycleEnd, it.cycleAnchor)
						if err != nil {
							return fmt.Errorf("advance billing cycle: %w", err)
						}
						if tag.RowsAffected() != 1 {
							return fmt.Errorf("billing cycle of si %d advanced concurrently", it.serviceInstanceID)
						}
					}
				}

				doneInvoiceID = invoiceID
				doneInvoiceNo = invoiceNo
				hlog.CtxInfof(ctx, "invoice_generation: tenant=%d invoice=%s items=%d total=%s tax=%s",
					tenantID, invoiceNo, len(items), money.Format(invTotal), money.Format(invTax))
				return nil
			})
			if err == nil || !isUniqueViolation(err) {
				break
			}
			hlog.CtxWarnf(ctx, "invoice_generation: 单号 %s 撞车，重试第 %d 次", invoiceNo, attempt+1)
		}
		if err != nil {
			hlog.CtxErrorf(ctx, "invoice_generation: tenant=%d failed: %v", tenantID, err)
			continue
		}
		// 事件在事务提交后再发：publishBillingEvent 会同步发邮件/短信（网络 IO）。
		// 放在事务内会持 usage_records/service_instances 行锁跨越网络超时，且事务一旦
		// 回滚就发出了"账单已生成"的幽灵通知。与 CreateManualInvoice 的提交后发送对齐。
		publishBillingEvent(ctx, mq.SubjectInvoiceGenerated, map[string]any{
			"invoice_id": doneInvoiceID, "invoice_no": doneInvoiceNo,
			"tenant_id": tenantID, "total_amount": money.Format(invTotal),
		})
	}
}

// recurringInstance 到期需要出周期费的后付费实例
type recurringInstance struct {
	serviceInstanceID int64
	tenantID          int64
	name              string
	billingCycle      string
	price             decimal.Decimal
	nextBillingAt     time.Time // 推进锚点：从这里开始逐期补，不用 now
}

// maxRecurringCatchUp 单实例单轮最多补出账的周期数，防游标异常导致失控出账。
const maxRecurringCatchUp = 24

// billingPeriod 一个待出账周期的起止。
type billingPeriod struct{ start, end time.Time }

// missedPeriods 以 anchor 为起点逐期叠加，返回所有已到期（start <= now）的周期。
// anchor 已在未来时返回空；落后多期时返回多期，受 maxRecurringCatchUp 限制。
func missedPeriods(anchor, now time.Time, cycle string) []billingPeriod {
	var out []billingPeriod
	cur := anchor
	for !cur.After(now) && len(out) < maxRecurringCatchUp {
		next := addBillingCycleTime(cur, cycle)
		if !next.After(cur) { // 防御非法周期导致死循环
			break
		}
		out = append(out, billingPeriod{start: cur, end: next})
		cur = next
	}
	return out
}

// collectDueRecurring 取到期的周期费实例。
//
// 排除 billing_cycle='hourly'：小时计费实例每小时由 hourly_billing 直接扣款
// （月价封顶），出账引擎再按周期费出一张账单就是同一段时间收两遍钱。
func collectDueRecurring(ctx context.Context, now time.Time) []recurringInstance {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, tenant_id, name, COALESCE(billing_cycle, 'monthly'), current_price::numeric::text, next_billing_at
		FROM service_instances
		WHERE billing_type = 'postpaid' AND status = 1 AND deleted_at IS NULL
		  AND next_billing_at IS NOT NULL AND next_billing_at <= $1
		  AND billing_cycle IS NOT NULL
		  AND billing_cycle <> 'hourly'`, now)
	if err != nil {
		hlog.CtxErrorf(ctx, "billing engine: collect due recurring failed: %v", err)
		return nil
	}
	defer rows.Close()

	var out []recurringInstance
	for rows.Next() {
		var (
			r        recurringInstance
			priceStr string
		)
		if err := rows.Scan(&r.serviceInstanceID, &r.tenantID, &r.name, &r.billingCycle, &priceStr, &r.nextBillingAt); err != nil {
			continue
		}
		r.price = money.Parse(priceStr)
		out = append(out, r)
	}
	return out
}

// addBillingCycleTime 以 base 为起点叠加一个计费周期。
//
// 别名先经 pricing_service.NormalizeCycle 归一 —— 那张 cycleAliases 表是全系统
// 计费周期别名的唯一定义（half_yearly / 6m / 3m / 1m / 1y / quarterly / 中文 …）。
//
// 对齐之前这里只认规范值加 yearly/year：库里 billing_cycle='half_yearly' 或 '6m'
// 的实例（早期写入形态）落进 default 分支，
// **半年付被按一个月延期** —— 客户付了半年的钱只拿到一个月，
// 而且每个出账周期都会再收一次钱。
//
// biennially / triennially 也必须认。这两个周期只存在于**方案侧**
// （pricing_plans.billing_cycle 的取值里就列了它们，renewal_preview 也在算它们的
// 续费价），却没有对应的整型编号，所以 NormalizeCycle 的别名表里没有它们
// —— 那张表服务的是下单/购物车那条按整型走的路径（见 pricing_service 的
// cycleNames 注释）。归一化认不出时按原样再判一次，否则一张两年付的方案
// 每次出账只推一个月：客户付了两年的钱，服务期每月被扣一次，
// 而账单周期与实际服务期错开 23 个月。
//
// default 仍是按月：认不出的周期宁可少延（下个周期还会再出一次账、可人工纠正），
// 也不能多延（多延就是白送服务）。
func addBillingCycleTime(base time.Time, cycle string) time.Time {
	normalized := pricing_service.NormalizeCycle(cycle)
	if normalized == "" {
		normalized = strings.ToLower(strings.TrimSpace(cycle))
	}
	switch normalized {
	case "hourly":
		return base.Add(time.Hour)
	case "quarterly":
		return base.AddDate(0, 3, 0)
	case "semi_annually":
		return base.AddDate(0, 6, 0)
	case "annually":
		return base.AddDate(1, 0, 0)
	case "biennially":
		return base.AddDate(2, 0, 0)
	case "triennially":
		return base.AddDate(3, 0, 0)
	default: // monthly + 认不出的写法
		return base.AddDate(0, 1, 0)
	}
}

func nullIfEmpty(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
