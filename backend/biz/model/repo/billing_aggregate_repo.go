// BillingRepo 账单领域聚合仓储
// 聚合 invoices + invoice_items 两张表，提供账单的列表/详情/支付/作废/调整等高层操作。
//
// 注意：模块名 billing 与实体名 Invoice/InvoiceItem 不冲突，
// 因此本聚合 Repo 使用独立的接口（BillingRepo），不复用 InvoiceRepo。

package repo

import (
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"
	pgtypes "Printf/backend_template/pkg/postgres/types"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// ============ 输入/输出类型 ============

// ListInvoiceReq 用户端账单列表请求
type ListInvoiceReq struct {
	Page        int32   `db:"page" json:"page"`
	Limit       int32   `db:"limit" json:"limit"`
	TenantId    *int64  `db:"tenant_id" json:"tenant_id"`
	UserId      *int64  `db:"user_id" json:"user_id"`
	InvoiceNo   *string `db:"invoice_no" json:"invoice_no"`
	InvoiceType *int32  `db:"invoice_type" json:"invoice_type"`
	Status      *int32  `db:"status" json:"status"`
	StartTime   *string `db:"start_time" json:"start_time"`
	EndTime     *string `db:"end_time" json:"end_time"`
}

// InvoiceItemView 账单明细视图（与 hertz.InvoiceItemInfo 字段对齐，便于 utils.Copy）
type InvoiceItemView struct {
	Id                int64            `db:"id" json:"id"`
	InvoiceId         int64            `db:"invoice_id" json:"invoice_id"`
	ServiceInstanceId int64            `db:"service_instance_id" json:"service_instance_id"`
	Description       string           `db:"description" json:"description"`
	Amount            string           `db:"amount" json:"amount"`
	UsageQuantity     string           `db:"quantity" json:"quantity"`
	UnitPrice         string           `db:"unit_price" json:"unit_price"`
	Subtotal          string           `db:"subtotal" json:"subtotal"`
	BillingType       string           `db:"billing_type" json:"billing_type"`
	CreatedAt         pgtypes.JsonTime `db:"created_at" json:"created_at"`
}

// InvoiceView 账单聚合视图（账单 + 明细，与 hertz.InvoiceInfo 字段对齐）
type InvoiceView struct {
	Id                 int64                    `db:"id" json:"id"`
	InvoiceNo          string                   `db:"invoice_no" json:"invoice_no"`
	TenantId           int64                    `db:"tenant_id" json:"tenant_id"`
	BillingPeriodStart pgtypes.JsonTime         `db:"billing_period_start" json:"billing_period_start"`
	BillingPeriodEnd   pgtypes.JsonTime         `db:"billing_period_end" json:"billing_period_end"`
	TotalAmount        string                   `db:"total_amount" json:"total_amount"`
	PaidAmount         string                   `db:"paid_amount" json:"paid_amount"`
	AdjustmentAmount   string                   `db:"adjustment_amount" json:"adjustment_amount"`
	PayableAmount      string                   `db:"payable_amount" json:"payable_amount"`
	Status             int32                    `db:"status" json:"status"`
	DueDate            pgtypes.JsonTime         `db:"due_at" json:"due_date"`
	PaidAt             pgtypes.ZeroNullJsonTime `db:"paid_at" json:"paid_at"`
	Remark             string                   `db:"remark" json:"remark"`
	// InvoiceTypeName 是 invoices.invoice_type 的原始字符串。
	// 故意不叫 InvoiceType：proto 那边同名字段是 int32，同名会让 utils.Copy
	// 去做 string→int32 的赋值而 panic，枚举换算放在 service 的 mapper 里做
	InvoiceTypeName string `db:"invoice_type" json:"invoice_type"`
	Currency        string `db:"currency" json:"currency"`
	// Extra 是 invoices.extra（jsonb）。视图早先漏了这一列，proto 上的 extra
	// 于是恒为 null —— 出账引擎写在 extra 里的出账依据（如 auto_pay 结果、
	// 调整原因）在账单详情里一条都看不到
	Extra     pgtypes.ANY        `db:"extra" json:"extra,omitempty"`
	Items     []*InvoiceItemView `json:"items"`
	CreatedAt pgtypes.JsonTime   `db:"created_at" json:"created_at"`
	UpdatedAt pgtypes.JsonTime   `db:"updated_at" json:"updated_at"`
}

// ListInvoiceResp 账单列表响应
type ListInvoiceResp struct {
	List  []InvoiceView `json:"list"`
	Count int64         `json:"count"`
}

// PayInvoiceReq 支付账单参数
type PayInvoiceReq struct {
	InvoiceId int64  // 账单 ID
	TenantId  int64  // 租户 ID（用于校验归属）
	PayMethod string // balance / alipay / wechat
}

// PayInvoiceResp 支付账单结果
type PayInvoiceResp struct {
	InvoiceNo string
	PayStatus string // success / pending
	Amount    string
	PaymentNo string // 落地的 payments.payment_no（余额支付时非空）
}

// AdjustInvoiceReq 调整账单参数（管理端）
type AdjustInvoiceReq struct {
	InvoiceId        int64
	AdjustmentAmount string // 本次调整**增量**，正数加、负数减（累加到 invoices.adjustment_amount）
	Reason           string
}

// VoidInvoiceReq 作废账单参数（管理端）
type VoidInvoiceReq struct {
	InvoiceId int64
	Reason    string
}

// ============ 接口与构造函数 ============

// BillingRepo 账单聚合仓储接口
type BillingRepo interface {
	// 用户端：分页列表
	ListInvoice(ctx context.Context, req *ListInvoiceReq) *ListInvoiceResp
	// 通用：根据 ID 加载账单详情（包含明细）
	FindByID(ctx context.Context, id int64) *InvoiceView
	// 用户端：支付账单（事务：扣减账户余额 + 写交易流水 + 更新账单）
	PayInvoice(ctx context.Context, req *PayInvoiceReq) (*PayInvoiceResp, int)

	// 管理端
	AdminListInvoice(ctx context.Context, req *ListInvoiceReq) *ListInvoiceResp
	AdminGetInvoice(ctx context.Context, id int64) *InvoiceView
	AdminAdjustInvoice(ctx context.Context, req *AdjustInvoiceReq) int
	AdminVoidInvoice(ctx context.Context, req *VoidInvoiceReq) int
}

// NewBillingRepo 返回默认的 BillingRepo 实现
func NewBillingRepo() BillingRepo {
	return &BillingRepoImpl{}
}

// BillingRepoImpl BillingRepo 默认实现
type BillingRepoImpl struct{}

var _ BillingRepo = (*BillingRepoImpl)(nil)

// ============ 状态码（与 invoice.proto 一致） ============
//
//	0 待支付 (pending/draft)
//	1 已支付 (paid)
//	2 逾期   (overdue)
//	3 作废   (void)
const (
	InvoiceStatusPending = int32(0)
	InvoiceStatusPaid    = int32(1)
	InvoiceStatusOverdue = int32(2)
	InvoiceStatusVoid    = int32(3)
)

// ============ 内部辅助 ============

func (r *BillingRepoImpl) applyListFilter(sb pgq.SelectBuilder, req *ListInvoiceReq) pgq.SelectBuilder {
	if req == nil {
		return sb
	}
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	// invoices 表没有 user_id：经 tenants.user_id 反查。找不到租户就让子查询为空集，
	// 而不是忽略这个参数——之前 UserId 在这里根本没被读取，管理端按用户筛账单等于没筛。
	if req.UserId != nil && *req.UserId != 0 {
		sb = sb.Where(pgq.Expr("tenant_id IN (SELECT id FROM tenants WHERE user_id = ? AND deleted_at IS NULL)", *req.UserId))
	}
	// invoice_type 列是字符串（periodic/subscription/usage/one_time/adjustment），
	// proto 是 int32 枚举（1周期 2按量 3一次性/调整），映射与 billing_service/mapper.go 的
	// invoiceTypeEnum 互为反向；识别不了的枚举值返回空集。
	if req.InvoiceType != nil && *req.InvoiceType != 0 {
		names := invoiceTypeNames(*req.InvoiceType)
		if len(names) == 0 {
			sb = sb.Where(pgq.Expr("FALSE"))
		} else {
			sb = sb.Where(pgq.Expr("invoice_type = ANY(?)", names))
		}
	}
	if req.InvoiceNo != nil && *req.InvoiceNo != "" {
		sb = sb.Where(pgq.Expr("invoice_no = ?", *req.InvoiceNo))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
	}
	if req.StartTime != nil && *req.StartTime != "" {
		if t, err := time.Parse("2006-01-02 15:04:05", *req.StartTime); err == nil {
			sb = sb.Where(pgq.Expr("created_at >= ?", t))
		}
	}
	if req.EndTime != nil && *req.EndTime != "" {
		if t, err := time.Parse("2006-01-02 15:04:05", *req.EndTime); err == nil {
			sb = sb.Where(pgq.Expr("created_at <= ?", t))
		}
	}
	return sb
}

// invoiceToView 把 entity.Invoice 转换为 InvoiceView（不含 items）
func invoiceToView(inv *entity.Invoice) *InvoiceView {
	if inv == nil {
		return nil
	}
	return &InvoiceView{
		Id:                 inv.Id,
		InvoiceNo:          inv.InvoiceNo,
		TenantId:           inv.TenantId,
		BillingPeriodStart: inv.BillingPeriodStart,
		BillingPeriodEnd:   inv.BillingPeriodEnd,
		TotalAmount:        inv.TotalAmount,
		PaidAmount:         inv.PaidAmount,
		AdjustmentAmount:   inv.AdjustmentAmount,
		PayableAmount:      computePayable(inv.TotalAmount, inv.AdjustmentAmount, inv.PaidAmount),
		Status:             int32(inv.Status),
		DueDate:            inv.DueAt,
		PaidAt:             inv.PaidAt,
		Remark:             string(inv.Remark),
		InvoiceTypeName:    inv.InvoiceType,
		Currency:           inv.Currency,
		Extra:              inv.Extra,
		CreatedAt:          inv.CreatedAt,
		UpdatedAt:          inv.UpdatedAt,
	}
}

func itemToView(it *entity.InvoiceItem) *InvoiceItemView {
	if it == nil {
		return nil
	}
	view := &InvoiceItemView{
		Id:          it.Id,
		InvoiceId:   it.InvoiceId,
		Description: it.Description,
		Amount:      it.Amount,
		BillingType: it.BillingType,
		CreatedAt:   it.CreatedAt,
	}
	if it.ServiceInstanceId != 0 {
		view.ServiceInstanceId = int64(it.ServiceInstanceId)
	}
	if it.UsageQuantity != nil {
		view.UsageQuantity = *it.UsageQuantity
	}
	if it.UnitPrice != nil {
		view.UnitPrice = *it.UnitPrice
	}
	view.Subtotal = it.Amount
	return view
}

func computePayable(total, adjustment, paid string) string {
	v := money.Parse(total).Add(money.Parse(adjustment)).Sub(money.Parse(paid))
	if v.IsNegative() {
		v = decimal.Zero
	}
	return money.Format(v)
}

// loadItemsByInvoiceIds 按 invoice id 列表批量加载明细
func (r *BillingRepoImpl) loadItemsByInvoiceIds(ctx context.Context, invoiceIds []int64) map[int64][]*InvoiceItemView {
	out := make(map[int64][]*InvoiceItemView)
	if len(invoiceIds) == 0 {
		return out
	}
	sb := pgq.Select("*").From("invoice_items").
		Where(pgq.Eq{"invoice_id": invoiceIds}).
		OrderBy("id ASC")
	items, ok := postgres.Select[entity.InvoiceItem](ctx, globals.DB.Pool, sb)
	if !ok {
		return out
	}
	for i := range items {
		v := itemToView(&items[i])
		out[v.InvoiceId] = append(out[v.InvoiceId], v)
	}
	return out
}

// ============ 列表 / 详情 ============

func (r *BillingRepoImpl) listInvoices(ctx context.Context, req *ListInvoiceReq) *ListInvoiceResp {
	resp := &ListInvoiceResp{List: []InvoiceView{}, Count: 0}
	if req == nil {
		return resp
	}

	sb := pgq.Select("*").From("invoices")
	countSb := pgq.Select("COUNT(*)").From("invoices")
	sb = r.applyListFilter(sb, req)
	countSb = r.applyListFilter(countSb, req)

	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return resp
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&resp.Count); err != nil {
		return resp
	}

	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	invoices, ok := postgres.Select[entity.Invoice](ctx, globals.DB.Pool, sb)
	if !ok {
		return resp
	}

	ids := make([]int64, 0, len(invoices))
	for i := range invoices {
		ids = append(ids, invoices[i].Id)
	}
	itemsMap := r.loadItemsByInvoiceIds(ctx, ids)

	views := make([]InvoiceView, 0, len(invoices))
	for i := range invoices {
		v := invoiceToView(&invoices[i])
		if v != nil {
			v.Items = itemsMap[v.Id]
			views = append(views, *v)
		}
	}
	resp.List = views
	return resp
}

