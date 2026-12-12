package service_instance_service

// 实例费用记录（2.6.1 #110 A10）：客户实例详情「费用」页签。
//
// 原来的 GET /:id/billing-history 只查后付费账单（invoices），包年包月实例永远是空的，字段也和页签对不上；
// 经典版控制台还在用它，所以原样留着，新页签走这里：
//
//   - 这台实例的订单（新购 / 续费 / 升降配 / 加购，按 order_items.service_instance_id 关联；已取消、已关闭的不列）
//   - 这台实例的后付费账单（invoice_items 关联；作废的不列）
//
// 每条带「支付方式」和「第三方交易号」：取这张单成功的支付记录（payments.status=1）。
// 余额支付 → 支付方式「余额」、交易号空；没付的单两项都空。管理员备注、订单 remark、extra、
// 支付回调原文这些内部字段一律不出。

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// FeeRecord 费用页签的一行（字段白名单，见文件头）。
type FeeRecord struct {
	Key               string `json:"key"`  // 列表 key：o-<订单id> / i-<账单id>
	Kind              string `json:"kind"` // order / invoice
	Id                int64  `json:"id"`
	CreatedAt         string `json:"created_at"`  // RFC3339
	Type              string `json:"type"`        // new / renew / upgrade / downgrade / addon / invoice
	Description       string `json:"description"` // 订单：「商品名，周期」（商品名取商品表，含已软删的；表里没有才退回订单里存的名字）；账单：账单明细的描述
	OrderNo           string `json:"order_no"`    // 订单号；账单是账单号
	Status            int16  `json:"status"`      // 订单 0 待支付 1 已支付 3 已退款；账单 0 待支付 1 已支付 2 逾期 4 已核销
	Amount            string `json:"amount"`      // 应付（= payable_amount）
	PayableAmount     string `json:"payable_amount"`
	PaidAmount        string `json:"paid_amount"`
	Currency          string `json:"currency"`
	PaidAt            string `json:"paid_at"` // RFC3339；没付为空串
	PaymentMethod     string `json:"payment_method"`
	PaymentMethodName string `json:"payment_method_name"`
	TradeNo           string `json:"trade_no"`
}

// FeeRecordList 分页结果。
type FeeRecordList struct {
	List  []FeeRecord `json:"list"`
	Count int64       `json:"count"`
}

// feePayRow 一笔成功的支付记录。
type feePayRow struct {
	Method  string
	TradeNo string
}

// payMethodNames 支付方式代码 → 名字（插件没注册时的兜底；余额按 A10 约定叫「余额」）。
var payMethodNames = map[string]string{
	"balance": "余额", "alipay": "支付宝", "wechat": "微信支付", "wechatpay": "微信支付",
	"credit": "信用额度", "offline": "线下转账", "manual": "人工确认", "usdt": "USDT",
}

// PayMethodName 支付方式的展示名：余额 → 「余额」，支付插件 → 插件标题，其余查兜底表，再不行原样。
func PayMethodName(method string) string {
	method = strings.TrimSpace(method)
	if method == "" {
		return ""
	}
	if method == "balance" {
		return payMethodNames["balance"]
	}
	if p, ok := plugin.Get(method); ok && p.Manifest().Type == plugin.TypePayment {
		if t := strings.TrimSpace(p.Manifest().Title); t != "" {
			return t
		}
	}
	if n, ok := payMethodNames[method]; ok {
		return n
	}
	return method
}

