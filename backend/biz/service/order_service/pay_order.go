package order_service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// payments.status 口径（见 repo/payment_repo.go：0 待支付 / 1 成功 / 2 失败 / 3 已关闭）。
// repo 里那份是包内私有常量，这里不跨包引用私有符号，按同一口径本地声明。
const (
	paymentStatusPending int16 = 0
	paymentStatusClosed  int16 = 3
)

// PayOrder 发起订单支付（集成 payment / asset / coupon 模块）
//
// 流程:
//  1. 校验用户身份与所有权
//  2. 状态必须为 status=0 (待支付) 且未过期
//  3. 根据 pay_method 处理:
//     - balance: 在事务内 SELECT FOR UPDATE 资产账户(优先级排序)，逐个扣减直到覆盖订单金额，每次扣减写 asset_transaction
//     - alipay/wechat/bank: 创建 payment 记录 + 占位 pay_url，返回前端跳转（真正支付由网关回调驱动）
//  4. 仅 balance 完成时立即 MarkPaid; 其他方法保持 pending 等回调
//  5. 若订单含 coupon_id, balance 支付成功后调用 RedeemCoupon 核销
//  6. 发布 `order.paid` 事件触发资源开通; MQ 关闭时同步内联调用 provisioning (architecture.md §5.1)
func (s *OrderService) PayOrder(ctx context.Context, c *app.RequestContext, req *order.PayOrderReq) (*order.PayOrderResp, int) {
	resp := &order.PayOrderResp{}

	userID, ok := middleware.GetUserIDFromClaims(ctx, c)
	if !ok || userID <= 0 {
		return resp, code.OrderUserIdentityMissing
	}
	tenant := s.tenantRepo.FindByUserId(ctx, userID)
	if tenant == nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			// 子账号成员：ctx 里是所属团队租户（tenants.user_id 直查只认所有者）
			tenant = s.tenantRepo.FindByID(ctx, tid)
		}
	}
	if tenant == nil {
		return resp, code.OrderUserIdentityMissing
	}

	current := s.orderRepo.FindByID(ctx, req.GetId())
	if current == nil {
		return resp, code.OrderNotFound
	}
	if current.TenantId != tenant.Id {
		hlog.CtxWarnf(ctx, "PayOrder: tenant mismatch id=%v", req.GetId())
		return resp, code.OrderNotFound
	}
	if current.Status == 1 {
		return resp, code.OrderAlreadyPaid
	}
	if current.Status != 0 {
		return resp, code.OrderInvalidStatus
	}
	if expires := time.Time(current.ExpiresAt); !expires.IsZero() && time.Now().After(expires) {
		return resp, code.OrderExpired
	}

	payMethod := req.GetPayMethod()
	if payMethod == "" {
		payMethod = "balance"
	}
	// 组合支付：pay_method = "balance+alipay" —— 先把余额用掉，差额走网关。
	// 余额够整单时就是普通余额支付；余额为 0 时就是普通网关支付。
	useBalance := false
	if strings.HasPrefix(payMethod, "balance+") {
		useBalance = true
		payMethod = strings.TrimPrefix(payMethod, "balance+")
		if payMethod == "" || payMethod == "balance" {
			return resp, code.InvalidRequest
		}
	}
	// 开放 API（密钥调用）只允许余额支付：网关支付返回的是要人打开的 pay_url，
	// 机器通道没人去点，只会留下一堆 pending 支付单；而且 pay_method 是自由字符串，
	// 不限的话任意值都会被当成网关名写进 payments 表。
	if c != nil {
		if _, viaAPIKey := c.Get(middleware.CtxKeyApiKeyID); viaAPIKey && payMethod != "balance" {
			hlog.CtxWarnf(ctx, "PayOrder: 开放 API 不支持 pay_method=%q order=%d", payMethod, req.GetId())
			return resp, code.InvalidRequest
		}
	}

	paymentNo := fmt.Sprintf("PAY%d", time.Now().UnixNano())
	// 还差多少：组合支付会先扣一部分余额记进 paid_amount，订单仍待支付；
	// 再来付时（换渠道、重开弹窗）只收剩下的，不能按整单再收一遍。
	//
	// 这里算出的只是"事务外的估计值"，用于挑选支付方式；组合支付真正扣多少、
	// 差额还剩多少，以 holdBalanceForOrder 在订单行锁内重算的为准（并发双击时
	// 两个请求在这里看到的都是同一个旧值，不能拿它去建网关单）。
	amountStr := money.SubFloor0(current.PayableAmount, current.PaidAmount)
	if !money.IsPositive(amountStr) {
		// 应付 0 元（全免券 / 免费商品）：没有任何渠道会为 0 元建单，
		// 直接置已支付并开通；否则订单永远待支付、到点被超时任务取消。
		if !money.IsPositive(string(current.PayableAmount)) {
			return s.completeZeroPayableOrder(ctx, current, resp)
		}
		return resp, code.OrderAlreadyPaid
	}

	// 组合支付这一路里，本请求扣掉的余额。网关建单失败时据此决定要不要把余额退回去
	// （见 abortCombinedPay）：只退本请求扣的，别人之前扣的那次仍挂在有效的待支付单上。
	heldThisTime := ""
	holdBalance := false
	if useBalance {
		// 网关插件没启用就别先把余额扣了：扣完只能给用户一个占位链接，钱却已经冻在订单上。
		if _, ok := globals.PaymentPluginFor(payMethod); !ok {
			hlog.CtxWarnf(ctx, "PayOrder: 组合支付的网关 %s 未启用 order=%d", payMethod, current.Id)
			return resp, code.OrderPayFailed
		}
		avail := s.availableBalance(ctx, current.TenantId)
		switch {
		case avail.GreaterThanOrEqual(money.Parse(amountStr)):
			payMethod = "balance" // 余额够，就是普通余额支付
		case avail.IsPositive():
			holdBalance = true
		}
	}

	// 分产品的渠道（支付宝、微信）先按设备场景挑产品（需求表 #4）。放在扣余额之前：
	// 微信 JSAPI 要先跳去公众号网页授权拿 openid，这一步不建支付单、也不该先把余额冻上。
	scene, clientIP, pageURL := utils.PaymentClient(c, req.GetScene(), req.GetPageUrl())
	var plan *plugin.PaymentPlan
	if payMethod != "balance" {
		if pp, ok := globals.PaymentPluginFor(payMethod); ok {
			// 外部支付插件拼不出回调地址就不建单（它没有自己的回调地址配置项，cr-1210 pay-N2）。放在冻余额、建单之前
			if why := utils.ExternalPluginNotifyURLMissing(payMethod, utils.PaymentNotifyURL(c, payMethod)); why != "" {
				hlog.CtxWarnf(ctx, "PayOrder: %s order_no=%s", why, current.OrderNo)
				if c != nil {
					utils.ErrorDetail(ctx, c, code.OrderPayFailed, why)
					c.Abort()
				}
				return resp, code.OrderPayFailed
			}
			var err error
			plan, err = plugin.PlanFor(ctx, pp, plugin.PaymentRequest{
				ReturnURL: req.GetReturnUrl(), Scene: scene, ClientIP: clientIP, PageURL: pageURL, OAuthCode: req.GetOauthCode(),
			})
			if err != nil {
				hlog.CtxWarnf(ctx, "PayOrder: plan payment via plugin %s scene=%s order_no=%s failed: %v", payMethod, scene, current.OrderNo, err)
				rc := code.OrderPayFailed
				if errors.Is(err, plugin.ErrPayAuthExpired) {
					rc = code.PaymentAuthExpired // 微信授权失效：客户重新点支付就会重新授权，前端按这个码提示
				}
				if c != nil {
					utils.ErrorDetail(ctx, c, rc, err.Error())
					c.Abort()
				}
				return resp, rc
			}
			if plan != nil && plan.AuthURL != "" {
				resp.OrderNo = current.OrderNo
				resp.Amount = amountStr
				resp.PayStatus = "pending"
				resp.PayUrl = plan.AuthURL
				resp.PayMode = plugin.PayModeOAuth
				resp.PayProduct = plan.Product
				hlog.CtxInfof(ctx, "PayOrder: order_no=%s method=%s scene=%s product=%s pay_mode=oauth 先去网页授权，未建支付单",
					current.OrderNo, payMethod, scene, plan.Product)
				return resp, code.OrderSuccess
			}
			if plan != nil && plan.OpenInBrowser != "" {
				// 这个场景付不了（微信里拦支付宝页面）：不建支付单、不冻余额、不动已有的待支付单，
				// 让客户换到浏览器里重新点付款
				resp.OrderNo = current.OrderNo
				resp.Amount = amountStr
				resp.PayStatus = "pending"
				resp.PayMode = plugin.PayModeOpenInBrowser
				resp.PayProduct = plan.Product
				resp.Instructions = plan.OpenInBrowser
				hlog.CtxInfof(ctx, "PayOrder: order_no=%s method=%s scene=%s product=%s pay_mode=open_in_browser 这个场景付不了，未建支付单",
					current.OrderNo, payMethod, scene, plan.Product)
				return resp, code.OrderSuccess
			}
			if plan != nil && plan.Fresh {
				// 当面付这类同一单号只能申请一次码的产品：码还在有效期、支付单还待支付，同一订单再点就回同一张码，
				// 不申请新码、不关旧码——客户拿着哪张码付都是同一张单（cr-1210 pay-02）。放在冻余额之前。
				if fc := s.findFreshCode(ctx, current.Id, payMethod, plan.Product); fc != nil {
					s.closeOtherPendingPayments(ctx, current.Id, fc.paymentNo)
					resp.OrderNo = current.OrderNo
					resp.Amount = amountStr
					resp.PayStatus = "pending"
					resp.PayUrl = fc.payURL
					resp.PayMode = fc.mode
					resp.QrContent = fc.qr
					resp.PaymentNo = fc.paymentNo
					resp.PayProduct = plan.Product
					hlog.CtxInfof(ctx, "PayOrder: order_no=%s method=%s product=%s 码还有效，回同一张 payment_no=%s",
						current.OrderNo, payMethod, plan.Product, fc.paymentNo)
					return resp, code.OrderSuccess
				}
			}
			// 这次要新建支付单、替换本单在这个渠道上还开着的旧单时——当面付码过期或已关、微信 H5 换了网络
			// （付款人是 IP）、换了产品、组合支付差额变了……——先问网关旧单是不是已经付了（cr-1210 pay-02）：
			// 客户付了旧单、回调还没到又点一次时，旧单一关回调就入不了账，还会再拿到一张新单。
			// 能复用旧单就不查（复用的单下单失败另有 pay-01 那条）；要冻余额的话差额会变、不会复用，照样查。
			// 放在冻余额之前：已付的话这次什么都不用扣。
			planProduct, planPayer := plan.Keys()
			if (plan != nil && plan.Fresh) || holdBalance ||
				s.findReusablePayment(ctx, current.Id, payMethod, planProduct, planPayer, plan != nil && plan.Legacy) == "" {
				if no, paid, settled := s.settlePaidPredecessor(ctx, pp, current.Id, payMethod); settled {
					resp.OrderNo = current.OrderNo
					resp.Amount = amountStr
					resp.PayStatus = "paid"
					resp.PayMode = plugin.PayModePaid
					resp.PaymentNo = no
					resp.PayProduct = planProduct
					return resp, code.OrderSuccess
				} else if paid {
					if c != nil {
						utils.ErrorDetail(ctx, c, code.OrderPayFailed, "这笔订单在网关那边已经付过款了，正在入账，请稍后刷新页面查看，不要重复付款")
						c.Abort()
					}
					return resp, code.OrderPayFailed
				}
			}
		}
	}

	if holdBalance {
		part, left, c2 := s.holdBalanceForOrder(ctx, current.Id, current.TenantId, paymentNo+"B")
		if c2 != code.OrderSuccess {
			return resp, c2
		}
		if !money.IsPositive(left) {
			// 锁内发现已经付清（并发的另一次请求刚办完）
			return resp, code.OrderAlreadyPaid
		}
		amountStr = left
		heldThisTime = part
		hlog.CtxInfof(ctx, "PayOrder: order_no=%s 余额抵扣 %s，剩余 %s 走 %s", current.OrderNo, part, amountStr, payMethod)
	}

	switch payMethod {
	case "balance":
		// 扣款 + 订单状态流转在同一事务内完成（payByBalance 内部锁订单行、
		// 复查状态并 MarkPaid）。此前二者分属两个事务，并发/过期时会出现
		// 「钱已扣、订单未支付」或「双击各扣一次」的资损，已合并消除。
		if c2 := s.payByBalance(ctx, balancePayment{
			orderID: current.Id, tenantID: current.TenantId, amount: amountStr,
			paymentNo: paymentNo, payMethod: payMethod,
			couponID: int64(current.CouponId), discount: string(current.DiscountAmount),
		}); c2 != code.OrderSuccess {
			return resp, c2
		}
		// 组合支付先抵扣、后来又用余额付清：之前给差额开的网关支付单还挂着，
		// 用户在那上面付款就是同一订单收两次，一律关掉。
		s.closeOtherPendingPayments(ctx, current.Id, paymentNo)
		// 订单已付清：通知/会员消费/返佣一律按整单口径（与网关回调路径一致），
		// 组合支付时 amountStr 只是余额付清的那部分差额。
		s.afterOrderPaid(ctx, current, payMethod)
		resp.PayStatus = "paid"
		resp.PayUrl = ""
		resp.PayMode = plugin.PayModePaid
	default:
		pp, ok := globals.PaymentPluginFor(payMethod)
		if !ok {
			// 未启用/未接入的网关：pay_method 是自由字符串，不拦的话任意值都能建出一张
			// 挂着占位链接的待支付单。前端只会展示已启用的渠道，走到这里的是过期页面或手工构造的请求。
			// 组合支付在前面已经拦过（扣余额之前），这里兜纯网关支付。
			hlog.CtxWarnf(ctx, "PayOrder: 支付方式 %q 未启用 order=%d", payMethod, current.Id)
			return resp, code.OrderPayFailed
		}
		// 网关这次要收多少、什么币：订单结算币种按锁定汇率折算（组合支付时是差额）
		gatewayAmount, gatewayCurrency := settledGatewayAmount(ctx, amountStr, current.Currency, current.ExchangeRate)
		product, payerKey := plan.Keys()
		// 网关支付：同一订单 + 同一渠道 + 同一种支付产品（+ 同一付款人）已有待支付的支付单时复用它，不再新建。
		//
		// 每点一次「去支付」就建一张 pending payment，等于给同一笔钱开了 N 个
		// 收款口子：用户在任意一个上付款，其余的仍挂在那里，运营用
		// AdminConfirmPayment / 网关补单把第二张也确认掉就重复入账一次。
		// 复用同一个 payment_no 还让网关侧天然幂等（out_trade_no 相同）。
		//
		// 产品不同不复用：同一个商户单号换一种产品再下单，网关会拒（微信换交易类型、JSAPI 换 openid
		// 报订单号重复；支付宝当面付已经建了交易，再拿同一单号走网页支付对不上）。换产品就新建一张，
		// 旧的由下面的 closeOtherPendingPayments 关掉，和换渠道一个处理。
		// 有的产品同一单号不能重复下单（支付宝当面付：同一单号不能重复申请二维码），每次都新建
		reusedNo := ""
		if plan == nil || !plan.Fresh {
			reusedNo = s.findReusablePayment(ctx, current.Id, payMethod, product, payerKey, plan != nil && plan.Legacy)
		}
		if reusedNo != "" {
			paymentNo = reusedNo
			hlog.CtxInfof(ctx, "PayOrder: reuse pending payment_no=%s order_id=%d method=%s product=%s",
				paymentNo, current.Id, payMethod, product)
		} else if err := s.createPayment(ctx, current.Id, current.TenantId, amountStr, payMethod, paymentNo, "pending",
			current.Currency, gatewayAmount, product, payerKey); err != nil {
			s.abortCombinedPay(ctx, current.Id, heldThisTime)
			return resp, code.OrderPayFailed
		}
		// 同渠道复用解决不了**跨渠道**重复支付：用户先点支付宝、再改点微信，
		// 两张 pending 支付单同时挂着，两个网关都能收到钱，两条回调都能入账
		// （handleGatewayPaid 只看单张支付单的 status），订单被收两次款。
		// 本单其余渠道的待支付单一律关闭，任何时刻只留一个开着的收款口子。
		s.closeOtherPendingPayments(ctx, current.Id, paymentNo)
		payReq := plugin.PaymentRequest{
			Subject:    "订单支付 " + current.OrderNo,
			OutTradeNo: paymentNo,
			Amount:     gatewayAmount,
			Currency:   gatewayCurrency,
			BaseAmount: amountStr,
			NotifyURL:  utils.PaymentNotifyURL(c, payMethod),
			ReturnURL:  req.GetReturnUrl(),
			Scene:      scene,
			ClientIP:   clientIP,
			PageURL:    pageURL,
			OAuthCode:  req.GetOauthCode(),
			Plan:       plan,
		}
		res, err := pp.CreatePayment(ctx, payReq)
		if err != nil && reusedNo != "" {
			// 复用的那张在网关那边下不了单了，先问网关这张单现在什么状态再决定（cr-1210 pay-01）：
			// 客户可能已经付了、回调还没到（微信对已付的单回 ORDERPAID），这时换新单、关旧单就是
			// 把客户付过的单关掉（回调再来会被拒），还发一张新码让他再付一次。
			paid, settled, qerr := settleIfPaidAtGateway(ctx, pp, payMethod, reusedNo)
			switch {
			case settled:
				// 已付：当场入账（和回调同一条链路），订单已付清，不发新码、不关它
				hlog.CtxWarnf(ctx, "PayOrder: 复用的支付单 %s 网关下单失败（%v），查单已付，当场入账", reusedNo, err)
				resp.OrderNo = current.OrderNo
				resp.Amount = amountStr
				resp.PayStatus = "paid"
				resp.PayMode = plugin.PayModePaid
				resp.PaymentNo = reusedNo
				resp.PayProduct = product
				return resp, code.OrderSuccess
			case paid:
				// 已付但当场没入成账：不换新单、不关它，回调重推或补单会再入账
				hlog.CtxErrorf(ctx, "PayOrder: 复用的支付单 %s 网关查单已付，但当场入账没成功", reusedNo)
				err = errors.New("这笔订单在网关那边已经付过款了，正在入账，请稍后刷新页面查看，不要重复付款")
			case qerr != nil:
				// 查不清：照 2.5.0.3 报错带原话，不换新单、不关它——之后回调或补单照常入账
				hlog.CtxWarnf(ctx, "PayOrder: 复用的支付单 %s 网关下单失败（%v），查单也失败（%v），不换新单", reusedNo, err, qerr)
			default:
				// 网关明说没付：最常见的是当面付 / Native 的码过了有效期，网关已经把这笔交易关了，
				// 同一单号再下单只会报「交易已关闭」，用户怎么点都付不了。换一张新单再下一次；
				// 旧单随后被关掉——真有人拿着旧码付了，回调会落到已关闭的单上被拦下告警，不会静默入账。
				freshNo := fmt.Sprintf("PAY%d", time.Now().UnixNano())
				hlog.CtxWarnf(ctx, "PayOrder: 复用的支付单 %s 网关下单失败（%v），查单未付，换新单 %s 重下", reusedNo, err, freshNo)
				if cerr := s.createPayment(ctx, current.Id, current.TenantId, amountStr, payMethod, freshNo, "pending",
					current.Currency, gatewayAmount, product, payerKey); cerr == nil {
					payReq.OutTradeNo = freshNo
					if res2, err2 := pp.CreatePayment(ctx, payReq); err2 == nil {
						paymentNo, res, err = freshNo, res2, nil
						s.closeOtherPendingPayments(ctx, current.Id, paymentNo)
					} else {
						s.closeOtherPendingPayments(ctx, current.Id, reusedNo) // 新单也没下成，关掉它，留着原来那张
					}
				}
			}
		}
		if err == nil {
			// 网关换过币种（支付宝只收人民币）：支付单记网关实收的币种与金额，回调按它核。
			// 插件回报的金额必须与我们按汇率算出来的对得上——回调核对时比的正是这个值，
			// 不校验的话插件（或路上的中间人）报一个 0.01 就能以整单入账。
			err = recordCharged(ctx, paymentNo, amountStr, gatewayAmount, gatewayCurrency, res)
		}
		if err != nil {
			hlog.CtxErrorf(ctx, "PayOrder: create payment via plugin %s failed order_no=%s: %v", payMethod, current.OrderNo, err)
			s.abortCombinedPay(ctx, current.Id, heldThisTime)
			// 换算失败（网关只收某币种而没录汇率）这类原因要给客户/运营看到原话
			utils.ErrorDetail(ctx, c, code.OrderPayFailed, err.Error())
			c.Abort() // handler 里的 utils.Ok 看到 aborted 不再写第二段响应体
			return resp, code.OrderPayFailed
		}
		if plan != nil && plan.Fresh {
			// 记下这次的码：有效期内同一订单再点回同一张（cr-1210 pay-02）
			mode, qr := res.Presentation()
			s.rememberFreshCode(ctx, paymentNo, mode, qr, res.PayURL)
		}
		resp.PayStatus = "pending"
		resp.PayUrl = res.PayURL
		resp.Instructions = res.Instructions
		resp.Manual = res.Manual
		// 跳转还是画二维码由后端说清楚：微信 Native 的 pay_url 是 weixin:// 码串，跳过去付不了（需求表 #1）
		resp.PayMode, resp.QrContent = res.Presentation()
		resp.PaymentNo = paymentNo
		resp.PayProduct = product
		if res.Product != "" {
			resp.PayProduct = res.Product
		}
		resp.JsapiParams = res.JSAPIParams
	}

	resp.OrderNo = current.OrderNo
	resp.Amount = amountStr
	hlog.CtxInfof(ctx, "PayOrder: order_no=%s tenant_id=%d method=%s payment_no=%s scene=%s product=%s pay_mode=%s",
		current.OrderNo, tenant.Id, payMethod, paymentNo, scene, resp.PayProduct, resp.PayMode)
	return resp, code.OrderSuccess
}