// ListInvoice 用户端列表
func (r *BillingRepoImpl) ListInvoice(ctx context.Context, req *ListInvoiceReq) *ListInvoiceResp {
	return r.listInvoices(ctx, req)
}

// AdminListInvoice 管理端列表
func (r *BillingRepoImpl) AdminListInvoice(ctx context.Context, req *ListInvoiceReq) *ListInvoiceResp {
	return r.listInvoices(ctx, req)
}

// FindByID 详情（含明细）
func (r *BillingRepoImpl) FindByID(ctx context.Context, id int64) *InvoiceView {
	if id <= 0 {
		return nil
	}
	sb := pgq.Select("*").From("invoices").Where(pgq.Expr("id = ?", id))
	inv, ok := postgres.Get[entity.Invoice](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	view := invoiceToView(inv)
	itemsMap := r.loadItemsByInvoiceIds(ctx, []int64{id})
	view.Items = itemsMap[id]
	return view
}

// AdminGetInvoice 管理端详情（与 FindByID 等价，预留差异化扩展）
func (r *BillingRepoImpl) AdminGetInvoice(ctx context.Context, id int64) *InvoiceView {
	return r.FindByID(ctx, id)
}

// ============ 支付 ============

// PayInvoice 支付账单：使用事务保证一致性。
//
// 扣费优先级（架构 §6.8 + §4.4）：gift_balance > cash_balance > credit。
// 这里以 asset_accounts.priority 升序作为扣费顺序。
//
// 三表写入（产品决策 #9 选定方案 A「账单可退」，见 docs/product-decisions.md）：
// 与「余额支付订单」(order_service/pay_order.go payByBalance) 走同一套写入 ——
//   - asset_accounts.balance 扣减 + asset_transactions(debit/正数扣减额/related_type=invoice)
//   - payments(type=pay, method=balance, related_type=invoice, status=1)
//   - transaction_records(type=payment, 正数, payment_id 关联)
//
// 全部在同一个事务里。缺 payments 则用户端退款（按 payment_id 反查）永远发不起、
// 支付记录页看不到；缺 transaction_records 则这笔平台收入不进对账（finance-ledger §6）。
func (r *BillingRepoImpl) PayInvoice(ctx context.Context, req *PayInvoiceReq) (*PayInvoiceResp, int) {
	if req == nil || req.InvoiceId <= 0 {
		return nil, codeInvoiceNotFound
	}
	if req.PayMethod == "" {
		return nil, codeUnsupportedPayMethod
	}
	// 目前仅支持 balance（余额扣费），其它支付方式留给上游网关接入
	if req.PayMethod != "balance" {
		return nil, codeUnsupportedPayMethod
	}

	resp := &PayInvoiceResp{}
	bizCode := codeBillingSuccess

	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		// 1. 锁定账单
		invSQL := "SELECT * FROM invoices WHERE id = $1 FOR UPDATE"
		rows, err := tx.Query(ctx, invSQL, req.InvoiceId)
		if err != nil {
			bizCode = codeInvoicePayFailed
			return err
		}
		inv, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Invoice])
		if err != nil {
			bizCode = codeInvoiceNotFound
			return err
		}

		// 2. 校验租户归属
		if req.TenantId > 0 && inv.TenantId != req.TenantId {
			bizCode = codeInvoiceTenantMismatch
			return fmt.Errorf("invoice tenant mismatch: want=%d got=%d", req.TenantId, inv.TenantId)
		}

		// 3. 校验状态
		switch int32(inv.Status) {
		case InvoiceStatusPaid:
			bizCode = codeInvoiceAlreadyPaid
			return fmt.Errorf("invoice already paid")
		case InvoiceStatusVoid:
			bizCode = codeInvoiceVoid
			return fmt.Errorf("invoice void")
		}

		// 4. 计算应付金额
		paid := money.Parse(inv.PaidAmount)
		payable := money.Parse(inv.TotalAmount).Add(money.Parse(inv.AdjustmentAmount)).Sub(paid)
		if payable.IsNegative() {
			// 已支付完成，直接落地
			payable = decimal.Zero
		}

		// 5. 拉取租户的资产账户（按优先级 ASC）
		accSQL := `SELECT * FROM asset_accounts
		            WHERE tenant_id = $1 AND status = 1
		            ORDER BY priority ASC, id ASC
		            FOR UPDATE`
		accRows, err := tx.Query(ctx, accSQL, inv.TenantId)
		if err != nil {
			bizCode = codeInvoicePayFailed
			return err
		}
		accounts, err := pgx.CollectRows(accRows, postgres.RowToStructByName[entity.AssetAccount])
		if err != nil {
			bizCode = codeInvoicePayFailed
			return err
		}
		if len(accounts) == 0 {
			bizCode = codeAssetAccountNotFound
			return fmt.Errorf("no available asset account for tenant %d", inv.TenantId)
		}

		// 6. 检查总余额是否足够
		totalAvail := decimal.Zero
		for i := range accounts {
			totalAvail = totalAvail.Add(money.Parse(accounts[i].Balance))
		}
		if totalAvail.LessThan(payable) {
			bizCode = codeInsufficientBalance
			return fmt.Errorf("insufficient balance: need=%s have=%s", money.Format4(payable), money.Format4(totalAvail))
		}

		// 7. 按优先级扣减
		remaining := payable
		now := time.Now()
		for i := range accounts {
			if !remaining.IsPositive() {
				break
			}
			acc := accounts[i]
			balBefore := money.Parse(acc.Balance)
			ded := balBefore
			if ded.GreaterThan(remaining) {
				ded = remaining
			}
			if !ded.IsPositive() {
				continue
			}
			balAfter := balBefore.Sub(ded)
			remaining = remaining.Sub(ded)

			// 7.1 更新账户余额
			updAccSQL := `UPDATE asset_accounts
			              SET balance = $1,
			                  total_consumed = COALESCE(total_consumed, 0) + $2,
			                  updated_at = $3
			              WHERE id = $4`
			if _, err := tx.Exec(ctx, updAccSQL,
				money.Format4(balAfter),
				money.Format4(ded),
				now, acc.Id); err != nil {
				bizCode = codeInvoicePayFailed
				return err
			}

			// 7.2 写资产交易流水（debit / 出账：amount 用正数表示扣减金额）
			insTxSQL := `INSERT INTO asset_transactions
			   (account_id, type, amount, balance_before, balance_after,
			    related_type, related_id, description, created_at)
			   VALUES ($1, 'debit', $2, $3, $4, 'invoice', $5, $6, $7)`
			desc := fmt.Sprintf("pay invoice %s", inv.InvoiceNo)
			if _, err := tx.Exec(ctx, insTxSQL,
				acc.Id,
				money.Format4(ded),
				money.Format4(balBefore),
				money.Format4(balAfter),
				inv.Id,
				desc,
				now,
			); err != nil {
				bizCode = codeInvoicePayFailed
				return err
			}
		}

		// 8. 更新账单状态
		newPaid := paid.Add(payable.Sub(remaining))
		updInvSQL := `UPDATE invoices SET paid_amount = $1, status = $2, paid_at = $3, updated_at = $4 WHERE id = $5`
		if _, err := tx.Exec(ctx, updInvSQL,
			money.Format(newPaid),
			int16(InvoiceStatusPaid),
			now,
			now,
			inv.Id,
		); err != nil {
			bizCode = codeInvoicePayFailed
			return err
		}

		// 9. 落 payments + transaction_records（方案 A：账单可退 + 进对账）
		//
		// 实际扣到的钱 = payable - remaining（前面已预检余额充足，remaining 恒为 0，
		// 这里仍按实际值记账，避免任何分支下账实不符）。
		actualPaid := payable.Sub(remaining)
		if actualPaid.IsPositive() {
			paymentNo := fmt.Sprintf("PAY%d", time.Now().UnixNano())
			amountStr := money.Format(actualPaid)

			// payments：related_type='invoice' 是退款反查的落点（refund_mapper
			// fillPaymentRelatedOne 已支持 invoice → invoice_id）。
			// payment_gateway='internal' 与余额支付订单保持一致。
			var paymentID int64
			if err := tx.QueryRow(ctx,
				`INSERT INTO payments
				   (payment_no, tenant_id, type, amount, payment_method, payment_gateway,
				    related_type, related_id, status, paid_at, created_at, updated_at)
				 VALUES ($1, $2, 'pay', $3::numeric, 'balance', 'internal', 'invoice', $4, 1, $5, $5, $5)
				 RETURNING id`,
				paymentNo, inv.TenantId, amountStr, inv.Id, now).Scan(&paymentID); err != nil {
				// 与余额支付订单不同：这里不吞错。payments 缺失=这笔账单永远退不了款，
				// 属于资金记账缺口，必须让整笔支付回滚。
				bizCode = codeInvoicePayFailed
				return fmt.Errorf("insert payment for invoice %d: %w", inv.Id, err)
			}

			// transaction_records：平台现金视角，收款为正（finance-ledger §3.1）
			if err := InsertTxRecord(ctx, tx, &TxRecord{
				TenantId:    inv.TenantId,
				Type:        TxRecordTypePayment,
				Amount:      amountStr,
				PaymentId:   paymentID,
				RelatedType: TxRelatedInvoice,
				RelatedId:   inv.Id,
				Description: fmt.Sprintf("余额支付账单 %s (%s)", inv.InvoiceNo, paymentNo),
			}); err != nil {
				bizCode = codeInvoicePayFailed
				return fmt.Errorf("insert tx_record for invoice %d: %w", inv.Id, err)
			}
			resp.PaymentNo = paymentNo
		}

		resp.InvoiceNo = inv.InvoiceNo
		resp.PayStatus = "success"
		resp.Amount = money.Format(payable)
		return nil
	})
	if err != nil {
		if bizCode == codeBillingSuccess {
			bizCode = codeInvoicePayFailed
		}
		return nil, bizCode
	}
	return resp, codeBillingSuccess
}