// feePayment 一张单的支付方式 / 交易号。
//
// paid=false（待支付 / 逾期）→ 全空。在线渠道的成功支付优先（取最后一笔，交易号是它的网关交易号）；
// 同时有余额那一部分（组合支付）名字写成「余额 + 支付宝」。只有余额 → 「余额」、交易号空。
// 一笔支付记录都没有（老数据、后台代付）→ 退回订单上记的支付方式，交易号空。
func feePayment(paid bool, orderMethod string, pays []feePayRow) (method, name, tradeNo string) {
	if !paid {
		return "", "", ""
	}
	var gw *feePayRow
	hasBalance := false
	for i := range pays {
		switch {
		case pays[i].Method == "balance":
			hasBalance = true
		case pays[i].Method != "":
			gw = &pays[i]
		}
	}
	switch {
	case gw != nil:
		name = PayMethodName(gw.Method)
		if hasBalance {
			name = PayMethodName("balance") + " + " + name
		}
		return gw.Method, name, strings.TrimSpace(gw.TradeNo)
	case hasBalance:
		return "balance", PayMethodName("balance"), ""
	}
	orderMethod = strings.TrimSpace(orderMethod)
	return orderMethod, PayMethodName(orderMethod), ""
}

// feeCycleNames 计费周期 → 说明里的周期文字。
var feeCycleNames = map[string]string{
	"monthly": "月付", "quarterly": "季付", "semi_annually": "半年付", "semiannually": "半年付",
	"annually": "年付", "biennially": "两年付", "triennially": "三年付", "hourly": "按小时", "daily": "按天",
	"one_time": "一次性", "onetime": "一次性",
}

// feeDescription 订单行的说明：商品名，带周期时加「，月付」这样的后缀。
func feeDescription(productName, cycle string) string {
	productName = strings.TrimSpace(productName)
	label := feeCycleNames[strings.ToLower(strings.TrimSpace(cycle))]
	switch {
	case productName == "":
		return label
	case label == "":
		return productName
	}
	return productName + "，" + label
}

func rfc3339(t *time.Time) string {
	if t == nil || t.IsZero() || t.Unix() <= 0 {
		return ""
	}
	return t.Format(time.RFC3339)
}

// feeRecordsSQL 订单 ∪ 账单（这台实例、这个租户），按时间倒序。
//
// 订单行的说明用商品表里的商品名（已软删的商品行还在、名字照用），不用 order_items.product_name：
// 续费 / 变配单那一列存的是实例名（默认「商品名-订单号」），拿它当说明就像把订单号拼进去了（走查 S7）。
// 商品表里连这一行都没有了才退回订单里存的名字。
const feeRecordsSQL = `
	WITH recs AS (
		SELECT 'order'::text AS kind, o.id, o.created_at, COALESCE(NULLIF(oi.type, ''), o.type) AS type,
		       COALESCE(NULLIF(pr.name, ''), oi.product_name) AS descr, COALESCE(oi.billing_cycle, '') AS cycle,
		       o.order_no AS no, o.status,
		       o.payable_amount::text AS payable, o.paid_amount::text AS paid, o.currency, o.paid_at,
		       COALESCE(o.payment_method, '') AS order_method
		  FROM orders o
		  JOIN LATERAL (SELECT type, product_id, product_name, billing_cycle FROM order_items
		                 WHERE order_id = o.id AND service_instance_id = $1 ORDER BY id LIMIT 1) oi ON true
		  LEFT JOIN products pr ON pr.id = oi.product_id
		 WHERE o.tenant_id = $2 AND o.status NOT IN (2, 4)
		UNION ALL
		SELECT 'invoice'::text, i.id, i.created_at, 'invoice',
		       ii.description, '', i.invoice_no, i.status,
		       i.total_amount::text, i.paid_amount::text, i.currency, i.paid_at, ''
		  FROM invoices i
		  JOIN LATERAL (SELECT description FROM invoice_items
		                 WHERE invoice_id = i.id AND service_instance_id = $1 ORDER BY id LIMIT 1) ii ON true
		 WHERE i.tenant_id = $2 AND i.status <> 3
	)`