// SettleGatewayPaid 网关说已付的支付单入账，和网关回调同一条链路（payment_service.handleGatewayPaid，
// 由 payment_service 在 init 里填上：它依赖本包，这里不能反过来 import）。返回是否入账成功。
// 没填（只编了本包的测试）时为 nil，查到已付也只报错、不入账。
var SettleGatewayPaid func(ctx context.Context, gateway, paymentNo, gatewayTradeNo, totalAmount string) bool

// settleIfPaidAtGateway 向网关查这张待支付单：网关说已付就当场入账。
// paid = 网关说已付；settled = 当场入账成功；err = 查单失败（状态不清楚）。
func settleIfPaidAtGateway(ctx context.Context, pp plugin.PaymentPlugin, method, paymentNo string) (paid, settled bool, err error) {
	// 插件查不了单（外部插件没声明 query）：它回的「没付」只是「不知道」，按查单失败处理（cr-1210 pay-01）
	if qc, ok := pp.(plugin.QueryCapability); ok && !qc.CanQuery() {
		return false, false, errors.New("这个支付插件不支持查单，查不清这张单在网关那边的状态")
	}
	res, err := pp.Query(ctx, paymentNo)
	if err != nil {
		return false, false, err
	}
	if res == nil || !res.Paid {
		return false, false, nil
	}
	if SettleGatewayPaid == nil {
		return true, false, nil
	}
	return true, SettleGatewayPaid(ctx, method, paymentNo, res.GatewayTradeNo, res.TotalAmount), nil
}

