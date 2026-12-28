package payment_service

import (
	"Printf/backend_template/pkg/currency"
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AlipayNotify 支付宝异步回调 (architecture §5.6)：
//
//	验签 → 定位 pending payment → 校验金额 → 标记支付成功(写网关交易号/回调数据)
//	→ 按 related_type 分发: order → 订单完成(开通)，asset_account → 充值入账
//
// 幂等：payment 已是 success 时直接应答 success（支付宝会重试回调）。
// 应答体: 处理成功返回纯文本 "success"，否则 "fail"（支付宝按此决定是否重发）。
func AlipayNotify(ctx context.Context, c *app.RequestContext) {
	values := url.Values{}
	c.PostArgs().VisitAll(func(k, v []byte) {
		values.Add(string(k), string(v))
	})

	pp, ok := globals.PaymentPluginForSettle("alipay")
	if !ok {
		hlog.CtxWarnf(ctx, "AlipayNotify: alipay plugin disabled")
		c.String(http.StatusOK, "fail")
		return
	}
	notify, err := pp.VerifyCallback(ctx, pluginCallback(values, nil, nil))
	if err != nil {
		hlog.CtxWarnf(ctx, "AlipayNotify: verify sign failed: %v", err)
		c.String(http.StatusOK, "fail")
		return
	}
	if !notify.Paid {
		// WAIT_BUYER_PAY / TRADE_CLOSED 等非成功状态：确认收到即可，不做业务处理
		hlog.CtxInfof(ctx, "AlipayNotify: out_trade_no=%s not paid, ignored", notify.OutTradeNo)
		c.String(http.StatusOK, "success")
		return
	}

	if handleGatewayPaid(ctx, "alipay", notify.OutTradeNo, notify.GatewayTradeNo, notify.TotalAmount) {
		c.String(http.StatusOK, "success")
	} else {
		c.String(http.StatusOK, "fail")
	}
}

// payments.status 口径（与 repo/payment_repo.go 一致）：0 待支付 / 1 成功 / 2 失败 / 3 已关闭。
const (
	paymentStatusPending int16 = 0
	paymentStatusClosed  int16 = 3
)

// orders.status 口径：0 待支付 / 1 已支付 / 2 已取消 / 3 已退款 / 4 已关闭。
const (
	orderStatusPending int16 = 0
	orderStatusPaid    int16 = 1
)

// 订单付款时复用的待支付单在网关那边下单失败、查单已付：订单服务当场按回调同一条链路入账（cr-1210 pay-01）。
func init() { order_service.SettleGatewayPaid = handleGatewayPaid }

// handleGatewayPaid 处理网关已支付回调（支付宝/微信共用），返回是否处理成功
// （false 时网关会按各自策略重试）。
func handleGatewayPaid(ctx context.Context, gateway, paymentNo, gatewayTradeNo, totalAmount string) bool {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return false
	}
	defer tx.Rollback(ctx)

	// 订单支付单：先按 id 锁住订单名下全部支付单，再锁这张、再锁订单行——和取消 / 超时 / 改价 / 组合支付回退、
	// PayOrder 下单后复查同一个加锁顺序（入账时要关掉本单其余待支付单、可能退回冻结的余额，不按同一顺序会互相等成死锁）。
	var preType string
	var preRel int64
	if err := tx.QueryRow(ctx, `SELECT COALESCE(related_type, ''), COALESCE(related_id, 0) FROM payments WHERE payment_no = $1`,
		paymentNo).Scan(&preType, &preRel); err != nil {
		hlog.CtxErrorf(ctx, "AlipayNotify: payment %s not found: %v", paymentNo, err)
		return false
	}
	if preType == "order" && preRel > 0 {
		if err := order_service.LockOrderPayments(ctx, tx, preRel); err != nil {
			hlog.CtxErrorf(ctx, "AlipayNotify: lock payments of order %d failed: %v", preRel, err)
			return false
		}
	}

	var (
		paymentID   int64
		tenantID    int64
		payType     string
		amount      string
		relatedType string
		relatedID   int64
		status      int16
		payMethod   string
		payGateway  string
		payCurrency string
		chargedAmt  string
	)
	row := tx.QueryRow(ctx,
		`SELECT id, tenant_id, type, amount::numeric::text, COALESCE(related_type, ''), COALESCE(related_id, 0), status,
		        COALESCE(payment_method, ''), COALESCE(payment_gateway, ''),
		        COALESCE(currency, ''), COALESCE(foreign_amount::numeric::text, '')
		 FROM payments WHERE payment_no = $1 FOR UPDATE`, paymentNo)
	if err := row.Scan(&paymentID, &tenantID, &payType, &amount, &relatedType, &relatedID, &status,
		&payMethod, &payGateway, &payCurrency, &chargedAmt); err != nil {
		hlog.CtxErrorf(ctx, "AlipayNotify: payment %s not found: %v", paymentNo, err)
		return false
	}
	if status == 1 {
		return true // 已处理过（重复回调）
	}
	// status=3 已关闭，又收到了钱：
	//   - 充值单超时被 order_timeout 关闭后用户才扫码付掉：钱是真收到了，而且充值
	//     不存在"同一订单跨渠道收两次"的问题，直接当待支付入账。
	//   - 订单支付单（换渠道 / 取消 / 超时 / 改价 / 订单付清时关掉的）：钱同样是真收到了，照收；算不算进订单由
	//     order_service.ApplyGatewayMoneyTx 定（2.6.3.1 复核 P0-1 / P1-2）——订单还差这么多就入账，
	//     组合支付冻了余额、收到的是整单金额就退回冻结的余额再入账，其余记成没算进订单、能在系统里退款。
	//     原来只照收「换渠道时关掉、金额正好等于还差的」，组合支付的旧单（整单金额）永远对不上，钱收了只能线下退。
	//   - 其余已关闭的单：拒绝入账，告警交人工。返回 false 会让网关继续重推，重推期间人工介入还来得及。
	closed := status == paymentStatusClosed
	if closed && (payType == "recharge" || relatedType == "order") {
		status = paymentStatusPending
	}
	if status == paymentStatusClosed {
		// 按支付单号去重：返回 false 会让网关**持续重推**这条回调（这正是想要的，
		// 见上面注释），而每一次重推都会走到这里 —— 不去重的话一张有问题的支付单
		// 就能在人工介入前刷出几百条同样的告警，把告警通道淹掉。
		// 1 小时一条：值班交接后仍会再响，不会被遗忘。
		_ = tx.Rollback(ctx) // 什么都没写，先放掉这条连接：发提醒要用别的连接，占着一条等另一条会把连接池卡死
		reportUnsettledPaid(ctx, relatedType, relatedID, paymentNo, gateway, totalAmount, "这张单已关闭")
		hlog.CtxErrorf(ctx, "handleGatewayPaid: payment %s is closed (status=3), refuse to settle", paymentNo)
		return false
	}
	if status != paymentStatusPending {
		hlog.CtxErrorf(ctx, "handleGatewayPaid: payment %s unexpected status %d, refuse to settle", paymentNo, status)
		return false
	}

	// 渠道校验：回调来路必须与支付单登记的渠道一致。
	// 缺这一步时，任意一个能自建商户的聚合渠道（易支付）都能对别人家支付宝的
	// 支付单发一条已支付回调 —— 验签只证明"这条回调来自该渠道"，不证明
	// "这张单本来就该由该渠道收款"。
	if !gatewayMatches(gateway, payMethod, payGateway) {
		hlog.CtxErrorf(ctx, "AlipayNotify: gateway mismatch payment_no=%s callback_from=%s payment_method=%s payment_gateway=%s",
			paymentNo, gateway, payMethod, payGateway)
		if relatedType == "order" {
			_ = tx.Rollback(ctx) // 同上
			reportUnsettledPaid(ctx, relatedType, relatedID, paymentNo, gateway, totalAmount,
				"通知来自 "+gateway+"，和这张单登记的渠道 "+payMethod+" 对不上")
		}
		return false
	}

	// 校验回调金额与支付单金额一致。网关实际收的是结算币/网关币（foreign_amount），
	// 不是本位币记账额（amount）：本位币是美元、支付宝收人民币时两者差着一个汇率。
	expect := amount
	if !currency.IsBase(payCurrency) && money.IsPositive(chargedAmt) {
		expect = chargedAmt
	}
	if money.Cmp(totalAmount, expect) != 0 {
		hlog.CtxErrorf(ctx, "AlipayNotify: amount mismatch payment_no=%s expect=%s(%s) got=%s", paymentNo, expect, payCurrency, totalAmount)
		// 订单支付单金额对不上（含已关闭的单，复核 P2-4：原来先放行成待支付、到这里静默返回）：告警 + 运营提醒
		if relatedType == "order" {
			_ = tx.Rollback(ctx) // 同上
			reportUnsettledPaid(ctx, relatedType, relatedID, paymentNo, gateway, totalAmount,
				fmt.Sprintf("网关报的金额 %s 和这张单的 %s %s 对不上", money.Normalize(totalAmount), money.Normalize(expect), payCurrency))
		}
		return false
	}

	// payment_gateway 只在原本为空时补写（充值单创建时不落该列），
	// 绝不用回调来路覆盖已登记的渠道——那正是渠道校验想拦住的事。
	if _, err := tx.Exec(ctx, `
		UPDATE payments
		SET status = 1, paid_at = NOW(),
		    payment_gateway = COALESCE(NULLIF(payment_gateway, ''), $4::text),
		    gateway_transaction_id = $2::text,
		    callback_data = COALESCE(callback_data, '{}'::jsonb)
		        || jsonb_build_object('trade_no', $2::text, 'total_amount', $3::text),
		    updated_at = NOW()
		WHERE id = $1`, paymentID, gatewayTradeNo, totalAmount, gateway); err != nil {
		hlog.CtxErrorf(ctx, "AlipayNotify: mark payment %s success failed: %v", paymentNo, err)
		return false
	}

	// 交易流水：管理端「交易流水」页只读 transaction_records，
	// 这里不补写，全部网关/线下收款在该页恒为 0 条（这是所有渠道收款的唯一收口）。
	// 与 payment 落定同事务：钱记了账、流水没记会直接坑对账。
	// 幂等由上面的 status == 1 提前返回保证，重复回调不会写第二条。
	txRecord := &repo.TxRecord{
		TenantId:    tenantID,
		Type:        repo.TxRecordTypePayment,
		Amount:      money.Normalize(amount), // 平台收款为正
		PaymentId:   paymentID,
		RelatedType: relatedType,
		RelatedId:   relatedID,
		Description: gateway + " 收款 payment_no=" + paymentNo,
	}
	if payType == "recharge" {
		txRecord.Type = repo.TxRecordTypeRecharge
		txRecord.AssetAccountId = relatedID
	}
	if err := repo.InsertTxRecord(ctx, tx, txRecord); err != nil {
		hlog.CtxErrorf(ctx, "AlipayNotify: insert transaction_record failed payment_no=%s: %v", paymentNo, err)
		return false
	}

	// 充值入账与收款落定放进同一事务：入账失败即整体回滚、支付单保持 pending，
	// 不应答 success，网关重推 / AdminSyncPayment 可安全重放。
	// 此前入账在提交后单独执行，失败则钱已收、余额没加，且已应答 success 不再重推。
	if relatedType == "asset_account" {
		desc := "recharge via " + gateway + " " + paymentNo
		if err := repo.RechargeInTx(ctx, tx, &repo.RechargeAggregateReq{
			AccountId:   relatedID,
			Amount:      money.Normalize(amount),
			Description: &desc,
		}); err != nil {
			hlog.CtxErrorf(ctx, "AlipayNotify: credit asset account failed payment_no=%s account_id=%d: %v", paymentNo, relatedID, err)
			return false
		}
	}

	// 订单款：在同一个事务里定去向（算进订单 / 标成没算进订单），2.6.3.1 复核 P0-1。
	// 原来提交以后另起事务置订单已支付，失败（累计超过应付、订单已取消、券核销失败）时支付单已成功、订单还待支付，
	// 超时任务取消不了、客户也申请不了退款，冻结的余额卡死；标重复收款也是提交以后另写，中间崩了就没标上（P2-6）。
	var (
		gm   order_service.GatewayMoney
		disp *order_service.GatewayDisposition
	)
	if relatedType == "order" {
		gm = order_service.GatewayMoney{OrderID: relatedID, PaymentNo: paymentNo, Method: gateway, Amount: money.Normalize(amount)}
		d, err := order_service.ApplyGatewayMoneyTx(ctx, tx, gm)
		if err != nil {
			hlog.CtxErrorf(ctx, "AlipayNotify: apply payment %s to order %d failed: %v", paymentNo, relatedID, err)
			return false
		}
		disp = d
	}

	if err := tx.Commit(ctx); err != nil {
		return false
	}

	// 支付单已落定，分发提交后的业务动作。
	switch relatedType {
	case "order":
		// 付清联动（开通 / 通知 / 会员累计 / 返佣）或「没算进订单」的告警和运营提醒；失败只告警，不影响已应答网关。
		order_service.AfterGatewayMoney(ctx, gm, disp)
	case "asset_account":
		// 充值已在上面的事务内入账，无需再处理
	default:
		hlog.CtxWarnf(ctx, "AlipayNotify: payment_no=%s unknown related_type %q, no business action", paymentNo, relatedType)
	}
	return true
}

