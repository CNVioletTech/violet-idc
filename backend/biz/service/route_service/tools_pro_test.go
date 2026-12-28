package route_service

// 两个迁移小工具（商业版）：先预览（只读）、带 token 才写入；预览之后数据变了要求重新预览。

import (
	"testing"

	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/code"
)

func TestRouteMigrationTools(t *testing.T) {
	f := routefix.New(t)
	_, tid := f.Tenant("tools")
	zone := f.Zone(f.Region("香港"), "香港一区", 0)
	p := f.Product("zjmf", map[string]any{"spec_map": `{"line_id":"line_id","data_center_id":"data_center_id"}`}, "30.00")
	f.SelectSpec(p, "line_id", "58", "59")
	f.SelectSpec(p, "data_center_id", "3")
	f.Later("DELETE FROM routes WHERE code LIKE 'v10-p" + itoa(p) + "-%'")

	// 非 V10 商品不能用
	plain := f.Product("manual", nil, "1.00")
	if _, fl := PreviewFromSpecs(f.Ctx, plain, FromSpecsInput{ZoneID: zone}); fl == nil || fl.Code != code.RouteToolNoLineSpec {
		t.Fatalf("没有 line_id 规格的商品应回 73150，得到 %+v", fl)
	}
	// 预览：只读
	pv, fl := PreviewFromSpecs(f.Ctx, p, FromSpecsInput{ZoneID: zone, DataCenterID: "3"})
	if fl != nil || len(pv.Items) != 2 || pv.Items[0].Action != "create" || !pv.ScopeOK || pv.Token == "" {
		t.Fatalf("预览不对: %+v %+v", pv, fl)
	}
	var n int
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT COUNT(*) FROM routes WHERE zone_id = $1`, zone).Scan(&n)
	if n != 0 {
		t.Fatal("预览不应写库")
	}
	// 不带 token / token 不对 → 拒
	if _, fl := ApplyFromSpecs(f.Ctx, p, FromSpecsInput{ZoneID: zone, DataCenterID: "3", Token: "x"}); fl == nil || fl.Code != code.RouteToolStale {
		t.Fatalf("token 对不上应回 73151，得到 %+v", fl)
	}
	res, fl := ApplyFromSpecs(f.Ctx, p, FromSpecsInput{ZoneID: zone, DataCenterID: "3", Token: pv.Token})
	if fl != nil || len(res.Created) != 2 || res.Scope == nil || len(res.Scope.Selected) != 2 || !res.Scope.ScopeOK {
		t.Fatalf("写入不对: %+v %+v", res, fl)
	}
	r58 := res.Created[0]
	info, _ := route_policy.Load(f.Ctx, r58)
	if info.UpstreamParams["line_id"] != "58" || info.UpstreamParams["data_center_id"] != "3" || info.Name != "line_id-58" {
		t.Fatalf("生成的线路不对: %+v", info)
	}
	// 再预览一次：全部复用、已勾
	pv, _ = PreviewFromSpecs(f.Ctx, p, FromSpecsInput{ZoneID: zone, DataCenterID: "3"})
	if pv.Items[0].Action != "reuse" || !pv.Items[0].AlreadySelected {
		t.Fatalf("再次预览应复用已有线路: %+v", pv.Items[0])
	}

	// ---- 把已有实例归到线路 ----
	mk := func(line string, domain int64) int64 {
		return f.ID(`INSERT INTO service_instances (tenant_id, product_id, domain_id, name, specs, status, billing_type, billing_cycle,
			current_price, billing_status) VALUES ($1, $2, NULLIF($3, 0), '老实例', jsonb_build_object('line_id', $4::text), 1, 'prepaid', 'monthly', 10, 'normal')
			RETURNING id`, tid, p, domain, line)
	}
	a := mk("58", 0)
	b := mk("59", zone)
	c := mk("60", 0)          // 对应不到
	d := mk("58", zone+99999) // 已经记在别的可用区
	testsupport.OneConn(t)    // 预览、写入都只用一条数据库连接（#124 base-04）
	ap, fl := PreviewAssign(f.Ctx, AssignInput{ProductID: p})
	if fl != nil || len(ap.Items) != 2 || len(ap.Skipped) != 2 || ap.Token == "" {
		t.Fatalf("归线路预览不对: %+v %+v", ap, fl)
	}
	if route_policy.InstanceRouteID(f.Ctx, a) != 0 {
		t.Fatal("预览不应写库")
	}
	// 预览之后多了一台 → token 对不上
	extra := mk("59", 0)
	if _, fl := ApplyAssign(f.Ctx, AssignInput{ProductID: p, Token: ap.Token}); fl == nil || fl.Code != code.RouteToolStale {
		t.Fatalf("预览后数据变了应回 73151，得到 %+v", fl)
	}
	ap, _ = PreviewAssign(f.Ctx, AssignInput{ProductID: p})
	out, fl := ApplyAssign(f.Ctx, AssignInput{ProductID: p, Token: ap.Token})
	if fl != nil || out.Assigned != 3 || out.DomainFilled != 2 {
		t.Fatalf("归线路写入不对: %+v %+v", out, fl)
	}
	if route_policy.InstanceRouteID(f.Ctx, a) != r58 || route_policy.InstanceRouteID(f.Ctx, b) == 0 || route_policy.InstanceRouteID(f.Ctx, extra) == 0 ||
		route_policy.InstanceRouteID(f.Ctx, c) != 0 || route_policy.InstanceRouteID(f.Ctx, d) != 0 {
		t.Fatal("归线路结果不对")
	}
	var dom int64
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT COALESCE(domain_id, 0) FROM service_instances WHERE id = $1`, a).Scan(&dom)
	if dom != zone {
		t.Fatalf("原来没有可用区的实例应补上可用区，得到 %d", dom)
	}
	if ap.WillTerminateCount != 0 || len(ap.Notices) != 0 || out.WillTerminate != 0 {
		t.Fatalf("运行中的实例不该标「写入后会被终止」: %+v", ap)
	}
	// ---- 预览标出「写入后会被立即终止」的实例（复查建议修第 4 条）----
	// 58 那条线路保留天数设成 1 天。过期 3 天的实例：归到它上面 → 会被终止；归到 59（跟随全站）→ 不会
	if fl := Update(f.Ctx, r58, Input{RetainDays: NullableInt{Set: true, Valid: true, Value: 1}}); fl != nil {
		t.Fatal(fl)
	}
	mkOld := func(line string, status int, billing, expires, suspended string) int64 {
		return f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
			current_price, billing_status, expires_at, suspended_at) VALUES ($1, $2, '老实例', jsonb_build_object('line_id', $3::text), $4,
			'prepaid', 'monthly', 10, $5, NOW() - $6::interval, NOW() - NULLIF($7, '')::interval) RETURNING id`, tid, p, line, status, billing, expires, suspended)
	}
	e58 := mkOld("58", 3, "normal", "3 days", "")          // 过期 3 天 → 58 线路保留 1 天：会被终止
	e59 := mkOld("59", 3, "normal", "3 days", "")          // 过期 3 天 → 59 线路跟随全站（默认 7 天）：不会
	o58 := mkOld("58", 2, "overdue", "-10 days", "2 days") // 欠费暂停 2 天 → 会被终止
	m58 := mkOld("58", 2, "normal", "-10 days", "9 days")  // 管理员手动暂停 → 不会（不属于欠费终止）
	ap, fl = PreviewAssign(f.Ctx, AssignInput{ProductID: p})
	if fl != nil || len(ap.Items) != 4 {
		t.Fatalf("预览应有 4 台: %+v %+v", ap, fl)
	}
	flagged := map[int64]AssignItem{}
	for _, it := range ap.Items {
		if it.WillTerminate {
			flagged[it.InstanceID] = it
		}
	}
	if len(flagged) != 2 || flagged[e58].RetainDays != 1 || flagged[o58].TerminateReason == "" || ap.WillTerminateCount != 2 || len(ap.Notices) != 1 {
		t.Fatalf("应标出 2 台写入后会被终止（%d、%d），得到 %+v notices=%v", e58, o58, flagged, ap.Notices)
	}
	t.Logf("预览提示：%s；%s；%s", ap.Notices[0], flagged[e58].TerminateReason, flagged[o58].TerminateReason)
	_, _ = e59, m58
	// 只是提示，不拦：带同一个 token 照样能写入，结果里带会被终止的台数
	out, fl = ApplyAssign(f.Ctx, AssignInput{ProductID: p, Token: ap.Token})
	if fl != nil || out.Assigned != 4 || out.WillTerminate != 2 {
		t.Fatalf("写入结果不对: %+v %+v", out, fl)
	}
	// 再预览：没有要处理的
	if ap, _ = PreviewAssign(f.Ctx, AssignInput{ProductID: p}); len(ap.Items) != 0 {
		t.Fatalf("都归过了，不应再有: %+v", ap.Items)
	}
	if _, fl := ApplyAssign(f.Ctx, AssignInput{ProductID: p, Token: ap.Token}); fl == nil || fl.Code != code.RouteToolNothingToDo {
		t.Fatalf("没有要写的应回 73152，得到 %+v", fl)
	}
}