// ============ 调整 / 作废 ============

// AdminAdjustInvoice 调整账单：仅允许在未支付/未作废时进行。
func (r *BillingRepoImpl) AdminAdjustInvoice(ctx context.Context, req *AdjustInvoiceReq) int {
	if req == nil || req.InvoiceId <= 0 {
		return codeInvoiceNotFound
	}
	bizCode := codeBillingSuccess
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		// 加锁读取
		rows, err := tx.Query(ctx, "SELECT * FROM invoices WHERE id = $1 FOR UPDATE", req.InvoiceId)
		if err != nil {
			bizCode = codeInvoiceAdjustFailed
			return err
		}
		inv, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Invoice])
		if err != nil {
			bizCode = codeInvoiceNotFound
			return err
		}
		switch int32(inv.Status) {
		case InvoiceStatusPaid:
			bizCode = codeInvoiceAlreadyPaid
			return fmt.Errorf("paid invoice cannot be adjusted")
		case InvoiceStatusVoid:
			bizCode = codeInvoiceVoid
			return fmt.Errorf("void invoice cannot be adjusted")
		}

		// req.AdjustmentAmount 是本次的**增量**（正数加、负数减），不是最终值。
		//
		// 原来是覆盖式写入且完全不校验：
		//   - 前端字符串直接进 numeric 列，传 -999999999 就把 payable 钳到 0，
		//     账单在 PayInvoice 里被标成已支付而 actualPaid 不为正，连 payments /
		//     transaction_records 都不写 —— 对账里凭空少一笔收入且无金额留痕；
		//   - 覆盖还会抹掉 dunning.applyLateFee 累加进这一列的滞纳金，
		//     滞纳金从 adjustment_amount 消失却仍留在应付口径里。
		delta, perr := money.ParseStrict(req.AdjustmentAmount)
		if req.AdjustmentAmount == "" {
			delta, perr = decimal.Zero, nil
		}
		if perr != nil {
			bizCode = codeInvoiceAdjustFailed
			return fmt.Errorf("invalid adjustment amount %q: %w", req.AdjustmentAmount, perr)
		}
		total := money.Parse(inv.TotalAmount)
		paid := money.Parse(inv.PaidAmount)
		newAdjDec := money.Parse(inv.AdjustmentAmount).Add(delta)
		// 幅度封顶：调整额绝对值不得超过账单原始金额（免单 = -total，是下界）。
		if newAdjDec.Abs().GreaterThan(total) {
			bizCode = codeInvoiceAdjustFailed
			return fmt.Errorf("adjustment %s exceeds invoice total %s",
				money.Format(newAdjDec), money.Format(total))
		}
		// 应付不得为负：负应付没有对应的资金动作，只会把账单静默标成已付。
		if total.Add(newAdjDec).Sub(paid).IsNegative() {
			bizCode = codeInvoiceAdjustFailed
			return fmt.Errorf("adjustment %s makes payable negative", money.Format(newAdjDec))
		}
		newAdj := money.Format(newAdjDec)
		// 备注追加调整原因
		newRemark := string(inv.Remark)
		if req.Reason != "" {
			if newRemark != "" {
				newRemark = newRemark + "\n"
			}
			newRemark = newRemark + "[adjust " + money.Format(delta) + "] " + req.Reason
		}

		_, err = tx.Exec(ctx,
			`UPDATE invoices SET adjustment_amount = $1, remark = $2, updated_at = $3 WHERE id = $4`,
			newAdj, newRemark, time.Now(), inv.Id,
		)
		if err != nil {
			bizCode = codeInvoiceAdjustFailed
			return err
		}
		return nil
	})
	if err != nil {
		if bizCode == codeBillingSuccess {
			bizCode = codeInvoiceAdjustFailed
		}
		return bizCode
	}
	return codeBillingSuccess
}