// freshCode 记在支付单 extra 里的一张 Fresh 产品的码。
type freshCode struct {
	paymentNo, qr, payURL, mode string
}

// findFreshCode 本订单在这个渠道、这种产品上还能接着用的码：支付单待支付、金额没变（订单没被改过）、
// 码还没过期（extra.pay_qr_expires_at，按 plugin.FreshCodeTTL 记，和网关那边同时到期）。没有返回 nil。
func (s *OrderService) findFreshCode(ctx context.Context, orderID int64, method, product string) *freshCode {
	var fc freshCode
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT payment_no, extra->>'pay_qr', COALESCE(extra->>'pay_url', ''), COALESCE(extra->>'pay_mode', '')
		FROM payments
		WHERE related_type = 'order' AND related_id = $1
		  AND payment_method = $2 AND status = 0
		  AND amount = (SELECT payable_amount - COALESCE(paid_amount, 0) FROM orders WHERE id = $1)
		  AND extra->>'pay_product' = $3::text
		  AND COALESCE(extra->>'pay_qr', '') <> ''
		  AND (extra->>'pay_qr_expires_at')::timestamptz > NOW()
		ORDER BY id DESC LIMIT 1`, orderID, method, product).Scan(&fc.paymentNo, &fc.qr, &fc.payURL, &fc.mode)
	if err != nil {
		if err != pgx.ErrNoRows {
			hlog.CtxWarnf(ctx, "PayOrder: lookup fresh code failed order_id=%d: %v", orderID, err)
		}
		return nil
	}
	if fc.mode == "" {
		fc.mode = plugin.PayModeQRCode
	}
	return &fc
}

// rememberFreshCode 把这次申请到的码记进支付单 extra（不加列），到期时间 = 现在 + plugin.FreshCodeTTL。
// 在网关下单成功之后才记，记下的到期时间不早于网关那边的，过了它再换新码时旧码在网关那边已经关了。
func (s *OrderService) rememberFreshCode(ctx context.Context, paymentNo, mode, qr, payURL string) {
	if strings.TrimSpace(qr) == "" {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE payments SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object(
		        'pay_qr', $2::text, 'pay_url', $3::text, 'pay_mode', $4::text,
		        'pay_qr_expires_at', NOW() + make_interval(secs => $5::double precision)),
		    updated_at = NOW()
		WHERE payment_no = $1`, paymentNo, qr, payURL, mode, plugin.FreshCodeTTL.Seconds()); err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 记当面付码失败 payment_no=%s: %v（下次点会申请新码）", paymentNo, err)
	}
}

