// 管理端手工出账（product-decisions.md §8）。
//
// 放在 billing_engine 而不是 billing_service：手工账单和定时账单必须完全同构 ——
// 同一套税率（applyTax）、同一个事务封装（withTx）、同一条 invoice.generated 事件。
// 放到别的包就得把这三样各抄一遍，抄出来的那份迟早和这份分叉。
//
// 单号生成两条路径共用 newInvoiceNo（随机后缀 + 撞了换号重试），只有前缀不同
// （INVM 手工 / INV 定时），事后对账能分辨来源。
// 原先定时那条是 `INV + 秒级时间戳 + 租户后 6 位`，同一秒内对同一租户生成两次
// 必撞 uk_invoices_invoice_no —— 存量 TestBillingLoopE2E 就是这么挂的，现已一并收敛。
package billing_engine

import (
	"Printf/backend_template/pkg/currency"
	"context"
	"crypto/rand"
	"encoding/binary"
	"fmt"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/mq"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
)

// ManualInvoiceItem 手工账单的一条明细。
type ManualInvoiceItem struct {
	// ServiceInstanceId 可选，关联到某台实例（0 = 不关联，比如线下服务费）
	ServiceInstanceId int64  `json:"service_instance_id"`
	Description       string `json:"description"`
	Amount            string `json:"amount"`
	// BillingType 明细的计费类型，留空按 one_time（列 NOT NULL）
	BillingType string `json:"billing_type"`
}

// ManualInvoiceReq 手工出账入参。
type ManualInvoiceReq struct {
	TenantId int64               `json:"tenant_id"`
	Items    []ManualInvoiceItem `json:"items"`
	// DueDays 到期天数，<=0 时取 7
	DueDays int `json:"due_days"`
	// InvoiceType 账单类型，留空按 one_time（区别于定时任务的 periodic）
	InvoiceType string `json:"invoice_type"`
	Remark      string `json:"remark"`
	// PeriodStart / PeriodEnd Unix 秒，留空则账期取 [now, now]
	PeriodStart int64 `json:"period_start"`
	PeriodEnd   int64 `json:"period_end"`
}

// ManualInvoiceResp 出账结果。
type ManualInvoiceResp struct {
	InvoiceId   int64  `json:"invoice_id"`
	InvoiceNo   string `json:"invoice_no"`
	TotalAmount string `json:"total_amount"`
	Subtotal    string `json:"subtotal"`
	TaxAmount   string `json:"tax_amount"`
	DueAt       string `json:"due_at"`
}

// invoiceNoRetries 单号撞车后的重试次数,定时出账与手工出账共用。
const invoiceNoRetries = 5