// AdminVoidInvoice 作废账单：仅允许在未支付时作废。
func (r *BillingRepoImpl) AdminVoidInvoice(ctx context.Context, req *VoidInvoiceReq) int {
	if req == nil || req.InvoiceId <= 0 {
		return codeInvoiceNotFound
	}
	bizCode := codeBillingSuccess
	err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		rows, err := tx.Query(ctx, "SELECT * FROM invoices WHERE id = $1 FOR UPDATE", req.InvoiceId)
		if err != nil {
			bizCode = codeInvoiceVoidFailed
			return err
		}
		inv, err := pgx.CollectOneRow(rows, postgres.RowToStructByName[entity.Invoice])
		if err != nil {
			bizCode = codeInvoiceNotFound
			return err
		}
		switch int32(inv.Status) {
		case InvoiceStatusPaid:
			bizCode = codeInvoiceAlreadyPaid
			return fmt.Errorf("paid invoice cannot be voided")
		case InvoiceStatusVoid:
			bizCode = codeInvoiceVoid
			return fmt.Errorf("invoice already void")
		}

		newRemark := string(inv.Remark)
		if req.Reason != "" {
			if newRemark != "" {
				newRemark = newRemark + "\n"
			}
			newRemark = newRemark + "[void] " + req.Reason
		}
		_, err = tx.Exec(ctx,
			`UPDATE invoices SET status = $1, remark = $2, updated_at = $3 WHERE id = $4`,
			int16(InvoiceStatusVoid), newRemark, time.Now(), inv.Id,
		)
		if err != nil {
			bizCode = codeInvoiceVoidFailed
			return err
		}
		return nil
	})
	if err != nil {
		if bizCode == codeBillingSuccess {
			bizCode = codeInvoiceVoidFailed
		}
		return bizCode
	}
	return codeBillingSuccess
}

