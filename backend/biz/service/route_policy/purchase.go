package route_policy

import (
	"context"
	"fmt"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Viewer 看线路 / 买线路的是谁。
type Viewer struct {
	TenantID int64
	LoggedIn bool
}

// Visible 可见范围是否允许这个客户（访客只看得到「不限」）。
//
// 「仅会员」= 本站直接注册的客户 = 不是已审核的代理商。开放供货 API 与 V10 兼容层都要求代理商身份，
// 所以接口下游天然被排除；客户用自己的控制台访问密钥（ck_）下单算本人。
// 本构建没有对应功能（社区版没有会员、代理商）时，库里留着的 1 / 2 一律按「谁都看不到」处理。
func Visible(ctx context.Context, r *Info, v Viewer) bool {
	switch r.Visibility {
	case entity.RouteVisibleAll:
		return true
	case entity.RouteVisibleMember:
		return edition.RouteHas(edition.RouteVisibilityMember) && v.LoggedIn && v.TenantID > 0 &&
			!isApprovedReseller(ctx, v.TenantID)
	case entity.RouteVisibleReseller:
		return edition.RouteHas(edition.RouteVisibilityAgent) && v.LoggedIn && v.TenantID > 0 &&
			isApprovedReseller(ctx, v.TenantID)
	}
	return false
}

// ZoneOnSale 线路所在的可用区（和地域）能不能新购：资源域状态都是「可用」、可用区没标「售罄」。
// 可用区「隐藏」只影响选购页列不列出，和线路的「前台显示」一样不拦下单。
func ZoneOnSale(r *Info) bool {
	return r.ZoneStatus == 1 && r.RegionStatus == 1 && r.ZoneStorefront != entity.ZoneStorefrontSoldOut
}

// Purchasable 选购页上这条线路能不能点：启用、开着新购、可用区在售。
func Purchasable(r *Info) bool {
	return r.Status == entity.RouteStatusEnabled && r.AllowNew && ZoneOnSale(r)
}

// PurchaseInput 一件新购商品的线路判定输入。
type PurchaseInput struct {
	ProductID int64
	RouteID   int64
	// DomainID 客户传来的可用区；带线路时由线路推出，传了而对不上就拒
	DomainID int64
	// Specs 客户提交的规格（会被就地注入线路的上游参数）
	Specs  map[string]any
	Viewer Viewer
	// Admin 管理员代客下单：新购开关、停用、可见范围、可用区售罄不拦，改成 Notices
	Admin bool
}

// PurchaseResult 判定结果。Route 为 nil 表示商品没勾线路（老模式，什么都不做）。
type PurchaseResult struct {
	Route *Info
	// ZoneID 订单项 _domain_id 要写的可用区（= 线路所在可用区）
	ZoneID int64
	// Injected 注入到规格里的键（日志用）
	Injected map[string]string
	// Notices 代客下单时被越过的限制（客户自己下单会被拦下的那几条）
	Notices []string
	// Inferred 请求没带 route_id，是按规格里的上游线路推出来的
	Inferred bool
}

// Fail 判定失败：错误码 + 可选的原因（接在文案后）。
type Fail struct {
	Code   int
	Detail string
}

func (f *Fail) Error() string { return fmt.Sprintf("route: code=%d %s", f.Code, f.Detail) }

// ResolvePurchase 新购（直接购买、购物车结算、开放 API、V10 兼容层、代客下单）的线路判定，
// **直接购买和购物车只有这一个判定入口**。商品没勾线路时：请求带了 route_id 拒，否则返回 Route=nil 走老路径。
//
// 顺序：线路属于这个商品（没带就按规格推）→ 可见范围 → 启用 → 新购 → 可用区在售 →
// 可售范围仍满足一期限制（可用区 / 商品换了接入点会让它失效）→ 客户传的可用区和线路一致 → 注入规格。
//
// 可见范围排在停用、新购前面：客户看不到的线路（带 route_id 的、按规格推出来的都一样）一律按「不在这个商品的可售范围」
// 回 73131，和请求一条别的商品的线路一样，不再往下判——否则能借 73131 / 73132 / 73133 / 73134 的差别看出
// 这个商品勾了哪些看不到的线路、它们停没停用。代客下单不受可见范围限制，照旧记进 Notices。
func ResolvePurchase(ctx context.Context, in PurchaseInput) (*PurchaseResult, *Fail) {
	res, f := resolvePurchase(ctx, in)
	if f == nil && res.Route != nil && len(res.Injected) > 0 {
		hlog.CtxInfof(ctx, "route_policy: 商品 %d 线路 %d 注入规格 %v", in.ProductID, res.Route.ID, res.Injected)
	}
	return res, f
}

// resolvePurchase ResolvePurchase 的判定本身（不记注入日志：价格试算每改一次配置就调一次，不往日志里刷）。
func resolvePurchase(ctx context.Context, in PurchaseInput) (*PurchaseResult, *Fail) {
	if !edition.RouteHas(edition.RouteProductScope) {
		return &PurchaseResult{}, nil
	}
	routes, err := ProductRoutes(ctx, in.ProductID)
	if err != nil {
		hlog.CtxErrorf(ctx, "route_policy: 读商品 %d 的可售线路失败，拒单: %v", in.ProductID, err)
		return nil, &Fail{Code: code.RouteScopeBroken}
	}
	if len(routes) == 0 {
		if in.RouteID > 0 {
			return nil, &Fail{Code: code.RouteNotForProduct}
		}
		return &PurchaseResult{}, nil
	}
	pc, err := LoadProductChannel(ctx, in.ProductID)
	if err != nil || pc == nil {
		hlog.CtxErrorf(ctx, "route_policy: 读商品 %d 的开通渠道失败，拒单: %v", in.ProductID, err)
		return nil, &Fail{Code: code.RouteScopeBroken}
	}
	res := &PurchaseResult{}
	var r *Info
	if in.RouteID > 0 {
		for _, x := range routes {
			if x.ID == in.RouteID {
				r = x
				break
			}
		}
		if r == nil {
			return nil, &Fail{Code: code.RouteNotForProduct}
		}
	} else {
		r = inferRoute(pc, routes, in.Specs)
		if r == nil {
			return nil, &Fail{Code: code.RouteRequired}
		}
		res.Inferred = true
	}

	visible := Visible(ctx, r, in.Viewer)
	if !visible && !in.Admin {
		return nil, &Fail{Code: code.RouteNotForProduct}
	}
	// 客户自己下单被拦的几条；代客下单改成提示
	block := func(c int, notice string) *Fail {
		if in.Admin {
			res.Notices = append(res.Notices, notice)
			return nil
		}
		return &Fail{Code: c}
	}
	if r.Status != entity.RouteStatusEnabled {
		if f := block(code.RouteUnavailable, fmt.Sprintf("线路「%s」已停用", r.Name)); f != nil {
			return nil, f
		}
	}
	if !r.AllowNew {
		if f := block(code.RouteNewDisabled, fmt.Sprintf("线路「%s」已停止新购", r.Name)); f != nil {
			return nil, f
		}
	}
	if !visible { // 只有代客下单走得到这里
		res.Notices = append(res.Notices, fmt.Sprintf("线路「%s」的可见范围不包括这个客户", r.Name))
	}
	if !ZoneOnSale(r) {
		if f := block(code.RouteZoneUnavailable, fmt.Sprintf("线路「%s」所在的可用区「%s」暂不能购买（维护、下线或售罄）", r.Name, r.ZoneName)); f != nil {
			return nil, f
		}
	}
	// 可售范围仍要满足一期限制：可用区 / 商品换了接入点以后，这条线路可能已经和开通位置对不上
	scope := CheckScope(pc, routes)
	for _, c := range scope.Checks {
		if c.RouteID == r.ID && !c.OK {
			hlog.CtxWarnf(ctx, "route_policy: 商品 %d 的线路 %d「%s」已不满足开通位置限制，拒单：%s",
				in.ProductID, r.ID, r.Name, c.Reason)
			return nil, &Fail{Code: code.RouteScopeBroken}
		}
	}
	if in.DomainID > 0 && in.DomainID != r.ZoneID {
		return nil, &Fail{Code: code.RouteDomainMismatch}
	}
	res.Route = r
	res.ZoneID = r.ZoneID
	res.Injected = Inject(pc, r, in.Specs)
	return res, nil
}

// injectableKeys 线路的上游参数里，商品有同名规格的键（下单时写进规格，经 spec_map 转给上游）。
func injectableKeys(pc *ProductChannel, r *Info) []string {
	var out []string
	for _, k := range sortedKeys(r.UpstreamParams) {
		if strings.TrimSpace(r.UpstreamParams[k]) != "" && pc.HasSpec(k) {
			out = append(out, k)
		}
	}
	return out
}

// Inject 把线路的上游参数写进同名规格（覆盖客户传的值）。specs 为 nil 时什么也不做。
func Inject(pc *ProductChannel, r *Info, specs map[string]any) map[string]string {
	keys := injectableKeys(pc, r)
	if len(keys) == 0 || specs == nil {
		return nil
	}
	out := map[string]string{}
	for _, k := range keys {
		specs[k] = r.UpstreamParams[k]
		out[k] = r.UpstreamParams[k]
	}
	return out
}

// InjectedKeys 这条线路会注入哪些规格（升级时这些键不许改）。
func InjectedKeys(pc *ProductChannel, r *Info) []string { return injectableKeys(pc, r) }

// StripInjected 从规格里去掉某条线路注入的键（就地改）。购物车换线路时用：车行上存着原来那条线路注入的值
// （不是客户选的），换到新线路前先去掉，免得新线路不注入的键上留着旧线路的值。线路读不到就什么都不做。
func StripInjected(ctx context.Context, productID, routeID int64, specs map[string]any) {
	if routeID <= 0 || len(specs) == 0 {
		return
	}
	r, err := Load(ctx, routeID)
	if err != nil || r == nil {
		return
	}
	pc, err := LoadProductChannel(ctx, productID)
	if err != nil || pc == nil {
		return
	}
	for _, k := range injectableKeys(pc, r) {
		delete(specs, k)
	}
}

// inferRoute 请求没带 route_id：按规格里线路注入键的值唯一匹配一条线路（V10 兼容层下游、没升级的前端）。
func inferRoute(pc *ProductChannel, routes []*Info, specs map[string]any) *Info {
	if len(specs) == 0 {
		return nil
	}
	var hit *Info
	for _, r := range routes {
		keys := injectableKeys(pc, r)
		if len(keys) == 0 {
			continue
		}
		match := true
		for _, k := range keys {
			if strings.TrimSpace(fmt.Sprint(specs[k])) != r.UpstreamParams[k] {
				match = false
				break
			}
		}
		if match {
			if hit != nil {
				return nil // 多条都对得上：说不清是哪条，要求客户明确选
			}
			hit = r
		}
	}
	return hit
}

// PricingInject 计价接口带了 route_id：按调用方身份 v 走和客户自己下单同一个线路判定（ResolvePurchase，不带可用区）。
// 线路不属于这个商品、客户看不到（都回 73131，分不出是哪一种）、停用（73132）、停止新购（73133）、
// 可用区暂不能买（73135）、可售范围和开通位置对不上（73137）都返回错误码、不给算价；
// 通过的把线路的上游参数注入规格（只影响按线路拆开的规格档，不改定价）。没带 route_id 时什么都不做。
//
// 计价接口访客可调（开放接口也是它）：只注入不判可见范围的话，带「仅代理商」线路的 route_id 也能算出价，
// 还能借「成功」和 73131 的差别枚举这个商品勾了哪些线路。
func PricingInject(ctx context.Context, productID, routeID int64, specs map[string]any, v Viewer) int {
	if routeID <= 0 {
		return code.Success
	}
	if _, f := resolvePurchase(ctx, PurchaseInput{ProductID: productID, RouteID: routeID, Specs: specs, Viewer: v}); f != nil {
		return f.Code
	}
	return code.Success
}