// gatewayMatches 判断一条回调的来路渠道是否就是这张支付单登记的渠道。
//
// payments 建单时 payment_method 与 payment_gateway 取的是同一个值
// （见 order_service.createPayment）；充值单只落 payment_method，
// payment_gateway 为空。因此以 payment_method 为准，payment_gateway
// 非空时必须一并对上。
func gatewayMatches(callbackFrom, payMethod, payGateway string) bool {
	from := strings.ToLower(strings.TrimSpace(callbackFrom))
	method := strings.ToLower(strings.TrimSpace(payMethod))
	gw := strings.ToLower(strings.TrimSpace(payGateway))
	if from == "" || method == "" {
		return false
	}
	if from != method {
		return false
	}
	return gw == "" || gw == from
}

// reportUnsettledPaid 网关说已付、这边没入账（支付单已关闭且不是订单 / 充值单，或渠道 / 金额对不上）：MONEY-ALERT + 运营提醒。
// 返回 false 会让网关持续重推：告警按支付单号 1 小时一条去重，免得把告警通道淹掉；运营提醒同一张单 24 小时一条，
// 和查单时「网关说已付、没入成账」那条共用一个去重（order_service.ReviewNoticeDue，第二轮复核 P2-4）；
// 之前发过「查不了网关、已放行」的不影响这条（第三轮复核 三-P2-1）。
func reportUnsettledPaid(ctx context.Context, relatedType string, relatedID int64, paymentNo, gateway, totalAmount, why string) {
	if alert.Dedup(ctx, "dup_pay:"+paymentNo, time.Hour) {
		alert.Moneyf(ctx, alert.ScenarioGatewayOrderFailed,
			"payment_no=%s(渠道 %s) 收到已支付回调，金额 %s ——未入账（%s），请人工核对并退款",
			paymentNo, gateway, totalAmount, why)
	}
	if !order_service.ReviewNoticeDue(ctx, paymentNo) {
		return
	}
	// 日志和计数两站都没人盯：同时给管理员发运营提醒（后台通知记录、客服邮箱、钉钉 / 企微 / Webhook）
	notifyPaymentNeedsReview(ctx, relatedType, relatedID, paymentNo, gateway, money.Normalize(totalAmount),
		"支付单 "+paymentNo+"（"+gateway+"）收到了支付渠道的已付款通知，但"+why+"，没有入账，也没有记进系统。支付渠道会继续重发这条通知。",
		"请到支付渠道后台核对这笔交易：确实收到了钱，就在渠道后台原路退给客户（这笔没记进系统，系统里退不了），或联系技术核对。")
}

// notifyPaymentNeedsReview 收款要管理员核对时的运营提醒（事件 pay.duplicate）。
func notifyPaymentNeedsReview(ctx context.Context, relatedType string, relatedID int64, paymentNo, gateway, amount, detail, advice string) {
	orderNo := ""
	if relatedType == "order" {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT order_no FROM orders WHERE id = $1`, relatedID).Scan(&orderNo)
	}
	head, content := "支付单 "+paymentNo, detail
	if orderNo != "" {
		head, content = "订单 "+orderNo+" 的支付单 "+paymentNo, "订单 "+orderNo+"："+detail
	}
	notify_service.NotifyOps(ctx, notify_service.EventPayDuplicate,
		"收款待核对："+head+" 收到 "+amount+"，没入账",
		content+"\n"+advice,
		map[string]string{"order_no": orderNo, "payment_no": paymentNo, "amount": amount, "pay_method": gateway, "detail": detail})
}