// settlePaidPredecessor 本订单在这个渠道上还开着的待支付单（要被这次新建的单替换、关掉的那些，正常只有上一张），
// 逐张向网关查：有已付的就当场入账，返回它的单号。查单报错（当面付的码还没人扫，支付宝回交易不存在）
// 当作没付，照旧新建。最多查最近 3 张，免得一次付款请求里查个没完。
func (s *OrderService) settlePaidPredecessor(ctx context.Context, pp plugin.PaymentPlugin, orderID int64, method string) (paymentNo string, paid, settled bool) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT payment_no FROM payments
		WHERE related_type = 'order' AND related_id = $1 AND payment_method = $2 AND status = 0
		ORDER BY id DESC LIMIT 3`, orderID, method)
	if err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: 查本单待支付单失败 order_id=%d: %v", orderID, err)
		return "", false, false
	}
	var nos []string
	for rows.Next() {
		var no string
		if rows.Scan(&no) == nil {
			nos = append(nos, no)
		}
	}
	rows.Close()
	for _, no := range nos {
		p, ok, qerr := settleIfPaidAtGateway(ctx, pp, method, no)
		if qerr != nil {
			hlog.CtxInfof(ctx, "PayOrder: 换单前查旧单 %s 没查到（%v），按没付处理", no, qerr)
			continue
		}
		if p {
			if ok {
				hlog.CtxWarnf(ctx, "PayOrder: 换单前查旧单 %s 已付，当场入账，不再新建", no)
			} else {
				hlog.CtxErrorf(ctx, "PayOrder: 换单前查旧单 %s 已付，但当场入账没成功，不再新建", no)
			}
			return no, true, ok
		}
	}
	return "", false, false
}

// balancePayment 一次余额扣款的入参。
//
// 用户自助与管理端后台扣款走同一个 payByBalance，差别只在留痕：
// operatorID 是管理员时落进 asset_transactions / transaction_records 的 operator_id
// （finance-ledger §4：管理端写操作一律记操作人，用户自助留 NULL），
// remark 进 payments.remark。
type balancePayment struct {
	orderID    int64
	tenantID   int64
	amount     string // 本次要扣的本位币金额（组合支付时是差额）
	paymentNo  string
	payMethod  string
	couponID   int64
	discount   string // 券抵扣额，核销时写回 coupons.discount_amount
	operatorID int64  // 管理员后台扣款的操作人；用户自助为 0
	remark     string // 写进 payments.remark；空则不写
}

// payByBalance 在事务里按 priority ASC 顺序逐个扣减资产账户，覆盖订单金额，
// 并在同一事务内锁订单行、复查状态、MarkPaid。整段原子：扣款与订单状态流转
// 要么一起提交、要么一起回滚，杜绝「钱扣了单没付」和并发双扣。
func (s *OrderService) payByBalance(ctx context.Context, p balancePayment) int {
	orderID, tenantID := p.orderID, p.tenantID
	amountStr, paymentNo, payMethod := p.amount, p.paymentNo, p.payMethod
	couponID, discountStr := p.couponID, p.discount
	amount, err := money.ParseStrict(amountStr)
	if err != nil || !amount.IsPositive() {
		return code.InvalidAmount
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return code.OrderPayFailed
	}
	defer tx.Rollback(ctx)

	// 先锁订单行并在事务内复查状态：并发第二笔支付会阻塞到第一笔提交后，
	// 看到 status=1 直接返回 OrderAlreadyPaid，不会重复扣款；过期同理拦下。
	var (
		orderStatus  int16
		orderExpired bool
	)
	if err := tx.QueryRow(ctx,
		`SELECT status, (expires_at IS NOT NULL AND expires_at <= NOW()) AS expired
		 FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&orderStatus, &orderExpired); err != nil {
		if err == pgx.ErrNoRows {
			return code.OrderNotFound
		}
		return code.OrderPayFailed
	}
	if orderStatus == 1 {
		return code.OrderAlreadyPaid
	}
	if orderStatus != 0 {
		return code.OrderInvalidStatus
	}
	if orderExpired {
		return code.OrderExpired
	}

	// 锁定账户行（聚合函数不允许 FOR UPDATE，先锁行后在内存求和预检）
	rows, err := tx.Query(ctx,
		`SELECT id, balance::numeric::text FROM asset_accounts
		 WHERE tenant_id = $1 AND status = 1
		 ORDER BY priority ASC, id ASC FOR UPDATE`, tenantID)
	if err != nil {
		return code.OrderPayFailed
	}
	type acc struct {
		id      int64
		balance decimal.Decimal
	}
	var (
		accs         []acc
		totalBalance = decimal.Zero
	)
	for rows.Next() {
		var (
			a          acc
			balanceStr string
		)
		if err := rows.Scan(&a.id, &balanceStr); err != nil {
			rows.Close()
			return code.OrderPayFailed
		}
		a.balance = money.Parse(balanceStr)
		totalBalance = totalBalance.Add(a.balance)
		accs = append(accs, a)
	}
	rows.Close()

	// 授信额度：只有结算模式为 credit 的代理商才有，其余租户恒为 0。
	// tenants.credit_limit 这个列一直存在但从来没有任何地方执行它，
	// 月结授信就落在它上面——余额可以透支到 -creditLimit。
	creditLimit := creditLimitOf(ctx, tx, tenantID)
	if totalBalance.Add(creditLimit).LessThan(amount) {
		return code.InsufficientBalance
	}

	remaining := amount
	for _, a := range accs {
		if !remaining.IsPositive() {
			break
		}
		take := a.balance
		if take.GreaterThan(remaining) {
			take = remaining
		}
		if !take.IsPositive() {
			continue
		}
		if _, err := tx.Exec(ctx,
			`UPDATE asset_accounts SET balance = balance - $1::numeric, total_consumed = total_consumed + $1::numeric, updated_at = NOW()
			 WHERE id = $2`, money.Format4(take), a.id); err != nil {
			return code.OrderPayFailed
		}
		// 写流水（列名与 entity/asset_transaction 对齐）；operator_id 0 落 NULL = 用户自助
		if _, err := tx.Exec(ctx,
			`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id, created_at)
			 VALUES ($1, 'debit', $2::numeric, $3::numeric, ($3::numeric - $2::numeric), 'order', $4, $5, NULLIF($6::bigint, 0), NOW())`,
			a.id,
			money.Format4(take),
			money.Format4(a.balance),
			orderID,
			"order pay "+paymentNo,
			p.operatorID); err != nil {
			return code.OrderPayFailed
		}
		remaining = remaining.Sub(take)
	}
	if remaining.IsPositive() {
		// 余额不够但授信够：差额挂到现金账户，余额转负即欠款。
		// 只压现金账户不压赠送余额——赠送额度是平台送的，透支它没有意义，
		// 而且月结账单要结的是真金白银那一笔。
		if !creditLimit.IsPositive() {
			// 不应该发生（前面预检过），但安全兜底
			return code.InsufficientBalance
		}
		if ret := overdraftCash(ctx, tx, tenantID, orderID, remaining, paymentNo, p.operatorID); ret != code.OrderSuccess {
			return ret
		}
		remaining = decimal.Zero
	}

	// 创建 payment 记录（balance 支付的 status=success）
	var paymentID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO payments (payment_no, tenant_id, type, amount, currency, foreign_amount, payment_method, payment_gateway, related_type, related_id, status, paid_at, remark, created_at, updated_at)
		 VALUES ($1, $2, 'pay', $3::numeric, $5, $3::numeric, 'balance', 'internal', 'order', $4, 1, NOW(), NULLIF($6::text, ''), NOW(), NOW())
		 ON CONFLICT DO NOTHING RETURNING id`,
		paymentNo, tenantID, amountStr, orderID, currency.Base(), p.remark).Scan(&paymentID); err != nil {
		// 冲突（重复提交，ON CONFLICT 不返回行）或表结构差异时不阻塞主流程（已扣款）
		hlog.CtxWarnf(ctx, "insert payment failed (non-fatal): %v", err)
	}

	// 交易流水：余额支付此前只写了 asset_transactions，
	// 而管理端「交易流水」页读的是 transaction_records，导致这笔收款在该页看不到。
	if err := repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId:    tenantID,
		Type:        repo.TxRecordTypePayment,
		Amount:      money.Normalize(amountStr), // 平台收款为正
		PaymentId:   paymentID,
		RelatedType: repo.TxRelatedOrder,
		RelatedId:   orderID,
		Description: "余额支付订单 " + paymentNo,
		OperatorId:  p.operatorID,
	}); err != nil {
		hlog.CtxErrorf(ctx, "insert transaction_record failed order=%d: %v", orderID, err)
		return code.OrderPayFailed
	}

	// 订单状态流转与扣款同事务：条件更新兜住并发（已被上面的 FOR UPDATE 串行化，
	// 此处 status=0 守卫是二次保险）。RowsAffected != 1 说明订单状态已被并发改动，
	// 回滚整笔扣款。
	tag, err := tx.Exec(ctx,
		`UPDATE orders SET status = 1, paid_at = NOW(), paid_amount = COALESCE(paid_amount, 0) + $2::numeric, payment_method = $3, updated_at = NOW()
		 WHERE id = $1 AND status = 0 AND (expires_at IS NULL OR expires_at > NOW())`,
		orderID, amountStr, payMethod)
	if err != nil {
		return code.OrderPayFailed
	}
	if tag.RowsAffected() != 1 {
		return code.OrderPayFailed
	}

	// 优惠券核销收进同一事务：条件更新 1→2 锁住券行。并发下另一张订单用同一券
	// 会阻塞后失败（RowsAffected!=1），该笔支付整体回滚——杜绝「折扣白送、券未核销」。
	// 注意 coupons 表无 updated_at 列，与 RedeemCoupon 一致不写该列。
	if couponID > 0 {
		// 与 repo.RedeemCoupon 同一条 SQL（含同单幂等分支），不再各写一份。
		ctag, err := tx.Exec(ctx, repo.RedeemCouponSQL, couponID, orderID, discountStr)
		if err != nil {
			return code.OrderPayFailed
		}
		if ctag.RowsAffected() != 1 {
			// 券已被其它订单核销 / 已过期：折扣不再成立，拒绝本次支付
			return code.CouponUsed
		}
	}

	if err := tx.Commit(ctx); err != nil {
		return code.OrderPayFailed
	}
	return code.OrderSuccess
}

// findReusablePayment 找同一订单 + 同一渠道 + 同一支付产品 + 同一付款人上已存在的待支付支付单号（没有则返回空）。
//
// 只认 status=0（待支付）且金额未变的那张：金额对不上说明订单被改过，
// 复用会让回调的金额校验以旧额通过。
//
// 产品与付款人摘要记在 extra.pay_product / extra.pay_payer（需求表 #4，不加列）。
// 分产品之前建的单没有这两个键：legacy 为真（这次挑中的正是升级前唯一会用的那种产品，
// 支付宝电脑网站支付 / 微信 Native）时按「同一种」算，升级前后行为不变；
// 不分产品的渠道 product 为空，同样匹配没记产品的老单。
func (s *OrderService) findReusablePayment(ctx context.Context, orderID int64, method, product, payerKey string, legacy bool) string {
	var paymentNo string
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT payment_no FROM payments
		WHERE related_type = 'order' AND related_id = $1
		  AND payment_method = $2 AND status = 0
		  AND amount = (SELECT payable_amount - COALESCE(paid_amount, 0) FROM orders WHERE id = $1)
		  AND COALESCE(extra->>'pay_product', CASE WHEN $5::bool THEN $3::text ELSE '' END) = $3::text
		  AND COALESCE(extra->>'pay_payer', '') = $4::text
		ORDER BY id DESC LIMIT 1`, orderID, method, product, payerKey, legacy).Scan(&paymentNo)
	if err != nil {
		if err != pgx.ErrNoRows {
			hlog.CtxWarnf(ctx, "PayOrder: lookup pending payment failed order_id=%d: %v", orderID, err)
		}
		return ""
	}
	return paymentNo
}

