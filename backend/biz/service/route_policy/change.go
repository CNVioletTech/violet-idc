package route_policy

// 变配（升级 / 降级）时的线路判定。升级下单、降级下单、升级试算共用这一个入口。
//
// 已归线路的实例：
//   - 线路关了「升级」：客户的升级、升级试算拦（降级不拦）；
//   - 由线路决定的规格（魔方 V10 的 line_id、data_center_id）不许改：换线路等于重新开一台，这一期不做。
//     「不许改」= 请求里的值必须等于实例现有的值（实例没有这个键时才和线路的上游参数比）。
//
// 没归线路的实例（勾线路之前买的老实例，还没跑「归线路」小工具、或者小工具对不上被跳过的）：
//   - 商品没勾线路、或请求没有改「某条已勾线路会注入的键」：照旧放行，与改造前一致；
//   - 改了这些键：等于经变配换到另一条线路上。按新值推出目标线路，再按新购的口径判定
//     （可见范围、停用、新购开关、可用区在售、可售范围仍满足限制），升级另查目标线路的「升级」开关；
//     推不出唯一一条线路也拒。否则「仅代理商」「停止新购」「停止升级」都能经老实例变配绕过去。
//     目标线路客户看不到时和新购一样回 73131、不带线路名。

import (
	"context"
	"fmt"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ChangeInput 一次变配的线路判定输入。
type ChangeInput struct {
	InstanceID int64
	ProductID  int64
	TenantID   int64
	// Current 实例现有的规格；Want 这次请求提交的规格（可以只带改动的键，也可以是整份）
	Current map[string]any
	Want    map[string]any
	// Upgrade 升级 / 升级试算为 true（另查「升级」开关）；降级为 false
	Upgrade bool
}

// specStr 规格值转成比较用的字符串（nil = 空串；数字 58 与字符串 "58" 相同）。
func specStr(v any) string {
	if v == nil {
		return ""
	}
	return strings.TrimSpace(fmt.Sprint(v))
}

// ChangeGate 变配前的线路检查。通过返回 nil；不通过返回错误码和原因（原因接在文案后）。
func ChangeGate(ctx context.Context, in ChangeInput) *Fail {
	r := InstanceRoute(ctx, in.InstanceID)
	if r == nil {
		return unassignedChangeGate(ctx, in)
	}
	if in.Upgrade {
		if b := UpgradeBlocked(ctx, in.InstanceID); b != nil {
			hlog.CtxInfof(ctx, "upgrade rejected: si=%d 所在线路 %d「%s」已停止升级", in.InstanceID, b.ID, b.Name)
			return &Fail{Code: code.RouteUpgradeDisabled, Detail: "线路「" + b.Name + "」"}
		}
	}
	if in.Want == nil {
		return nil
	}
	pc, err := LoadInstanceProductChannel(ctx, in.ProductID)
	if err != nil || pc == nil {
		return nil
	}
	for _, k := range InjectedKeys(pc, r) {
		v, ok := in.Want[k]
		if !ok {
			continue
		}
		// 和**实例现有的值**比，不是和线路现在的上游参数比：管理员事后改了线路的上游参数（58 → 59）时，
		// 实例跑的还是 58——前端把整份规格带回来要能过，客户也不能借机把实例改到线路的新值上。
		// 实例规格里没有这个键（老数据）才退回到和线路比。
		ref := specStr(in.Current[k])
		if ref == "" {
			ref = r.UpstreamParams[k]
		}
		if specStr(v) != ref {
			return &Fail{Code: code.RouteKeyChangeNotAllowed, Detail: fmt.Sprintf("「%s」由线路「%s」决定", k, r.Name)}
		}
	}
	return nil
}

// unassignedChangeGate 没归线路的实例：改了「某条已勾线路会注入的键」就按换线路处理。
func unassignedChangeGate(ctx context.Context, in ChangeInput) *Fail {
	if len(in.Want) == 0 || !edition.RouteHas(edition.RouteProductScope) {
		return nil
	}
	routes, err := ProductRoutes(ctx, in.ProductID)
	if err != nil {
		hlog.CtxErrorf(ctx, "route_policy: 读商品 %d 的可售线路失败，变配拒绝: %v", in.ProductID, err)
		return &Fail{Code: code.RouteScopeBroken}
	}
	if len(routes) == 0 {
		return nil // 商品没勾线路：老模式
	}
	pc, err := LoadInstanceProductChannel(ctx, in.ProductID)
	if err != nil || pc == nil {
		hlog.CtxErrorf(ctx, "route_policy: 读商品 %d 的开通渠道失败，变配拒绝: %v", in.ProductID, err)
		return &Fail{Code: code.RouteScopeBroken}
	}
	// 商品勾的线路会注入的键里，这次请求改了哪些
	seen := map[string]bool{}
	var changed []string
	for _, x := range routes {
		for _, k := range injectableKeys(pc, x) {
			if seen[k] {
				continue
			}
			seen[k] = true
			if v, ok := in.Want[k]; ok && specStr(v) != specStr(in.Current[k]) {
				changed = append(changed, k)
			}
		}
	}
	if len(changed) == 0 {
		return nil // 没碰由线路决定的规格：照旧放行
	}
	merged := make(map[string]any, len(in.Current)+len(in.Want))
	for k, v := range in.Current {
		merged[k] = v
	}
	for k, v := range in.Want {
		merged[k] = v
	}
	target := inferRoute(pc, routes, merged)
	if target == nil {
		hlog.CtxInfof(ctx, "change rejected: si=%d 没归线路，改了由线路决定的规格 %v，按新值对应不到唯一一条线路", in.InstanceID, changed)
		return &Fail{Code: code.RouteKeyChangeNotAllowed,
			Detail: fmt.Sprintf("「%s」由线路决定，新的值对应不到这个商品的唯一一条线路", strings.Join(changed, "、"))}
	}
	// 可见范围先判（和新购 ResolvePurchase 同一个顺序）：客户看不到的线路按「不在这个商品的可售范围」回 73131，
	// 不带线路名，也不再往下判停用、新购——否则线路名和它停没停用都会经升级试算漏给本来看不到它的客户。
	if !Visible(ctx, target, Viewer{TenantID: in.TenantID, LoggedIn: in.TenantID > 0}) {
		hlog.CtxInfof(ctx, "change rejected: si=%d 没归线路，改 %v 等于换到线路 %d「%s」，可见范围不含租户 %d",
			in.InstanceID, changed, target.ID, target.Name, in.TenantID)
		return &Fail{Code: code.RouteNotForProduct}
	}
	reject := func(c int) *Fail {
		hlog.CtxInfof(ctx, "change rejected: si=%d 没归线路，改 %v 等于换到线路 %d「%s」，按新购口径不通过 code=%d",
			in.InstanceID, changed, target.ID, target.Name, c)
		return &Fail{Code: c, Detail: "线路「" + target.Name + "」"}
	}
	switch {
	case target.Status != entity.RouteStatusEnabled:
		return reject(code.RouteUnavailable)
	case !target.AllowNew:
		return reject(code.RouteNewDisabled)
	case !ZoneOnSale(target):
		return reject(code.RouteZoneUnavailable)
	}
	for _, c := range CheckScope(pc, routes).Checks {
		if c.RouteID == target.ID && !c.OK {
			hlog.CtxWarnf(ctx, "route_policy: 商品 %d 的线路 %d「%s」已不满足开通位置限制，变配拒绝：%s",
				in.ProductID, target.ID, target.Name, c.Reason)
			return &Fail{Code: code.RouteScopeBroken}
		}
	}
	if in.Upgrade && edition.RouteHas(edition.RouteSwitches) && !target.AllowUpgrade {
		return reject(code.RouteUpgradeDisabled)
	}
	return nil
}
