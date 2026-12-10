package order_service

// 下单实名检查的竞态（复查「可以以后再说」第 2 条）：
// CreateOrder 先看商品勾没勾线路（勾了就把可用区实名检查挪到线路判定之后），之后才做线路判定。
// 两步之间商品的线路被全部取消时，placement.Route 为 nil；以前实名检查写在「有线路」的分支里，这一单两处都不查。
// 这里直接用 realNameGate=true 调建单内核、商品此时没有线路，复现「中间被取消」之后的状态。

import (
	"testing"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"google.golang.org/protobuf/types/known/structpb"
)

func TestRealNameGateWhenRoutesClearedMidway(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("race")
	zoneOn := f.Zone(f.Region("华东"), "强制实名区", 0)
	f.Exec(`UPDATE zone_settings SET realname_policy = 'on' WHERE zone_id = $1`, zoneOn)
	p := f.Product("manual", nil, "10.00") // 此刻没有勾任何线路
	specs, _ := structpb.NewStruct(map[string]any{})
	in := createOrderInput{ProductID: p, DomainID: zoneOn, Specs: specs, BillingType: 1, BillingCycle: 1, Quantity: 1}
	opts := func() createOrderOptions {
		c := f.Req(uid, tid)
		return createOrderOptions{reqCtx: c, pricingCtx: c, realNameGate: true}
	}

	f.Exec(`UPDATE tenants SET real_name_status = 0 WHERE id = $1`, tid)
	tenant := repo.NewTenantRepo().FindByID(f.Ctx, tid)
	want := code.ZoneRealNameRequired
	if !edition.DeliveryHas(edition.DeliveryRealNameGate) {
		want = code.OrderSuccess // 社区版没有实名功能，不拦
	}
	if _, rc := Get().createOrderCore(f.Ctx, tenant, in, opts()); rc != want {
		t.Fatalf("线路判定前线路被全部取消：未实名客户在强制实名的可用区下单应得到 %d，得到 %d", want, rc)
	}
	// 已实名的照常下单
	f.Exec(`UPDATE tenants SET real_name_status = 1 WHERE id = $1`, tid)
	tenant = repo.NewTenantRepo().FindByID(f.Ctx, tid)
	if _, rc := Get().createOrderCore(f.Ctx, tenant, in, opts()); rc != code.OrderSuccess {
		t.Fatalf("已实名应能下单，得到 %d", rc)
	}
}