// closeOtherPendingPayments 关闭本订单上除 keepPaymentNo 之外的全部待支付支付单
// （status 0 待支付 → 3 已关闭）。
//
// 只动 status=0 的行：已支付(1)/已退款(2) 绝不碰。关闭是幂等的，重复调用命中 0 行。
// 关不掉不阻断本次支付——留着的那张单会在回调时被 handleGatewayPaid 的
// status=3 检查拦下并告警，双保险。
func (s *OrderService) closeOtherPendingPayments(ctx context.Context, orderID int64, keepPaymentNo string) {
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE payments
		SET status = $3, remark = COALESCE(NULLIF(remark, ''), '') || '[订单改用其它渠道支付，自动关闭]',
		    updated_at = NOW()
		WHERE related_type = 'order' AND related_id = $1
		  AND payment_no <> $2 AND status = 0`,
		orderID, keepPaymentNo, paymentStatusClosed)
	if err != nil {
		hlog.CtxWarnf(ctx, "PayOrder: close other pending payments failed order_id=%d: %v", orderID, err)
		return
	}
	if tag.RowsAffected() > 0 {
		hlog.CtxInfof(ctx, "PayOrder: order_id=%d 关闭了 %d 张其它渠道的待支付单（保留 %s）",
			orderID, tag.RowsAffected(), keepPaymentNo)
	}
}

// createPayment 创建 pending payment 记录（用于异步网关支付）。
//
// amount 恒为 CNY 记账金额；payCurrency/foreignAmount 是网关实际要扣的那一笔——
// 海外通道扣的是外币，对账时要拿这两个字段跟网关流水逐笔核。
//
// product / payerKey 是分产品渠道这次用的支付产品与付款人摘要（plan.Keys()），记进 extra 供复用比对；空则不记。
func (s *OrderService) createPayment(ctx context.Context, orderID, tenantID int64, amountStr, method, paymentNo, status string, payCurrency, foreignAmount, product, payerKey string) error {
	statusInt := 0 // pending
	if status == "success" {
		statusInt = 1
	}
	payCurrency = currency.Normalize(payCurrency)
	if !money.IsPositive(foreignAmount) {
		foreignAmount = amountStr
	}
	_, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO payments (payment_no, tenant_id, type, amount, currency, foreign_amount, payment_method, payment_gateway, related_type, related_id, status, extra, created_at, updated_at)
		 VALUES ($1, $2, 'pay', $3::numeric, $7, $8::numeric, $4, $4, 'order', $5, $6,
		         CASE WHEN $9::text = '' THEN NULL
		              ELSE jsonb_strip_nulls(jsonb_build_object('pay_product', $9::text, 'pay_payer', NULLIF($10::text, ''))) END,
		         NOW(), NOW())
		 ON CONFLICT DO NOTHING`,
		paymentNo, tenantID, amountStr, method, orderID, statusInt, payCurrency, foreignAmount, product, payerKey)
	return err
}

