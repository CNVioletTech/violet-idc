package payment_service

import (
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// confirmByPaymentNo 以本地支付单金额认定到账，复用网关回调的入账/开通链路。
// 供 USDT 监听回调与管理端人工确认共用（对公转账、USDT 等无网关自动回调的渠道）。
//
// gateway 必须就是这张支付单登记的收款渠道；"offline"（人工确认）是唯一例外，
// 财务在管理端确认线下到账时用它，确认后仍以支付单自己的渠道入账。
// 缺这道校验时，任何一个确认入口都能替别的渠道认款——USDT 监听密钥泄露
// 就足以把别人家支付宝的待付单确认成已付。
//
// notifiedAmount 是回调声明的渠道侧金额（人工确认传空）：渠道若实现了
// plugin.AmountVerifier（USDT 按汇率折算数量），由插件自己核对够不够。
func confirmByPaymentNo(ctx context.Context, gateway, paymentNo, gatewayTradeNo, notifiedAmount string) bool {
	var amount, method, payCurrency, chargedAmt string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT amount::numeric::text, COALESCE(payment_method, ''), COALESCE(currency, ''), COALESCE(foreign_amount::numeric::text, '')
		 FROM payments WHERE payment_no = $1`,
		paymentNo).Scan(&amount, &method, &payCurrency, &chargedAmt); err != nil {
		hlog.CtxErrorf(ctx, "confirmByPaymentNo: payment %s not found: %v", paymentNo, err)
		return false
	}
	from := strings.ToLower(strings.TrimSpace(gateway))
	method = strings.TrimSpace(method)
	if method == "" || (from != strings.ToLower(method) && from != "offline") {
		hlog.CtxErrorf(ctx, "confirmByPaymentNo: channel mismatch payment_no=%s confirm_from=%s payment_method=%s",
			paymentNo, gateway, method)
		return false
	}
	if notifiedAmount != "" {
		if pp, ok := globals.PaymentPluginForSettle(method); ok {
			if av, ok := pp.(plugin.AmountVerifier); ok {
				if err := av.VerifyAmount(ctx, paymentNo, amount, notifiedAmount); err != nil {
					hlog.CtxErrorf(ctx, "confirmByPaymentNo: amount check failed payment_no=%s: %v", paymentNo, err)
					return false
				}
			}
		}
	}
	// 一律以支付单自己的渠道入账，人工确认不改写渠道归属。
	// 核对金额要和 handleGatewayPaid 的口径一致：客户按结算币付款（线下转账/USDT 指引
	// 按结算币显示金额）时，支付单上记的实付是 foreign_amount，不是本位币记账额。
	expect := amount
	if !currency.IsBase(payCurrency) && money.IsPositive(chargedAmt) {
		expect = chargedAmt
	}
	return handleGatewayPaid(ctx, method, paymentNo, gatewayTradeNo, expect)
}

// UsdtNotify USDT 链上监听服务回调：插件按共享密钥验签 → 以本地金额确认到账。
// 路由：POST /api/v1/payments/usdt/notify（不挂 JWT，靠密钥鉴权）。
func UsdtNotify(ctx context.Context, c *app.RequestContext) {
	pp, ok := globals.PaymentPluginForSettle("usdt")
	if !ok {
		c.JSON(consts.StatusInternalServerError, map[string]string{"code": "FAIL", "message": "disabled"})
		return
	}
	notify, err := pp.VerifyCallback(ctx, pluginCallback(nil, nil, c.Request.Body()))
	if err != nil {
		hlog.CtxWarnf(ctx, "UsdtNotify: verify failed: %v", err)
		c.JSON(consts.StatusUnauthorized, map[string]string{"code": "FAIL", "message": "verify failed"})
		return
	}
	if !notify.Paid || notify.OutTradeNo == "" {
		c.JSON(consts.StatusOK, map[string]string{"code": "SUCCESS"})
		return
	}
	if confirmByPaymentNo(ctx, "usdt", notify.OutTradeNo, notify.GatewayTradeNo, notify.TotalAmount) {
		c.JSON(consts.StatusOK, map[string]string{"code": "SUCCESS"})
		return
	}
	c.JSON(consts.StatusInternalServerError, map[string]string{"code": "FAIL", "message": "process failed"})
}

// AdminConfirmPayment 管理端人工确认收款（对公转账/USDT 等线下渠道）。
// 路由：POST /api/v1/admin/payments/:id/confirm  body: {"trade_no":"银行流水号/链上哈希","remark":"备注"}
func AdminConfirmPayment(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.PaymentModNotFound)
		return
	}
	var body struct {
		TradeNo string `json:"trade_no"`
		Remark  string `json:"remark"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &body)

	ret := ConfirmPaymentReceived(ctx, id, utils.CurrentAdminID(c), body.TradeNo, body.Remark)
	if !code.IsSuccess(ret) {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, ret, nil)
}