// ListFeeRecords 实例费用记录（调用方已做归属校验，tenantID 是实例的租户）。
func ListFeeRecords(ctx context.Context, siID, tenantID int64, page, limit int) FeeRecordList {
	out := FeeRecordList{List: []FeeRecord{}}
	if siID <= 0 || tenantID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 10
	}
	if limit > 100 {
		limit = 100
	}
	if err := globals.DB.Pool.QueryRow(ctx, feeRecordsSQL+` SELECT COUNT(*) FROM recs`, siID, tenantID).Scan(&out.Count); err != nil {
		hlog.CtxWarnf(ctx, "fee records: count si=%d: %v", siID, err)
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, feeRecordsSQL+`
		SELECT kind, id, created_at, type, COALESCE(descr, ''), cycle, no, status, payable, paid, currency, paid_at, order_method
		  FROM recs ORDER BY created_at DESC, id DESC LIMIT $3 OFFSET $4`, siID, tenantID, limit, (page-1)*limit)
	if err != nil {
		hlog.CtxWarnf(ctx, "fee records: query si=%d: %v", siID, err)
		return out
	}
	type raw struct {
		rec         FeeRecord
		orderMethod string
	}
	var list []raw
	var orderIDs, invoiceIDs []int64
	for rows.Next() {
		var r raw
		var created time.Time
		var paidAt *time.Time
		var descr, cycle, payable, paid string
		if err := rows.Scan(&r.rec.Kind, &r.rec.Id, &created, &r.rec.Type, &descr, &cycle, &r.rec.OrderNo, &r.rec.Status,
			&payable, &paid, &r.rec.Currency, &paidAt, &r.orderMethod); err != nil {
			hlog.CtxWarnf(ctx, "fee records: scan si=%d: %v", siID, err)
			continue
		}
		r.rec.CreatedAt = rfc3339(&created)
		r.rec.PaidAt = rfc3339(paidAt)
		r.rec.PayableAmount = money.Normalize(payable)
		r.rec.Amount = r.rec.PayableAmount
		r.rec.PaidAmount = money.Normalize(paid)
		if r.rec.Kind == "order" {
			r.rec.Key = "o-" + strconv.FormatInt(r.rec.Id, 10)
			r.rec.Description = feeDescription(descr, cycle)
			orderIDs = append(orderIDs, r.rec.Id)
		} else {
			r.rec.Key = "i-" + strconv.FormatInt(r.rec.Id, 10)
			r.rec.Description = strings.TrimSpace(descr)
			invoiceIDs = append(invoiceIDs, r.rec.Id)
		}
		list = append(list, r)
	}
	rows.Close()

	pays := feePaymentsOf(ctx, orderIDs, invoiceIDs)
	for _, r := range list {
		paid := r.rec.Status == 1 || (r.rec.Kind == "order" && r.rec.Status == 3)
		r.rec.PaymentMethod, r.rec.PaymentMethodName, r.rec.TradeNo = feePayment(paid, r.orderMethod, pays[r.rec.Key])
		out.List = append(out.List, r.rec)
	}
	return out
}

// feePaymentsOf 整页一次查成功的支付记录，按 o-<id> / i-<id> 归组（按 id 升序，后一笔是最新的）。
func feePaymentsOf(ctx context.Context, orderIDs, invoiceIDs []int64) map[string][]feePayRow {
	out := map[string][]feePayRow{}
	if len(orderIDs) == 0 && len(invoiceIDs) == 0 {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT related_type, related_id, COALESCE(payment_method, ''), COALESCE(gateway_transaction_id, '')
		  FROM payments
		 WHERE status = 1 AND ((related_type = 'order' AND related_id = ANY($1)) OR (related_type = 'invoice' AND related_id = ANY($2)))
		 ORDER BY id`, orderIDs, invoiceIDs)
	if err != nil {
		hlog.CtxWarnf(ctx, "fee records: payments: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var typ string
		var id int64
		var p feePayRow
		if rows.Scan(&typ, &id, &p.Method, &p.TradeNo) != nil {
			continue
		}
		key := "o-"
		if typ == "invoice" {
			key = "i-"
		}
		key += strconv.FormatInt(id, 10)
		out[key] = append(out[key], p)
	}
	return out
}