// overdraftCash 把差额压到现金账户上，使其余额转负（即欠款）。
//
// 走和正常扣款同一套流水（asset_transactions），月结账单据此汇总——
// 授信不另起一套账，否则对账时两套数据一定会对不上。
func overdraftCash(ctx context.Context, tx pgx.Tx, tenantID, orderID int64, amount decimal.Decimal, paymentNo string, operatorID int64) int {
	var (
		accID   int64
		balance string
	)
	// 前面已 FOR UPDATE 锁过该租户全部账户，这里直接取现金账户即可
	if err := tx.QueryRow(ctx, `
		SELECT id, balance::numeric::text FROM asset_accounts
		WHERE tenant_id = $1 AND type = 'cash' AND status = 1
		ORDER BY id LIMIT 1`, tenantID).Scan(&accID, &balance); err != nil {
		hlog.CtxErrorf(ctx, "授信扣款找不到现金账户 tenant=%d: %v", tenantID, err)
		return code.InsufficientBalance
	}
	if _, err := tx.Exec(ctx, `
		UPDATE asset_accounts
		SET balance = balance - $1::numeric, total_consumed = total_consumed + $1::numeric, updated_at = NOW()
		WHERE id = $2`, money.Format4(amount), accID); err != nil {
		return code.OrderPayFailed
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id, created_at)
		VALUES ($1, 'debit', $2::numeric, $3::numeric, ($3::numeric - $2::numeric), 'order', $4, $5, NULLIF($6::bigint, 0), NOW())`,
		accID, money.Format4(amount), money.Format4(money.Parse(balance)), orderID,
		"order pay (credit) "+paymentNo, operatorID); err != nil {
		return code.OrderPayFailed
	}
	return code.OrderSuccess
}

// availableBalance 该租户能用来付款的钱：各资产账户余额之和 + 授信额度。
func (s *OrderService) availableBalance(ctx context.Context, tenantID int64) decimal.Decimal {
	var raw string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(SUM(balance), 0)::text FROM asset_accounts WHERE tenant_id = $1 AND status = 1`, tenantID).Scan(&raw); err != nil {
		return decimal.Zero
	}
	total := money.Parse(raw)
	if tx, err := globals.DB.Pool.Begin(ctx); err == nil {
		total = total.Add(creditLimitOf(ctx, tx, tenantID))
		_ = tx.Rollback(ctx)
	}
	return total
}