// CreateManualInvoice 管理端手工建一张账单。
//
// 与定时出账一致的部分：按当前生效税率计税、整张账单一个事务、发
// invoice.generated 事件（欠费状态机/催缴提醒因此照常接管这张账单）。
// 不一致的部分只有单号生成策略（见包顶注释）与 invoice_type 默认值。
func CreateManualInvoice(ctx context.Context, req *ManualInvoiceReq) (*ManualInvoiceResp, int) {
	if req == nil || req.TenantId <= 0 || len(req.Items) == 0 {
		return nil, code.BillingCreateFailed
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return nil, code.BillingCreateFailed
	}

	// 租户必须存在，否则出一张挂在不存在租户下的账单，谁也收不到
	var exists bool
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM tenants WHERE id = $1 AND deleted_at IS NULL)`,
		req.TenantId).Scan(&exists); err != nil || !exists {
		return nil, code.TenantNotFound
	}

	total := decimal.Zero
	for i := range req.Items {
		it := &req.Items[i]
		if it.Description == "" {
			return nil, code.BillingCreateFailed
		}
		amt := money.Parse(it.Amount)
		// 金额必须为正：负数明细等价于"退款"，那条路径是 adjustment_amount / refund，
		// 不能借手工出账绕过（否则对账上会出现无来源的负向收入）
		if !amt.IsPositive() {
			return nil, code.BillingCreateFailed
		}
		it.Amount = money.Format(amt)
		if it.BillingType == "" {
			it.BillingType = "one_time"
		}
		total = total.Add(amt)
	}

	now := time.Now()
	dueDays := req.DueDays
	if dueDays <= 0 {
		dueDays = 7
	}
	periodStart, periodEnd := now, now
	if req.PeriodStart > 0 {
		periodStart = time.Unix(req.PeriodStart, 0)
	}
	if req.PeriodEnd > 0 {
		periodEnd = time.Unix(req.PeriodEnd, 0)
	}
	invoiceType := req.InvoiceType
	if invoiceType == "" {
		invoiceType = "one_time"
	}
	dueAt := now.AddDate(0, 0, dueDays)

	invTotal, invSubtotal, invTax := applyTax(ctx, total)

	var (
		invoiceID int64
		invoiceNo string
	)
	var lastErr error
	for attempt := 0; attempt < invoiceNoRetries; attempt++ {
		candidate := manualInvoiceNo(now, req.TenantId)
		err := withTx(ctx, func(tx pgx.Tx) error {
			if err := tx.QueryRow(ctx, `
				INSERT INTO invoices (tenant_id, invoice_no, billing_period_start, billing_period_end,
				                      total_amount, paid_amount, adjustment_amount, subtotal, tax_amount,
				                      status, invoice_type, currency, due_at, remark, created_at, updated_at)
				VALUES ($1, $2, $3, $4, $5, 0, 0, $6, $7, 0, $8, $11, $9, NULLIF($10, ''), NOW(), NOW())
				RETURNING id`,
				req.TenantId, candidate, periodStart, periodEnd,
				money.Format(invTotal), money.Format(invSubtotal), money.Format(invTax),
				invoiceType, dueAt, req.Remark, currency.Base(),
			).Scan(&invoiceID); err != nil {
				return fmt.Errorf("insert invoice: %w", err)
			}
			for _, it := range req.Items {
				var siID any
				if it.ServiceInstanceId > 0 {
					siID = it.ServiceInstanceId
				}
				if _, err := tx.Exec(ctx, `
					INSERT INTO invoice_items (invoice_id, service_instance_id, description, amount,
					                           billing_type, created_at)
					VALUES ($1, $2, $3, $4, $5, NOW())`,
					invoiceID, siID, it.Description, it.Amount, it.BillingType); err != nil {
					return fmt.Errorf("insert invoice_item: %w", err)
				}
			}
			return nil
		})
		if err == nil {
			invoiceNo = candidate
			lastErr = nil
			break
		}
		lastErr = err
		if !isUniqueViolation(err) {
			break
		}
		hlog.CtxWarnf(ctx, "manual_invoice: 单号 %s 撞车，重试第 %d 次", candidate, attempt+1)
	}
	if lastErr != nil {
		hlog.CtxErrorf(ctx, "manual_invoice: tenant=%d 出账失败: %v", req.TenantId, lastErr)
		return nil, code.BillingCreateFailed
	}

	publishBillingEvent(ctx, mq.SubjectInvoiceGenerated, map[string]any{
		"invoice_id": invoiceID, "invoice_no": invoiceNo,
		"tenant_id": req.TenantId, "total_amount": money.Format(invTotal),
		"manual": true,
	})
	hlog.CtxInfof(ctx, "manual_invoice: tenant=%d invoice=%s items=%d total=%s tax=%s",
		req.TenantId, invoiceNo, len(req.Items), money.Format(invTotal), money.Format(invTax))

	return &ManualInvoiceResp{
		InvoiceId:   invoiceID,
		InvoiceNo:   invoiceNo,
		TotalAmount: money.Format(invTotal),
		Subtotal:    money.Format(invSubtotal),
		TaxAmount:   money.Format(invTax),
		DueAt:       dueAt.Format(time.RFC3339),
	}, code.BillingSuccess
}

// 账单号前缀：区分来源，事后对账时能一眼看出是定时出账还是运营手工补的。
const (
	invoicePrefixPeriodic = "INV"  // 定时出账
	invoicePrefixManual   = "INVM" // 管理端手工出账
)

// newInvoiceNo 生成账单号：前缀 + yyyymmddHHMMSS + 租户后 4 位 + 6 位随机。
//
// 为什么要随机位：原来定时出账用的是 `INV + 秒级时间戳 + 租户%1000000`，
// 同一秒内对同一租户生成两张就必然撞 uk_invoices_invoice_no。这不是理论问题
// —— 存量 TestBillingLoopE2E 一直挂在这个冲突上；生产上只要出账任务重跑、
// 或一个租户同秒产生两个计费周期，就会失败。
//
// 随机位取自 crypto/rand 而不是 math/rand：多副本部署时 math/rand 默认种子
// 相同，几个实例会生成同一串"随机"数，等于没随机。
func newInvoiceNo(prefix string, now time.Time, tenantID int64) string {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		// 拿不到随机数就退化到纳秒，仍比"秒级时间戳"精细 6 个数量级
		binary.BigEndian.PutUint64(b[:], uint64(time.Now().UnixNano()))
	}
	suffix := binary.BigEndian.Uint64(b[:]) % 1000000
	return fmt.Sprintf("%s%s%04d%06d", prefix, now.Format("20060102150405"), tenantID%10000, suffix)
}

// manualInvoiceNo 手工出账单号。
func manualInvoiceNo(now time.Time, tenantID int64) string {
	return newInvoiceNo(invoicePrefixManual, now, tenantID)
}

// isUniqueViolation 判断是否唯一键冲突（PostgreSQL 23505）
func isUniqueViolation(err error) bool {
	for err != nil {
		if pgErr, ok := err.(*pgconn.PgError); ok {
			return pgErr.Code == "23505"
		}
		type unwrapper interface{ Unwrap() error }
		u, ok := err.(unwrapper)
		if !ok {
			return false
		}
		err = u.Unwrap()
	}
	return false
}