// ConfirmPaymentReceived 人工确认一张待支付单已到账：以本地金额入账，复用网关回调的入账/开通链路。
//
// 管理端「确认收款」（AdminConfirmPayment）和审批中心「线下入款」最后一步通过共用这一段，
// 不另写入账逻辑。返回业务码：PaymentModSuccess；重复确认回 PaymentModAlreadyConfirmed
// （也是成功码，但没有重复入账）；其余为错误码。
func ConfirmPaymentReceived(ctx context.Context, id, operatorID int64, tradeNo, remark string) int {
	if id <= 0 {
		return code.PaymentModNotFound
	}
	var paymentNo, method, relatedType string
	var status int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT payment_no, payment_method, status, COALESCE(related_type, '') FROM payments WHERE id = $1`, id).
		Scan(&paymentNo, &method, &status, &relatedType); err != nil {
		return code.PaymentModNotFound
	}
	if status == 1 {
		// 幂等：不重复入账，但要让点第二次的人看到"已确认"而不是又一次"成功"
		return code.PaymentModAlreadyConfirmed
	}
	// 已关闭的订单支付单也能确认（2.6.3.1 A1，复核 P2-1 起不论为什么关的）：客户线下转了账又去点了别的渠道，
	// 对公转账单被关掉了，财务看到钱到了还得能入账。算不算进订单由 handleGatewayPaid → ApplyGatewayMoneyTx 定
	// （订单还差这么多就入账，否则记成没算进订单、提醒退款），和补单、回调一个口径。
	closedOrder := status == paymentStatusClosed && relatedType == "order"
	if status != 0 && !closedOrder {
		return code.PaymentModInvalidStatus
	}

	if tradeNo == "" {
		tradeNo = "manual-" + paymentNo
	}
	if !confirmByPaymentNo(ctx, method, paymentNo, tradeNo, "") {
		return code.PaymentConfirmFailed
	}
	// 记录确认操作者与备注（不影响主流程）
	if remark != "" || operatorID > 0 {
		if remark == "" {
			remark = "管理员确认收款"
		}
		// 取不到操作人时宁可不写这段后缀：写死"操作人 0"会让对账以为存在 id=0 的管理员
		if operatorID > 0 {
			remark += "（操作人 " + strconv.FormatInt(operatorID, 10) + "）"
		}
		// 标了重复收款的单（入账时发现订单已被别的单付清）保留原来的备注，确认人的备注接在后面，
		// 后台支付记录里还看得到「重复收款，待退款」
		if _, err := globals.DB.Pool.Exec(ctx,
			`UPDATE payments SET remark = CASE WHEN COALESCE(extra, '{}'::jsonb) ? 'duplicate_of'
			                                   THEN COALESCE(remark, '') || ' ' || $2 ELSE $2 END,
			        updated_at = NOW() WHERE id = $1`,
			id, remark); err != nil {
			hlog.CtxWarnf(ctx, "AdminConfirmPayment: write remark failed id=%d: %v", id, err)
		}
	}
	hlog.CtxInfof(ctx, "AdminConfirmPayment: payment_no=%s method=%s confirmed by admin %d", paymentNo, method, operatorID)
	return code.PaymentModSuccess
}

// SubmitPaymentVoucher 用户提交付款凭证（水单截图 URL + 说明），供财务核对。
// 路由：POST /api/v1/payments/:paymentNo/voucher  body: {"voucher_url":"...","note":"..."}
func SubmitPaymentVoucher(ctx context.Context, c *app.RequestContext) {
	paymentNo := c.Param("paymentNo")
	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		utils.Error(ctx, c, code.PaymentUserIdentityMissing)
		return
	}
	var tenantID int64
	if v, exists := c.Get("tenant_id"); exists {
		if t, isInt := v.(int64); isInt {
			tenantID = t
		}
	}
	if tenantID <= 0 {
		utils.Error(ctx, c, code.PaymentUserIdentityMissing)
		return
	}
	var body struct {
		VoucherURL string `json:"voucher_url"`
		Note       string `json:"note"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &body); err != nil || body.VoucherURL == "" {
		utils.Error(ctx, c, code.PaymentVoucherRequired)
		return
	}
	// 凭证地址会在管理端"待确认收款"里渲染成可点的链接：只收 http(s) 绝对地址并限长，
	// 否则任何注册用户填一个 javascript: 地址就能打财务管理员的会话。
	body.VoucherURL = strings.TrimSpace(body.VoucherURL)
	if u, err := url.Parse(body.VoucherURL); err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" || len(body.VoucherURL) > 512 {
		utils.Error(ctx, c, code.PaymentVoucherRequired)
		return
	}
	if len([]rune(body.Note)) > 500 {
		body.Note = string([]rune(body.Note)[:500])
	}
	voucher, _ := sonic.MarshalString(map[string]string{
		"voucher_url": body.VoucherURL,
		"note":        body.Note,
	})
	// 审批中心已经开始审这张单（有审批进度）：不再接受新凭证（安全检查第 7 条）。审到一半换掉凭证，前面步骤核对的
	// 就不是同一张了，最后一步确认的却是新凭证。先查一次给明确提示；UPDATE 里再带上同一个条件，免得查完到写入之间
	// 正好有人开始审。审批中心的表没迁移（读失败）时照旧接受——那时也不可能有审批进度。
	locked, checked := voucherLocked(ctx, paymentNo, tenantID)
	if locked {
		utils.Error(ctx, c, code.PaymentVoucherLocked)
		return
	}
	cond := ""
	if checked {
		cond = ` AND NOT EXISTS (SELECT 1 FROM approval_progress ap WHERE ap.biz_type = 'offline_payment' AND ap.biz_id = payments.id)`
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE payments
		SET callback_data = COALESCE(callback_data, '{}'::jsonb) || $3::jsonb, updated_at = NOW()
		WHERE payment_no = $1 AND tenant_id = $2 AND status = 0`+cond, paymentNo, tenantID, voucher)
	if err != nil || tag.RowsAffected() == 0 {
		if l, _ := voucherLocked(ctx, paymentNo, tenantID); l {
			utils.Error(ctx, c, code.PaymentVoucherLocked)
			return
		}
		utils.Error(ctx, c, code.PaymentModNotFound)
		return
	}
	// 告诉客户订单最多留到什么时候（传过凭证的单到付款时限不会取消，但也不会一直等，见 order_service/voucher_hold.go）
	var orderID int64
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(related_id, 0) FROM payments WHERE payment_no = $1 AND related_type = 'order'`, paymentNo).Scan(&orderID)
	if at, ok := order_service.VoucherHoldUntil(ctx, []int64{orderID})[orderID]; ok {
		utils.Ok(ctx, c, code.PaymentModSuccess, map[string]any{"hold_until": at.Local().Format(time.RFC3339)})
		return
	}
	utils.Ok(ctx, c, code.PaymentModSuccess, nil)
}

// voucherLocked 这张支付单在审批中心是不是已经开始审了（有「线下入款」的审批进度）。checked=false 表示没查成
// （审批中心的表还没迁移之类），调用方按没开始审处理。
func voucherLocked(ctx context.Context, paymentNo string, tenantID int64) (locked, checked bool) {
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT EXISTS (SELECT 1 FROM approval_progress ap JOIN payments p ON p.id = ap.biz_id
		                WHERE ap.biz_type = 'offline_payment' AND p.payment_no = $1 AND p.tenant_id = $2)`,
		paymentNo, tenantID).Scan(&locked)
	return locked, err == nil
}
