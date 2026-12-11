package plugin

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"regexp"
	"strings"
	"time"
)

// 一个支付渠道下往往有好几种「支付产品」，商户各自签约、各自开通：
//
//	支付宝：电脑网站支付（page.pay）/ 手机网站支付（wap.pay）/ 当面付（precreate 扫码）/ 支付宝内 JSAPI
//	微信：  Native（扫码）/ H5（手机浏览器拉起微信）/ JSAPI（微信里打开的网页）
//
// 很多站长只签得下其中一两种（需求表 #4：签不下电脑网站支付，只有当面付；微信只开了公众号 JSAPI），
// 所以后台按渠道勾选「已签约的产品」，前台按设备场景在勾选的产品里挑最合适的，挑不到退回扫码。
// 本文件是与具体渠道无关的那一半：设备场景、按场景挑产品、建单前的「计划」接口。

// 设备场景（充值 / 订单支付请求里的 scene 字段）。前端判断后带上；没带或不认识时后端按 User-Agent 兜底。
const (
	ScenePC     = "pc"     // 电脑浏览器
	SceneMobile = "mobile" // 手机浏览器（不在微信、支付宝里）
	SceneWechat = "wechat" // 微信内置浏览器（含微信电脑版里打开的网页）
	SceneAlipay = "alipay" // 支付宝 App 里打开的网页
)

var (
	// 与前端 utils/device.ts 的 isMobileDevice 同一个口径
	mobileUA = regexp.MustCompile(`(?i)Android|iPhone|iPad|iPod|HarmonyOS|OpenHarmony|Mobile`)
	wechatUA = regexp.MustCompile(`(?i)MicroMessenger`)
	// 企业微信的 UA 也带 MicroMessenger，但公众号 JSAPI 在企业微信里调不起来，按普通浏览器算
	wxworkUA = regexp.MustCompile(`(?i)wxwork`)
	alipayUA = regexp.MustCompile(`(?i)AlipayClient`)
)

// SceneFromUA 按 User-Agent 推设备场景（前端没带 scene 时的兜底）。
func SceneFromUA(ua string) string {
	switch {
	case alipayUA.MatchString(ua):
		return SceneAlipay
	case wechatUA.MatchString(ua) && !wxworkUA.MatchString(ua):
		return SceneWechat
	case mobileUA.MatchString(ua):
		return SceneMobile
	}
	return ScenePC
}

// ResolveScene 前端带来的 scene 认得就用它，否则按 User-Agent 推。
//
// 以前端为准：iPadOS 的 Safari 把自己报成 Mac，只有前端能靠触摸点数认出来；
// 后端兜底只为没升级的老前端和直接调接口的客户端。
func ResolveScene(scene, ua string) string {
	switch s := strings.ToLower(strings.TrimSpace(scene)); s {
	case ScenePC, SceneMobile, SceneWechat, SceneAlipay:
		return s
	}
	return SceneFromUA(ua)
}

// PickProduct 在已勾选的产品里按场景的优先顺序挑第一个。
// prefs 只列这个场景下**能用**的产品（扫码类排在最后，就是「挑不到退回扫码」）；
// 一个都没勾返回空串，由插件给出说人话的错误。
func PickProduct(prefs []string, enabled map[string]bool) string {
	for _, p := range prefs {
		if enabled[p] {
			return p
		}
	}
	return ""
}

// SwitchOn 解析插件配置里的开关值。后台表单的开关存 "1"/"0"（见控制台插件配置弹窗），
// 手填或老数据可能是 true/false/on/yes；键不存在时用 def（字段的 Default）。
func SwitchOn(cfg map[string]string, key string, def bool) bool {
	v, ok := cfg[key]
	if !ok {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "on", "yes", "y":
		return true
	}
	return false
}

// PaymentPlanner 一个渠道下有多种支付产品的插件实现（支付宝、微信）。
//
// 调用方在**建支付单之前**先问一次「这次用哪种」，原因有两个：
//   - 待支付单能不能复用要看产品：同一个商户单号换一种产品再下单，网关会拒
//     （微信同单号换交易类型、换付款人报订单号重复；支付宝当面付已建交易后再走网页支付对不上）；
//   - JSAPI 要先做网页授权拿付款人标识（微信 openid / 支付宝 user_id），跳去授权这一步不该建支付单。
//
// 没实现本接口的插件（易支付、USDT、外部插件……）照老样子直接 CreatePayment。
type PaymentPlanner interface {
	PlanPayment(ctx context.Context, req PaymentRequest) (*PaymentPlan, error)
}

