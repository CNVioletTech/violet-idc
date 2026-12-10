package route_policy_test

// 安全检查（第三步一期）低危 1、3：客户看不到的线路（可见范围不含他）要先判可见范围。
// 不管这条线路是不是停用、关了新购，下单、加购、升级试算、升级、价格试算（带 route_id）拿到的都是同一个 73131
// （和请求一条不属于这个商品的线路一样），返回里没有线路名、试算不给价；看得到的人（代理商自己）照旧按停用 / 新购开关回。
//
// 可见范围直接写库：社区版存不进 1 / 2（73108），但从商业版换过来时库里会留着，社区版一律按看不到处理，同样适用。
// 外部测试包：要同时调订单、购物车、实例、计价几个包，它们都依赖 route_policy。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/pricing"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/errdetail"

	"google.golang.org/protobuf/types/known/structpb"
)

const secretRoute = "代理内部专线-SECRET"

// hiddenFixture 一个 V10 商品勾了两条线路：58「普通」（不限）、59 secretRoute（仅代理商）。
type hiddenFixture struct {
	f       *routefix.Fix
	zone    int64
	product int64
	open    int64 // 58「普通」
	hidden  int64 // 59 仅代理商
	other   int64 // 同一可用区、没勾给这个商品的线路
}

func newHiddenFixture(t *testing.T) *hiddenFixture {
	f := routefix.New(t)
	zone := f.Zone(f.Region("华北"), "天津一区", 0)
	h := &hiddenFixture{f: f, zone: zone}
	h.product = f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id"}`}, "10.00")
	f.SelectSpec(h.product, "line_id", "58", "59")
	h.open = f.Route(zone, "普通", map[string]string{"line_id": "58"})
	h.hidden = f.Route(zone, secretRoute, map[string]string{"line_id": "59"})
	h.other = f.Route(zone, "别的商品的线路", map[string]string{"line_id": "58"})
	if _, fl := route_service.SaveProductScope(f.Ctx, h.product, route_service.SaveScopeInput{RouteIDs: []int64{h.open, h.hidden}}); fl != nil {
		t.Fatal(fl)
	}
	f.Exec(`UPDATE routes SET visibility = 2 WHERE id = $1`, h.hidden)
	return h
}

// set 改仅代理商那条线路的状态和新购开关（直接写库，社区版也一样能造）。
func (h *hiddenFixture) set(status int16, allowNew bool) {
	h.f.Exec(`UPDATE routes SET status = $2, allow_new = $3 WHERE id = $1`, h.hidden, status, allowNew)
}