// holdBalanceForOrder 组合支付的余额部分：把能用的余额（最多"还差多少"）先扣掉，
// 记进 orders.paid_amount，订单仍是待支付，差额等网关回调。
//
// 返回 (本次扣了多少, 扣完还差多少, code)。"还差多少"在订单行锁内按
// payable_amount - paid_amount 重算，**不采信调用方事务外看到的值**：
// 并发双击时两个请求在外面读到的都是同一个旧差额，第一个扣完余额、第二个
// 什么也扣不到却仍按旧差额建网关单，用户付完回调累加，一张 90 元的订单就收了 150。
//
// 扣掉的钱在取消/超时时原路退回（见 releaseHeldBalance）。流水 description 用
// 固定前缀 "order pay (hold)"，退回时就靠它找回每一笔扣到了哪个账户。
func (s *OrderService) holdBalanceForOrder(ctx context.Context, orderID, tenantID int64, paymentNo string) (string, string, int) {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return "", "", code.OrderPayFailed
	}
	defer tx.Rollback(ctx)

	var (
		orderStatus  int16
		orderExpired bool
		payableStr   string
		paidStr      string
	)
	if err := tx.QueryRow(ctx,
		`SELECT status, (expires_at IS NOT NULL AND expires_at <= NOW()),
		        payable_amount::numeric::text, COALESCE(paid_amount, 0)::numeric::text
		 FROM orders WHERE id = $1 FOR UPDATE`,
		orderID).Scan(&orderStatus, &orderExpired, &payableStr, &paidStr); err != nil {
		return "", "", code.OrderPayFailed
	}
	if orderStatus == 1 {
		return "", "", code.OrderAlreadyPaid
	}
	if orderStatus != 0 {
		return "", "", code.OrderInvalidStatus
	}
	if orderExpired {
		return "", "", code.OrderExpired
	}
	remaining := money.Parse(payableStr).Sub(money.Parse(paidStr))
	if !remaining.IsPositive() {
		return "0.00", "0.00", code.OrderAlreadyPaid
	}
	rows, err := tx.Query(ctx,
		`SELECT id, balance::numeric::text FROM asset_accounts
		 WHERE tenant_id = $1 AND status = 1 AND balance > 0
		 ORDER BY priority ASC, id ASC FOR UPDATE`, tenantID)
	if err != nil {
		return "", "", code.OrderPayFailed
	}
	type acc struct {
		id      int64
		balance decimal.Decimal
	}
	var accs []acc
	for rows.Next() {
		var a acc
		var bs string
		if err := rows.Scan(&a.id, &bs); err != nil {
			rows.Close()
			return "", "", code.OrderPayFailed
		}
		a.balance = money.Parse(bs)
		accs = append(accs, a)
	}
	rows.Close()

	held := decimal.Zero
	left := remaining
	for _, a := range accs {
		if !left.IsPositive() {
			break
		}
		take := a.balance
		if take.GreaterThan(left) {
			take = left
		}
		// 抵扣额按分截断：payments/流水/paid_amount 都是两位小数，账户余额可以有四位，
		// 不截的话 10.1234 全抵扣时支付单记 10.12、账户扣 10.1234，分以下的差额对不上。
		take = take.Truncate(2)
		if !take.IsPositive() {
			continue
		}
		if _, err := tx.Exec(ctx,
			`UPDATE asset_accounts SET balance = balance - $1::numeric, total_consumed = total_consumed + $1::numeric, updated_at = NOW()
			 WHERE id = $2`, money.Format4(take), a.id); err != nil {
			return "", "", code.OrderPayFailed
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, created_at)
			 VALUES ($1, 'debit', $2::numeric, $3::numeric, ($3::numeric - $2::numeric), 'order', $4, $5, NOW())`,
			a.id, money.Format4(take), money.Format4(a.balance), orderID, "order pay (hold) "+paymentNo); err != nil {
			return "", "", code.OrderPayFailed
		}
		held = held.Add(take)
		left = left.Sub(take)
	}
	if !held.IsPositive() {
		// 没扣到钱（余额刚被并发的另一次请求扣光）：差额就是锁内算出的那个，别用旧值
		return "0.00", money.Format(remaining), code.OrderSuccess
	}
	heldStr := money.Format(held)
	var paymentID int64
	if err := tx.QueryRow(ctx,
		`INSERT INTO payments (payment_no, tenant_id, type, amount, currency, foreign_amount, payment_method, payment_gateway, related_type, related_id, status, paid_at, remark, created_at, updated_at)
		 VALUES ($1, $2, 'pay', $3::numeric, $5, $3::numeric, 'balance', 'internal', 'order', $4, 1, NOW(), '组合支付-余额部分', NOW(), NOW())
		 RETURNING id`, paymentNo, tenantID, heldStr, orderID, currency.Base()).Scan(&paymentID); err != nil {
		return "", "", code.OrderPayFailed
	}
	if err := repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId: tenantID, Type: repo.TxRecordTypePayment, Amount: heldStr, PaymentId: paymentID,
		RelatedType: repo.TxRelatedOrder, RelatedId: orderID, Description: "组合支付余额抵扣 " + paymentNo,
	}); err != nil {
		return "", "", code.OrderPayFailed
	}
	if _, err := tx.Exec(ctx,
		`UPDATE orders SET paid_amount = COALESCE(paid_amount, 0) + $2::numeric, updated_at = NOW() WHERE id = $1 AND status = 0`,
		orderID, heldStr); err != nil {
		return "", "", code.OrderPayFailed
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", code.OrderPayFailed
	}
	return heldStr, money.Format(remaining.Sub(held)), code.OrderSuccess
}

// abortCombinedPay 组合支付在扣完余额之后网关建单失败：把本次扣掉的余额退回去，
// 并关掉本单所有待支付的网关单，让用户回到"什么都没发生"的状态再重试。
//
// 只在本请求确实扣了钱（heldThisTime > 0）时执行：本次没扣到钱说明余额早被
// 之前的请求扣走、挂在一张仍有效的待支付单上，那种状态本身是一致的，不动。
// 退回是整单口径（releaseHeldBalance 退的是订单名下全部抵扣），因为 paid_amount
// 是一个累计值，只退一部分会让它和流水对不上；关掉全部待支付单后用户重试时
// holdBalanceForOrder 会在锁内重新扣、重新算差额，结果与首次发起一致。
func (s *OrderService) abortCombinedPay(ctx context.Context, orderID int64, heldThisTime string) {
	if !money.IsPositive(heldThisTime) {
		return
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "abortCombinedPay: begin tx failed order_id=%d: %v", orderID, err)
		return
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	// 加锁顺序与取消/回调一致：先 payments 再 orders 再 asset_accounts
	if err := lockOrderPayments(ctx, tx, orderID); err != nil {
		hlog.CtxErrorf(ctx, "abortCombinedPay: lock payments failed order_id=%d: %v", orderID, err)
		return
	}
	if _, err := tx.Exec(ctx,
		`UPDATE payments SET status = $1, updated_at = NOW()
		 WHERE status = $2 AND related_type = 'order' AND related_id = $3`,
		paymentStatusClosed, paymentStatusPending, orderID); err != nil {
		hlog.CtxErrorf(ctx, "abortCombinedPay: close payments failed order_id=%d: %v", orderID, err)
		return
	}
	if err := releaseHeldBalance(ctx, tx, orderID); err != nil {
		hlog.CtxErrorf(ctx, "abortCombinedPay: release failed order_id=%d: %v", orderID, err)
		return
	}
	if err := tx.Commit(ctx); err != nil {
		hlog.CtxErrorf(ctx, "abortCombinedPay: commit failed order_id=%d: %v", orderID, err)
		return
	}
	hlog.CtxInfof(ctx, "abortCombinedPay: order_id=%d 网关建单失败，本次抵扣 %s 已退回", orderID, heldThisTime)
}

// lockOrderPayments 锁住订单名下全部支付单行。
//
// 取消/超时/组合支付回退这几条路都要先拿这把锁再动 orders：网关回调（handleGatewayPaid）
// 是先 SELECT payments FOR UPDATE 再把钱记进去的，这里先锁同一批行，就能保证
// "回调正在入账"和"订单正在取消"不会交错——要么回调先提交、取消看到成功的
// 支付单而拒绝；要么取消先提交、回调看到已关闭的支付单而拒绝入账并告警。
func lockOrderPayments(ctx context.Context, tx pgx.Tx, orderID int64) error {
	rows, err := tx.Query(ctx,
		`SELECT id FROM payments WHERE related_type = 'order' AND related_id = $1 FOR UPDATE`, orderID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}

// hasSettledGatewayPayment 订单名下是否已有外部渠道收款成功的支付单。
// 余额/内部支付单（payment_gateway='internal'，含组合支付的抵扣部分）不算：那部分钱
// 取消时会原路退回，外部渠道收到的钱退不回去，有它就不能取消。
func hasSettledGatewayPayment(ctx context.Context, tx pgx.Tx, orderID int64) (bool, error) {
	var n int64
	err := tx.QueryRow(ctx,
		`SELECT count(*) FROM payments
		 WHERE related_type = 'order' AND related_id = $1 AND status = 1
		   AND COALESCE(payment_gateway, '') <> 'internal'`, orderID).Scan(&n)
	return n > 0, err
}

// releaseHeldBalance 订单取消/超时时，把组合支付先扣掉的余额原路退回各账户。
// 在调用方的事务里执行；订单状态闸门（0 → 2 只成功一次）保证不会退两遍。
//
// 退多少以 **orders.paid_amount** 为准，而不是把抵扣流水的金额原样加回去：
// 换记账本位币时订单金额（含 paid_amount）和账户余额都按汇率折算过，
// asset_transactions 里的抵扣流水是历史事实、按设计不动——照流水退就会把
// 60 CNY 的抵扣退成 60 USD。paid_amount 就是当时抵扣的总额（如今按新币表达），
// 按各笔流水的占比分摊回各账户，分位差额落在最后一笔上，保证总和精确等于 paid_amount。
func releaseHeldBalance(ctx context.Context, tx pgx.Tx, orderID int64) error {
	var paidStr string
	if err := tx.QueryRow(ctx,
		`SELECT COALESCE(paid_amount, 0)::numeric::text FROM orders WHERE id = $1 FOR UPDATE`, orderID).Scan(&paidStr); err != nil {
		return err
	}
	rows, err := tx.Query(ctx,
		`SELECT account_id, amount::text, description FROM asset_transactions
		 WHERE related_type = 'order' AND related_id = $1 AND type = 'debit' AND description LIKE 'order pay (hold)%'
		 ORDER BY id`, orderID)
	if err != nil {
		return err
	}
	type held struct {
		accountID int64
		amount    decimal.Decimal
		desc      string
	}
	var holds []held
	for rows.Next() {
		var h held
		var amt string
		if err := rows.Scan(&h.accountID, &amt, &h.desc); err != nil {
			rows.Close()
			return err
		}
		h.amount = money.Parse(amt)
		holds = append(holds, h)
	}
	rows.Close()
	if len(holds) == 0 {
		return nil
	}
	total := money.Parse(paidStr)
	if !total.IsPositive() {
		// 有抵扣流水但订单上已经没有已付金额：说明这批抵扣已经退过（或被人工处置过），
		// 再退就是重复退款。记日志不动账。
		hlog.CtxWarnf(ctx, "releaseHeldBalance: order_id=%d 有 %d 笔抵扣流水但 paid_amount=%s，跳过退回", orderID, len(holds), paidStr)
		return nil
	}
	holdSum := decimal.Zero
	for _, h := range holds {
		holdSum = holdSum.Add(h.amount)
	}
	if !holdSum.IsPositive() {
		return nil
	}
	var tenantID int64
	refunded := decimal.Zero
	for i, h := range holds {
		share := total.Mul(h.amount).Div(holdSum).Truncate(4)
		if i == len(holds)-1 {
			share = total.Sub(refunded) // 最后一笔吃掉分摊误差，总额精确等于 paid_amount
		}
		if !share.IsPositive() {
			continue
		}
		shareStr := money.Format4(share)
		var before string
		if err := tx.QueryRow(ctx, `SELECT tenant_id, balance::numeric::text FROM asset_accounts WHERE id = $1 FOR UPDATE`, h.accountID).Scan(&tenantID, &before); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`UPDATE asset_accounts SET balance = balance + $1::numeric, total_consumed = GREATEST(total_consumed - $1::numeric, 0), updated_at = NOW() WHERE id = $2`,
			shareStr, h.accountID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, created_at)
			 VALUES ($1, 'credit', $2::numeric, $3::numeric, ($3::numeric + $2::numeric), 'order', $4, $5, NOW())`,
			h.accountID, shareStr, before, orderID, "order cancel refund "+strings.TrimPrefix(h.desc, "order pay (hold) ")); err != nil {
			return err
		}
		refunded = refunded.Add(share)
	}
	// 余额部分的支付单标成已退款，流水记一笔退款
	if _, err := tx.Exec(ctx,
		`UPDATE payments SET status = 4, remark = COALESCE(remark, '') || '[订单取消，余额已退回]', updated_at = NOW()
		 WHERE related_type = 'order' AND related_id = $1 AND payment_method = 'balance' AND status = 1 AND remark LIKE '组合支付%'`, orderID); err != nil {
		return err
	}
	if err := repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId: tenantID, Type: repo.TxRecordTypeRefund, Amount: money.Format(refunded.Neg()),
		RelatedType: repo.TxRelatedOrder, RelatedId: orderID, Description: "订单取消退回余额抵扣",
	}); err != nil {
		return err
	}
	// 只减去实退的部分，而不是无条件清零：paid_amount 是累计值，将来若出现
	// "部分网关已收 + 部分抵扣"的组合，清零会把已收的那部分账也抹掉。
	if _, err := tx.Exec(ctx,
		`UPDATE orders SET paid_amount = GREATEST(COALESCE(paid_amount, 0) - $2::numeric, 0), updated_at = NOW() WHERE id = $1`,
		orderID, money.Format(refunded)); err != nil {
		return err
	}
	hlog.CtxInfof(ctx, "releaseHeldBalance: order_id=%d 退回余额抵扣 %s", orderID, money.Format(refunded))
	return nil
}