// ============ 业务码常量（避免 service-only 包导入）============
//
// repo 层不应直接依赖 pkg/code 以保持低耦合（其它 repo 一致），
// 这里在内部以同名常量复用 pkg/code 的取值。
const (
	codeBillingSuccess        = 60900 // BillingSuccess
	codeInvoiceNotFound       = 60905 // InvoiceNotFound
	codeInvoiceAlreadyPaid    = 60906 // InvoiceAlreadyPaid
	codeInvoiceVoid           = 60907 // InvoiceVoid
	codeInvoicePayFailed      = 60909 // InvoicePayFailed
	codeInvoiceVoidFailed     = 60913 // InvoiceVoidFailed
	codeInvoiceAdjustFailed   = 60914 // InvoiceAdjustFailed
	codeUnsupportedPayMethod  = 60918 // UnsupportedPayMethod
	codeInvoiceTenantMismatch = 60919 // InvoiceTenantMismatch
	// 复用 asset 模块定义
	codeInsufficientBalance  = 60610 // InsufficientBalance (asset)
	codeAssetAccountNotFound = 60604 // AssetAccountNotFound (asset)
)

// invoiceTypeNames proto 枚举 → invoices.invoice_type 字符串集合（一个枚举对应多套历史写法）。
func invoiceTypeNames(t int32) []string {
	switch t {
	case 1:
		return []string{"periodic", "subscription"}
	case 2:
		return []string{"usage"}
	case 3:
		return []string{"one_time", "adjustment"}
	}
	return nil
}
