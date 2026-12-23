package asset_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/live"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *AssetService) Recharge(ctx context.Context, c *app.RequestContext, req *asset.RechargeReq) (*asset.RechargeResp, int) {
	var resp asset.RechargeResp

	// 1. 校验金额 > 0
	amt, err := money.ParseStrict(req.Amount)
	if err != nil || !amt.IsPositive() {
		hlog.CtxWarnf(ctx, "Recharge: invalid amount %q", req.Amount)
		return &resp, code.InvalidAmount
	}
	// 充值只能走外部收款渠道；"balance" 是订单支付才有的余额抵扣，拿余额充余额没有意义
	if req.PayMethod == "" || req.PayMethod == "balance" {
		return &resp, code.UnsupportedPayMethod
	}
	// 后台可配的最低充值金额（0 = 不限制）
	if min := RechargeMinAmount(ctx); min.IsPositive() && amt.LessThan(min) {
		hlog.CtxWarnf(ctx, "Recharge: amount %s below min %s", money.Format(amt), money.Format(min))
		return &resp, code.RechargeBelowMin
	}

	// 2. 解析账户类型 (默认 1=cash)
	accountType := int32(1)
	if req.AccountType != nil {
		accountType = *req.AccountType
	}

	// 3. 找到当前租户对应类型的账户
	// 这里采用：从 ctx/上下文 获取 tenant_id, 然后筛选 type
	var tenantID int64
	defer func() { live.Notify(live.ModuleBalance, tenantID, 0) }()
	if v, ok := c.Get("tenant_id"); ok {
		if tid, ok := v.(int64); ok && tid > 0 {
			tenantID = tid
		}
	}
	if tenantID <= 0 {
		hlog.CtxWarnf(ctx, "Recharge: tenant_id missing in context")
		return &resp, code.AssetTenantMissing
	}

	listResp := s.assetRepo.ListAssetAccount(ctx, &repo.ListAssetAccountReq{
		TenantId:    &tenantID,
		AccountType: &accountType,
		Page:        1,
		Limit:       1,
	})
	if listResp == nil || len(listResp.List) == 0 {
		// 现金账户按需创建。租户建好时并没有资产账户（只有退款入余额与返佣
		// 两条路径会顺手建），于是新用户第一次充值必然撞"资产账户不存在"——
		// 等于所有新客户都充不了值。信用/赠送账户由管理端开通，不在此自动建。
		if accountType != 1 {
			hlog.CtxWarnf(ctx, "Recharge: account not found tenant=%d type=%d", tenantID, accountType)
			return &resp, code.AssetAccountNotFound
		}
		created := ensureCashAccount(ctx, s.assetRepo, tenantID)
		if created == nil {
			hlog.CtxErrorf(ctx, "Recharge: create cash account failed tenant=%d", tenantID)
			return &resp, code.AssetAccountNotFound
		}
		listResp = &repo.ListAssetAccountResp{List: []entity.AssetAccount{*created}, Count: 1}
	}
	acc := listResp.List[0]
	if acc.Status == repo.AssetAccountStatusFrozen {
		return &resp, code.AccountFrozen
	}
	if acc.Status == repo.AssetAccountStatusClosed {
		return &resp, code.AccountClosed
	}

	// 4. 分产品的渠道（支付宝、微信）先按设备场景挑产品（需求表 #4）。微信 JSAPI 要先跳去
	// 公众号网页授权拿 openid：这一步只把授权地址交给前端，不建支付单，回来带着 code 再调一次。
	pp, ok := globals.PaymentPluginFor(req.PayMethod)
	if !ok {
		// 未启用 / 未接入 / 收费插件授权不可用的支付方式：直接拒，不建待支付单（和付订单 pay_order.go 一样）。
		// 以前照样建一张待支付充值单、回一个打不开的占位支付链接再说「充值成功」（复查 verify-01）。
		// 前端只展示能用的渠道，走到这里的是过期页面、微信网页授权跳回来的自动再提交，或手工构造的请求。
		hlog.CtxWarnf(ctx, "Recharge: 支付方式 %q 现在用不了 tenant_id=%d", req.PayMethod, tenantID)
		return &resp, code.UnsupportedPayMethod
	}
	scene, clientIP, pageURL := utils.PaymentClient(c, req.GetScene(), req.GetPageUrl())
	payReq := plugin.PaymentRequest{
		Amount:     money.Format(amt),
		Currency:   currency.Base(),
		BaseAmount: money.Format(amt),
		NotifyURL:  utils.PaymentNotifyURL(c, req.PayMethod),
		ReturnURL:  utils.PaymentReturnURL(req.GetReturnUrl()),
		Scene:      scene,
		ClientIP:   clientIP,
		PageURL:    pageURL,
		OAuthCode:  req.GetOauthCode(),
	}
	// 外部支付插件拼不出回调地址就不建单（它没有自己的回调地址配置项，cr-1210 pay-N2）
	if why := utils.ExternalPluginNotifyURLMissing(req.PayMethod, payReq.NotifyURL); why != "" {
		hlog.CtxWarnf(ctx, "Recharge: %s tenant_id=%d", why, tenantID)
		if c != nil {
			utils.ErrorDetail(ctx, c, code.RechargeFailed, why)
			c.Abort()
		}
		return &resp, code.RechargeFailed
	}
	plan, err := plugin.PlanFor(ctx, pp, payReq)
	if err != nil {
		hlog.CtxWarnf(ctx, "Recharge: plan payment via plugin %s scene=%s failed: %v", req.PayMethod, scene, err)
		rc := code.RechargeFailed
		if errors.Is(err, plugin.ErrPayAuthExpired) {
			rc = code.PaymentAuthExpired // 微信授权失效：客户重新点支付就会重新授权，前端按这个码提示
		}
		if c != nil {
			utils.ErrorDetail(ctx, c, rc, err.Error())
			c.Abort()
		}
		return &resp, rc
	}
	if plan != nil && plan.AuthURL != "" {
		resp.Amount = money.Format(amt)
		resp.PayUrl = plan.AuthURL
		resp.PayMode = plugin.PayModeOAuth
		resp.PayProduct = plan.Product
		hlog.CtxInfof(ctx, "Recharge: tenant_id=%d method=%s scene=%s product=%s pay_mode=oauth 先去网页授权，未建支付单",
			tenantID, req.PayMethod, scene, plan.Product)
		return &resp, code.RechargeSuccess
	}
	if plan != nil && plan.OpenInBrowser != "" {
		// 这个场景付不了（微信里拦支付宝页面）：不建支付单，让客户换到浏览器里重新点付款
		resp.Amount = money.Format(amt)
		resp.PayMode = plugin.PayModeOpenInBrowser
		resp.PayProduct = plan.Product
		resp.Instructions = plan.OpenInBrowser
		hlog.CtxInfof(ctx, "Recharge: tenant_id=%d method=%s scene=%s product=%s pay_mode=open_in_browser 这个场景付不了，未建支付单",
			tenantID, req.PayMethod, scene, plan.Product)
		return &resp, code.RechargeSuccess
	}
	payReq.Plan = plan
	product, payerKey := payReq.Plan.Keys()

	// 5. 两步式充值 (architecture §5.6)：先创建 pending payment，入账由网关回调驱动。
	// 用的哪种支付产品记在 extra.pay_product（不加列），对账、排查时看得到走的是当面付还是网页支付。
	paymentNo := fmt.Sprintf("RCG%d%d", time.Now().UnixNano(), acc.Id)
	if _, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, extra, created_at, updated_at)
		 VALUES ($1, $2, 'recharge', $3::numeric, $4, 'asset_account', $5, 0,
		         CASE WHEN $6::text = '' THEN NULL
		              ELSE jsonb_strip_nulls(jsonb_build_object('pay_product', $6::text, 'pay_payer', NULLIF($7::text, ''))) END,
		         NOW(), NOW())`,
		paymentNo, tenantID, money.Format(amt), req.PayMethod, acc.Id, product, payerKey); err != nil {
		hlog.CtxErrorf(ctx, "Recharge: create payment failed account=%d: %v", acc.Id, err)
		return &resp, code.RechargeFailed
	}

	// 6. 生成支付链接：走支付插件（registry 分发，见 pkg/plugin）
	payURL := ""
	instructions := ""
	manual := false
	payMode, qrContent := "", ""
	var jsapiParams map[string]string
	payReq.Subject = "账户充值 " + paymentNo
	payReq.OutTradeNo = paymentNo
	res, err := pp.CreatePayment(ctx, payReq)
	if err == nil {
		err = recordRechargeCharged(ctx, paymentNo, money.Format(amt), res)
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "Recharge: create payment via plugin %s failed: %v", req.PayMethod, err)
		// 原因要给人看到：只回一句「充值失败」，客户和运营都只能猜
		// （最常见的是本位币换了以后网关币种没录汇率）
		if c != nil {
			utils.ErrorDetail(ctx, c, code.RechargeFailed, err.Error())
			c.Abort() // handler 里的 utils.Ok 看到 aborted 不再写第二段响应体
		}
		return &resp, code.RechargeFailed
	}
	payURL = res.PayURL
	// 对公转账/USDT 等线下渠道没有支付链接，只有付款指引；前端据此展示指引 + 上传凭证，
	// 财务在管理端「收款确认」后走与网关回调相同的入账链路
	instructions = res.Instructions
	manual = res.Manual
	// 跳转还是画二维码由后端说清楚：微信 Native 的 pay_url 是 weixin:// 码串，跳过去付不了（需求表 #1）
	payMode, qrContent = res.Presentation()
	jsapiParams = res.JSAPIParams
	if res.Product != "" {
		product = res.Product
	}

	resp.OrderNo = paymentNo
	resp.PaymentNo = paymentNo
	resp.PayUrl = payURL
	resp.Amount = money.Format(amt)
	resp.Instructions = instructions
	resp.Manual = manual
	resp.PayMode = payMode
	resp.QrContent = qrContent
	resp.PayProduct = product
	resp.JsapiParams = jsapiParams
	if product != "" {
		hlog.CtxInfof(ctx, "Recharge: payment_no=%s method=%s scene=%s product=%s pay_mode=%s", paymentNo, req.PayMethod, scene, product, payMode)
	}

	return &resp, code.RechargeSuccess
}

// recordRechargeCharged 网关换过币种时，把插件回报的实收金额/币种写回充值支付单，回调按它核。
//
// 与订单支付同一口径（order_service.recordCharged）：回报值必须与充值额按汇率折算的对得上，
// 否则拒绝建单——回调核对比的正是这个值，不校验的话插件（或路上的中间人）报一个
// "USD 0.01" 就能让整笔充值到账。写回失败也拒绝：支付单上没记网关币种，回调必然对不上账。
func recordRechargeCharged(ctx context.Context, paymentNo, amount string, res *plugin.PaymentResult) error {
	if res == nil || res.ChargedAmount == "" || res.ChargedCurrency == "" {
		return nil
	}
	cur, charged, err := currency.VerifyCharged(ctx, globals.DB.Pool, res.ChargedAmount, res.ChargedCurrency, amount, amount, currency.Base())
	if err != nil {
		return err
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE payments SET currency = $2, foreign_amount = $3::numeric, updated_at = NOW()
		WHERE payment_no = $1 AND status = 0`, paymentNo, cur, charged); err != nil {
		return fmt.Errorf("记录网关实收金额失败: %w", err)
	}
	return nil
}

// ensureCashAccount 为租户创建默认现金账户（CNY、余额 0、正常状态）。
// 并发下可能两个请求同时建：这里创建后再按 tenant+type 回读一次，
// 取 priority/id 最小的那个，与其余读路径的排序口径一致。
func ensureCashAccount(ctx context.Context, r repo.AssetRepo, tenantID int64) *entity.AssetAccount {
	acc := &entity.AssetAccount{
		TenantId:       tenantID,
		Type:           "cash",
		Currency:       currency.Base(),
		Name:           "现金账户",
		Balance:        "0",
		FrozenAmount:   "0",
		TotalRecharged: "0",
		TotalConsumed:  "0",
		CreditLimit:    "0",
		Priority:       0,
		Status:         repo.AssetAccountStatusActive,
	}
	if !r.CreateAccount(ctx, acc) {
		return nil
	}
	typ := int32(1)
	got := r.ListAssetAccount(ctx, &repo.ListAssetAccountReq{TenantId: &tenantID, AccountType: &typ, Page: 1, Limit: 1})
	if got == nil || len(got.List) == 0 {
		return acc
	}
	return &got.List[0]
}