// recordCharged 网关插件换算过币种时，把实收金额/币种写回支付单，回调核对用。
//
// baseAmount 是本位币记账额，gatewayAmount/gatewayCurrency 是我们按订单锁定汇率算出的
// 结算额。插件回报的 charged 必须与之对得上（同币种时相等；换过币种时按当前汇率折算，
// 允许 currency.ChargedTolerance 的汇率浮动），否则拒绝——回调核对比的就是这个值，
// 不校验等于把"这单该收多少"交给插件来定。
func recordCharged(ctx context.Context, paymentNo, baseAmount, gatewayAmount, gatewayCurrency string, res *plugin.PaymentResult) error {
	if res == nil || res.ChargedAmount == "" || res.ChargedCurrency == "" {
		return nil
	}
	cur, charged, err := currency.VerifyCharged(ctx, globals.DB.Pool, res.ChargedAmount, res.ChargedCurrency, baseAmount, gatewayAmount, gatewayCurrency)
	if err != nil {
		return err
	}
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE payments SET currency = $2, foreign_amount = $3::numeric, updated_at = NOW()
		WHERE payment_no = $1 AND status = 0`, paymentNo, cur, charged); err != nil {
		return fmt.Errorf("记录网关实收金额失败: %w", err)
	}
	return nil
}

// afterOrderPaid 订单付清之后的联动：发 order.paid 事件（MQ 不可用时内联开通）、
// 客户通知、会员消费累计、推广返佣。余额付清与 0 元单共用；网关回调那条路在
// complete_gateway_payment.go 里有一份同样口径的实现。
func (s *OrderService) afterOrderPaid(ctx context.Context, current *entity.Order, payMethod string) {
	current.PaidAmount = current.PayableAmount
	// 发布 order.paid 事件触发资源开通 (architecture.md §5.1)。
	// 未投递到 MQ（关闭或发布失败）时无订阅者消费，同步内联开通兜底。
	delivered := publishOrderEvent(ctx, mq.SubjectOrderPaid, current, payMethod)
	// 客户通知：支付成功（站内信 + 已配置的邮件/短信模板）
	notify_service.NotifyOrderPaid(ctx, current, payMethod)
	// 会员消费累计 + 自动升级；推广返佣：被推荐人订单记佣（待结算）。商业版功能，见 commercial_pro.go
	accrueAfterPaid(ctx, current.TenantId, current.Id, string(current.PayableAmount))
	if !delivered {
		if err := service_instance_service.ProvisionFromOrder(ctx, current.Id); err != nil {
			// 已完成扣款与订单状态流转，开通失败不回滚支付，只告警待人工/重试处理
			hlog.CtxErrorf(ctx, "PayOrder: inline provision failed order_id=%d: %v", current.Id, err)
		}
	}
}

// completeZeroPayableOrder 应付 0 元的订单（全免券、免费商品）：没有渠道会为 0 元建单，
// 在这里直接核销券 + 置已支付（同事务，与网关回调路径共用 markPaidWithCoupon）并开通。
func (s *OrderService) completeZeroPayableOrder(ctx context.Context, current *entity.Order, resp *order.PayOrderResp) (*order.PayOrderResp, int) {
	const method = "free"
	alreadyPaid, err := markPaidWithCoupon(ctx, current.Id, int64(current.CouponId), string(current.DiscountAmount), method, "0.00")
	if err != nil {
		hlog.CtxErrorf(ctx, "PayOrder: 0 元订单置已支付失败 order_id=%d: %v", current.Id, err)
		return resp, code.OrderPayFailed
	}
	if !alreadyPaid {
		s.afterOrderPaid(ctx, current, method)
	}
	resp.PayStatus = "paid"
	resp.PayMode = plugin.PayModePaid
	resp.OrderNo = current.OrderNo
	resp.Amount = "0.00"
	hlog.CtxInfof(ctx, "PayOrder: order_no=%s 应付 0 元，直接置已支付", current.OrderNo)
	return resp, code.OrderSuccess
}