// unassigned 租户名下一台没归线路的老实例（line_id=58）。
func (h *hiddenFixture) unassigned(tenantID int64) int64 {
	return h.f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		current_price, purchased_at, expires_at, current_cycle_start, current_cycle_end, billing_status)
		VALUES ($1, $2, '线路测试实例', '{"line_id":"58"}'::jsonb, 1, 'prepaid', 'monthly', 10, NOW(), NOW() + interval '20 days',
		        NOW() - interval '10 days', NOW() + interval '20 days', 'normal') RETURNING id`, tenantID, h.product)
}

// outcome 一次调用的结果：哪条路、错误码、带回来的原因（接在文案后面的那句）。
type outcome struct {
	name   string
	rc     int
	detail string
}

func (o outcome) String() string { return fmt.Sprintf("rc=%d detail=%q", o.rc, o.detail) }

// paths 客户能碰到线路判定的几条路：下单（带 route_id / 按规格推）、加购、升级试算、升级、价格试算。
// 线路一律是仅代理商那条（按规格推、升级都是把 line_id 写成 59）。
func (h *hiddenFixture) paths(uid, tid, inst int64) []outcome {
	f := h.f
	c := f.Req(uid, tid)
	var out []outcome
	call := func(name string, fn func(ctx context.Context) int) {
		ctx := errdetail.With(context.Background())
		rc := fn(ctx)
		out = append(out, outcome{name: name, rc: rc, detail: errdetail.Get(ctx)})
	}
	rid := h.hidden
	specs, _ := structpb.NewStruct(map[string]any{})
	to59, _ := structpb.NewStruct(map[string]any{"line_id": "59"})
	one := int32(1)
	call("下单", func(ctx context.Context) int {
		_, rc := order_service.Get().CreateOrder(ctx, c, &order.CreateOrderReq{ProductId: h.product, RouteId: &rid, Specs: specs,
			BillingType: 1, BillingCycle: &one})
		return rc
	})
	call("下单（不带 route_id，按规格推）", func(ctx context.Context) int {
		_, rc := order_service.Get().CreateOrder(ctx, c, &order.CreateOrderReq{ProductId: h.product, Specs: to59,
			BillingType: 1, BillingCycle: &one})
		return rc
	})
	call("加购", func(ctx context.Context) int {
		return cart_service.Get().Add(ctx, c, &cart_service.AddReq{ProductId: h.product, BillingType: 1, BillingCycle: 1, RouteId: &rid})
	})
	call("升级试算", func(ctx context.Context) int {
		_, rc := pricing_service.Get().UpgradePreview(ctx, c, &pricing.UpgradePreviewReq{ServiceInstanceId: inst, NewSpecs: to59})
		return rc
	})
	call("升级", func(ctx context.Context) int {
		_, rc := service_instance_service.Get().UpgradeServiceInstance(ctx, c, &service_instance.UpgradeServiceInstanceReq{Id: inst, Specs: to59})
		return rc
	})
	call("价格试算", func(ctx context.Context) int {
		resp, rc := pricing_service.Get().CalculatePrice(ctx, c, &pricing.CalculatePriceReq{ProductId: h.product, RouteId: &rid,
			BillingType: 1, BillingCycle: &one})
		if rc != code.PricingSuccess && resp.GetFinalPrice() != "0.00" {
			h.f.T.Errorf("价格试算不通过时不该带价格，得到 %s", resp.GetFinalPrice())
		}
		return rc
	})
	return out
}

var hiddenStates = []struct {
	name     string
	status   int16
	allowNew bool
}{
	{"启用、开着新购", 1, true},
	{"停用", 2, true},
	{"停止新购", 1, false},
	{"停用且停止新购", 2, false},
}

func TestHiddenRouteRejectedLikeNotForProduct(t *testing.T) {
	h := newHiddenFixture(t)
	f := h.f
	uid, tid := f.Tenant("sfplain")
	inst := h.unassigned(tid)

	// 对照：一条不属于这个商品的线路，下单、加购都是 73131
	c := f.Req(uid, tid)
	specs, _ := structpb.NewStruct(map[string]any{})
	one := int32(1)
	if _, rc := order_service.Get().CreateOrder(f.Ctx, c, &order.CreateOrderReq{ProductId: h.product, RouteId: &h.other, Specs: specs,
		BillingType: 1, BillingCycle: &one}); rc != code.RouteNotForProduct {
		t.Fatalf("对照：下单带不属于这个商品的线路应回 73131，得到 %d", rc)
	}
	if rc := cart_service.Get().Add(f.Ctx, c, &cart_service.AddReq{ProductId: h.product, BillingType: 1, BillingCycle: 1, RouteId: &h.other}); rc != code.RouteNotForProduct {
		t.Fatalf("对照：加购带不属于这个商品的线路应回 73131，得到 %d", rc)
	}

	for _, st := range hiddenStates {
		h.set(st.status, st.allowNew)
		for _, o := range h.paths(uid, tid, inst) {
			name := o.name
			t.Logf("普通客户 · 仅代理商线路%s · %s：%s", st.name, name, o)
			if o.rc != code.RouteNotForProduct {
				t.Errorf("普通客户 · 仅代理商线路%s · %s：应回 73131（和不属于这个商品的线路一样），得到 %s", st.name, name, o)
			}
			if o.detail != "" || strings.Contains(o.detail, "SECRET") {
				t.Errorf("普通客户 · 仅代理商线路%s · %s：返回里不该带原因（更不能带线路名），得到 %s", st.name, name, o)
			}
		}
	}
	if s := instSpecs(f, inst); s != `{"line_id": "58"}` {
		t.Fatalf("被拒后实例不应有变化：%s", s)
	}

	// 代客下单弹窗里「客户自己买会不会被拦」的第一条原因也是同一个顺序：可见范围先于停用、新购（管理端照旧给原因 73134）
	h.set(2, false)
	opts, fl := route_service.OrderRouteOptions(f.Ctx, h.product, tid)
	if fl != nil {
		t.Fatal(fl)
	}
	for _, o := range opts.List {
		if o.ID == h.hidden && (!o.CustomerBlocked || o.CustomerBlockCode != code.RouteNotVisible) {
			t.Errorf("代客下单取线路：停用 + 停止新购 + 看不到的线路，第一条拦下的原因应是可见范围 73134，得到 %+v", o)
		}
	}

	// 代理商自己看得到这条线路：照旧按停用 / 新购开关回（价格试算也照下单的口径拦），升级的原因里带线路名（社区版没有代理商，跳过）
	if !edition.RouteHas(edition.RouteVisibilityAgent) {
		t.Log("本构建没有「仅代理商」，代理商那一半跳过")
		return
	}
	auid, atid := f.Tenant("sfagent")
	f.Reseller(atid)
	ainst := h.unassigned(atid)
	want := map[string]int{"停用": code.RouteUnavailable, "停止新购": code.RouteNewDisabled, "停用且停止新购": code.RouteUnavailable}
	for _, st := range hiddenStates[1:] {
		h.set(st.status, st.allowNew)
		for _, o := range h.paths(auid, atid, ainst) {
			name := o.name
			t.Logf("代理商 · 仅代理商线路%s · %s：%s", st.name, name, o)
			if o.rc != want[st.name] {
				t.Errorf("代理商 · 仅代理商线路%s · %s：应和下单一样回 %d，得到 %s", st.name, name, want[st.name], o)
			}
			if (name == "升级试算" || name == "升级") && o.detail != "线路「"+secretRoute+"」" {
				t.Errorf("代理商 · 仅代理商线路%s · %s：原因里应照旧带线路名，得到 %s", st.name, name, o)
			}
		}
	}
	h.set(1, true)
	ac := f.Req(auid, atid)
	if _, rc := order_service.Get().CreateOrder(f.Ctx, ac, &order.CreateOrderReq{ProductId: h.product, RouteId: &h.hidden, Specs: specs,
		BillingType: 1, BillingCycle: &one}); rc != code.OrderSuccess {
		t.Fatalf("代理商买仅代理商线路应成功，得到 %d", rc)
	}
	if rc := cart_service.Get().Add(f.Ctx, ac, &cart_service.AddReq{ProductId: h.product, BillingType: 1, BillingCycle: 1, RouteId: &h.hidden}); rc != code.CartSuccess {
		t.Fatalf("代理商加购仅代理商线路应成功，得到 %d", rc)
	}
	to59, _ := structpb.NewStruct(map[string]any{"line_id": "59"})
	if _, rc := pricing_service.Get().UpgradePreview(f.Ctx, ac, &pricing.UpgradePreviewReq{ServiceInstanceId: ainst, NewSpecs: to59}); rc != code.PricingSuccess {
		t.Fatalf("代理商的老实例升级试算到仅代理商线路应成功，得到 %d", rc)
	}
	if resp, rc := pricing_service.Get().CalculatePrice(f.Ctx, ac, &pricing.CalculatePriceReq{ProductId: h.product, RouteId: &h.hidden,
		BillingType: 1, BillingCycle: &one}); rc != code.PricingSuccess || resp.GetFinalPrice() != "10.00" {
		t.Fatalf("代理商带仅代理商线路试算应照常算出 10.00，得到 rc=%d price=%s", rc, resp.GetFinalPrice())
	}
}

func instSpecs(f *routefix.Fix, id int64) string {
	var s string
	if err := globals.DB.Pool.QueryRow(f.Ctx, `SELECT specs::text FROM service_instances WHERE id = $1`, id).Scan(&s); err != nil {
		f.T.Fatal(err)
	}
	return s
}
