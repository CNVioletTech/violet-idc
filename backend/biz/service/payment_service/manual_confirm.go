package payment_service

import (
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"context"
	"net/url"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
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
		if pp, ok := globals.PaymentPluginFor(method); ok {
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
	pp, ok := globals.PaymentPluginFor("usdt")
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

	var paymentNo, method string
	var status int16
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT payment_no, payment_method, status FROM payments WHERE id = $1`, id).
		Scan(&paymentNo, &method, &status); err != nil {
		utils.Error(ctx, c, code.PaymentModNotFound)
		return
	}
	if status == 1 {
		// 幂等：不重复入账，但要让点第二次的人看到"已确认"而不是又一次"成功"
		utils.Ok(ctx, c, code.PaymentModAlreadyConfirmed, nil)
		return
	}
	if status != 0 {
		utils.Error(ctx, c, code.PaymentModInvalidStatus)
		return
	}

	tradeNo := body.TradeNo
	if tradeNo == "" {
		tradeNo = "manual-" + paymentNo
	}
	if !confirmByPaymentNo(ctx, method, paymentNo, tradeNo, "") {
		utils.Error(ctx, c, code.PaymentConfirmFailed)
		return
	}
	// 记录确认操作者与备注（不影响主流程）
	operatorID := utils.CurrentAdminID(c)
	if body.Remark != "" || operatorID > 0 {
		remark := body.Remark
		if remark == "" {
			remark = "管理员确认收款"
		}
		// 取不到操作人时宁可不写这段后缀：写死"操作人 0"会让对账以为存在 id=0 的管理员
		if operatorID > 0 {
			remark += "（操作人 " + strconv.FormatInt(operatorID, 10) + "）"
		}
		if _, err := globals.DB.Pool.Exec(ctx,
			`UPDATE payments SET remark = $2, updated_at = NOW() WHERE id = $1`,
			id, remark); err != nil {
			hlog.CtxWarnf(ctx, "AdminConfirmPayment: write remark failed id=%d: %v", id, err)
		}
	}
	hlog.CtxInfof(ctx, "AdminConfirmPayment: payment_no=%s method=%s confirmed by admin %d", paymentNo, method, operatorID)
	utils.Ok(ctx, c, code.PaymentModSuccess, nil)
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
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE payments
		SET callback_data = COALESCE(callback_data, '{}'::jsonb) || $3::jsonb, updated_at = NOW()
		WHERE payment_no = $1 AND tenant_id = $2 AND status = 0`, paymentNo, tenantID, voucher)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.PaymentModNotFound)
		return
	}
	utils.Ok(ctx, c, code.PaymentModSuccess, nil)
}