// PaymentPlan 建单前的计划。调用方原样放进 PaymentRequest.Plan 交给 CreatePayment。
type PaymentPlan struct {
	// Product 选中的产品（插件内的产品键，如 page / wap / precreate / native / h5 / jsapi），
	// 写进 payments.extra.pay_product，复用待支付单时按它比对。
	Product string
	// Payer 付款人标识（JSAPI 的 openid / 支付宝 user_id；微信 H5 是付款人 IP）。
	// 这类产品的预支付单绑着付款人，换了人不能复用同一张单。其它产品为空。
	Payer string
	// AuthURL 非空 = 还要先让用户去做网页授权：前端整页跳过去，授权完回到 PageURL，
	// 带着回跳参数里的 code 再调一次付款接口（OAuthCode）。这一步不建支付单。
	AuthURL string
	// Legacy 这个产品是不是「分产品之前」插件唯一会用的那种（支付宝电脑网站支付、微信 Native）。
	// 升级前建的待支付单没记产品，按它算，升级后照样能复用。
	Legacy bool
	// OpenInBrowser 非空 = 这个场景打不开挑中的产品（微信里拦支付宝页面），要换到系统浏览器付：
	// 调用方不建支付单，回 pay_mode=open_in_browser，把这段给客户看的提示放进 instructions。
	// 插件只在请求带了 PageURL（新前端，认得这个 pay_mode）时才标。
	OpenInBrowser string
	// Fresh 这种产品同一个商户单号不能重复下单（不能拿待支付单的单号再申请一次）。
	// 支付宝当面付 / 订单码：官方错误码说明「同样的订单号不能重复多次申请二维码」，码被扫过一次交易就建了。
	// 订单服务把这次的码记进支付单的 extra，FreshCodeTTL 之内同一订单再点直接回同一张码；过期或已关才新建。
	Fresh bool
}

// FreshCodeTTL Fresh 产品一张码的有效期（cr-1210 pay-02）。插件下单时要让网关在这之后关掉这张码
// （支付宝 timeout_express），订单服务在这之内同一订单再点就回同一张码、不申请新码也不关旧码——
// 两边对齐，才不会出现「本地已经换了新码，旧码在网关那边还能付」。
const FreshCodeTTL = 2 * time.Hour

// ErrPayAuthExpired 网页授权回来带的 code 换不到付款人标识：code 无效、已经用过、过期（微信 5 分钟），
// 或者一时连不上微信。客户重新点一次付款就会重新授权，所以调用方回单独的业务码（code.PaymentAuthExpired），
// 前端据此提示「授权已失效，请重新点击支付」，不用去认错误文字。
//
// 站长配置错了（AppSecret / AppID 不对）不算：重新授权也换不到，客户点多少次都一样，按普通下单失败报原话。
var ErrPayAuthExpired = errors.New("网页授权已失效")

// PayOAuthState 网页授权回跳时带回来的 state。前端看到地址栏里 state=这个值、又有 code / auth_code，
// 就知道是付款授权回来的，接着发起付款。
const PayOAuthState = "smartpay"

// PlanFor 插件支持分产品就出计划，不支持返回 nil。
func PlanFor(ctx context.Context, p PaymentPlugin, req PaymentRequest) (*PaymentPlan, error) {
	if pl, ok := p.(PaymentPlanner); ok {
		return pl.PlanPayment(ctx, req)
	}
	return nil, nil
}

// ProductLister 由分产品的插件实现：给结账页列支付方式时，说清楚这个设备上会用哪种产品。
// product 为空表示这个设备上没有能用的产品（例如微信只勾了 JSAPI，电脑浏览器里用不了），hint 是给客户看的原因。
type ProductLister interface {
	ProductFor(scene string) (product, hint string)
}

// Keys 计划落进 payments.extra 的两个键：产品，和付款人的摘要。
// 付款人只存摘要（sha256 前 16 位十六进制）：复用待支付单只需要比「是不是同一个人」，
// 不必把 openid / IP 原文存进支付单。nil 计划返回空串。
func (p *PaymentPlan) Keys() (product, payerKey string) {
	if p == nil {
		return "", ""
	}
	product = strings.TrimSpace(p.Product)
	if payer := strings.TrimSpace(p.Payer); payer != "" {
		sum := sha256.Sum256([]byte(payer))
		payerKey = hex.EncodeToString(sum[:8])
	}
	return product, payerKey
}
