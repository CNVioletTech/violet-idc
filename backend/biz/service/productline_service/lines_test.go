package productline_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/productline"
)

func TestAutoKindAndIcons(t *testing.T) {
	cases := []struct{ code, name, prov, want string }{
		{"pve_vm", "云服务器", "manual", KindVM},
		{"mf_dcim", "独立服务器", "zjmf", KindDedicated},
		{"bm", "物理机", "manual", KindDedicated},
		{"ssl_dv", "SSL 证书", "manual", KindSSL},
		{"oss", "对象存储", "manual", KindGeneric},
	}
	for _, c := range cases {
		if got := AutoKind(c.code, c.name, c.prov); got != c.want {
			t.Fatalf("AutoKind(%s,%s,%s)=%s want %s", c.code, c.name, c.prov, got, c.want)
		}
	}
	if !ValidIcon("icons-product-2") || !ValidIcon("/uploads/2026/11/a.png") || !ValidIcon("") {
		t.Fatal("valid icons rejected")
	}
	if ValidIcon("javascript:alert(1)") || ValidIcon("//evil.example.com/x.png") || ValidIcon("icons-nope") {
		t.Fatal("invalid icons accepted")
	}
	if ic := parseIcon("", KindSSL); ic.Type != "builtin" || ic.Value != "icons-product-6" {
		t.Fatalf("default icon by kind: %+v", ic)
	}
}

type plFixture struct {
	tenant, other, rtOnSale, rtEmpty, rtHidden int64
	cleanup                                    func()
}

func setupPL(t *testing.T) *plFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	fx := &plFixture{}
	var undo []func()
	fx.cleanup = func() {
		for i := len(undo) - 1; i >= 0; i-- {
			undo[i]()
		}
	}
	must := func(err error, what string) {
		if err != nil {
			fx.cleanup()
			t.Fatalf("setup %s: %v", what, err)
		}
	}
	mkTenant := func(tag string) int64 {
		var uid, tid int64
		must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("pl_t_%s_%d", tag, ts)).Scan(&uid), "user")
		undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid) })
		must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, "pl_t").Scan(&tid), "tenant")
		undo = append(undo, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tid)
			_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		})
		return tid
	}
	fx.tenant, fx.other = mkTenant("a"), mkTenant("b")
	var cat int64
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, fmt.Sprintf("pl_t_c_%d", ts)).Scan(&cat), "cat")
	undo = append(undo, func() { _, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat) })
	mkRT := func(tag, name string, sort int) int64 {
		var id int64
		must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status, sort_order) VALUES ($1, $2, 'manual', 1, $3) RETURNING id`,
			name, fmt.Sprintf("pl_t_%s_%d", tag, ts), sort).Scan(&id), "rt")
		undo = append(undo, func() {
			_, _ = pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = $1`, rtKey(id))
			_, _ = pool.Exec(ctx, `DELETE FROM products WHERE resource_type_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, id)
		})
		return id
	}
	mkProduct := func(rt int64, status int) int64 {
		var id int64
		must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, $4) RETURNING id`,
			cat, rt, fmt.Sprintf("pl_t_p_%d_%d", rt, time.Now().UnixNano()), status).Scan(&id), "product")
		return id
	}
	fx.rtOnSale = mkRT("sale", "云服务器", -1000)
	fx.rtEmpty = mkRT("empty", "测试空类型", -999)
	fx.rtHidden = mkRT("owned", "下架的物理机", -998)
	mkProduct(fx.rtOnSale, 1)
	offline := mkProduct(fx.rtHidden, 2) // 已下架：只有名下有实例的客户能看到这条线
	must(func() error {
		_, err := pool.Exec(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid')`, fx.tenant, offline)
		return err
	}(), "instance")
	return fx
}

func find(list []Line, key string) *Line {
	for i := range list {
		if list[i].Key == key {
			return &list[i]
		}
	}
	return nil
}

func TestProductLinesClientAndAdmin(t *testing.T) {
	fx := setupPL(t)
	defer fx.cleanup()
	ctx := context.Background()

	// 测试用的固定线（生产上由域名 / 企业邮箱模块往 pkg/productline 登记）
	avail := false
	productline.Register(productline.Line{
		Key: "mail", Title: "企业邮箱", Sort: 110,
		Status: func(context.Context) productline.Status {
			if avail {
				return productline.Status{Available: true, Detail: map[string]any{"providers": 1}}
			}
			return productline.Status{Reason: "没有启用的邮箱服务商"}
		},
		Count:      func(_ context.Context, tid int64) int64 { return 3 },
		AdminCount: func(context.Context) int64 { return 42 },
	})

	list := List(ctx, fx.tenant)
	if l := find(list, rtKey(fx.rtOnSale)); l == nil || l.InstanceCount != 0 || l.Kind != KindVM || l.ProductCount != 0 || l.Title != l.Name {
		t.Fatalf("on-sale line missing / leaking admin fields: %+v", l)
	}
	if find(list, rtKey(fx.rtEmpty)) != nil {
		t.Fatal("empty resource type (no product, no instance) must not show")
	}
	owned := find(list, rtKey(fx.rtHidden))
	if owned == nil || owned.InstanceCount != 1 || owned.Kind != KindDedicated {
		t.Fatalf("line with own instances must show with count: %+v", owned)
	}
	// 别的客户没有那台实例，看不到下架的那条线；访客同样看不到，且没有实例数
	if other := List(ctx, fx.other); find(other, rtKey(fx.rtHidden)) != nil {
		t.Fatal("other tenant must not see offline line it has no instances in")
	}
	visitor := List(ctx, 0)
	if find(visitor, rtKey(fx.rtHidden)) != nil || find(visitor, rtKey(fx.rtOnSale)) == nil {
		t.Fatal("visitor sees on-sale lines only")
	}
	// 固定线：不可用也列出来（前端按 available 决定显不显示），带 reason；数量来自登记的 Count
	m := find(list, "mail")
	if m == nil || m.Available || m.Reason == "" || m.Kind != KindMail || m.Icon.Value != "icons-product-mail" || m.InstanceCount != 3 || m.Title != "企业邮箱" {
		t.Fatalf("unavailable fixed line: %+v", m)
	}
	if vm := find(visitor, "mail"); vm == nil || vm.InstanceCount != 0 {
		t.Fatalf("visitor fixed line must carry no count: %+v", vm)
	}
	avail = true
	if m := find(List(ctx, fx.tenant), "mail"); m == nil || !m.Available || m.Detail == nil {
		t.Fatalf("available fixed line: %+v", m)
	}
	admin, _ := AdminList(ctx)
	if a := find(admin, "mail"); a == nil || a.InstanceCount != 42 {
		t.Fatalf("admin fixed line count: %+v", a)
	}
	if find(admin, rtKey(fx.rtEmpty)) == nil {
		t.Fatal("admin list must include empty types")
	}
	// 没登记的固定线不存在
	if _, ret := Update(ctx, "no_such_fixed", SaveReq{}); ret != code.ProductLineNotFound {
		t.Fatalf("unregistered fixed line: %d", ret)
	}

	// 管理端改名称 / 图标 / 种类 / 隐藏
	name, icon, kind, hide := "高防云", "icons-product-4", KindGeneric, false
	l, ret := Update(ctx, rtKey(fx.rtOnSale), SaveReq{Name: &name, Icon: &icon, Kind: &kind})
	if ret != code.Success || l.Name != name || l.Icon.Value != icon || l.Kind != KindGeneric || l.KindSource != "manual" {
		t.Fatalf("update: %d %+v", ret, l)
	}
	bad := "javascript:alert(1)"
	if _, ret := Update(ctx, rtKey(fx.rtOnSale), SaveReq{Icon: &bad}); ret != code.ProductLineIconInvalid {
		t.Fatalf("bad icon: %d", ret)
	}
	badKind := "domain"
	if _, ret := Update(ctx, rtKey(fx.rtOnSale), SaveReq{Kind: &badKind}); ret != code.ProductLineKindInvalid {
		t.Fatalf("bad kind: %d", ret)
	}
	if _, ret := Update(ctx, rtKey(fx.rtOnSale), SaveReq{Visible: &hide}); ret != code.Success {
		t.Fatalf("hide: %d", ret)
	}
	if find(List(ctx, fx.tenant), rtKey(fx.rtOnSale)) != nil {
		t.Fatal("hidden line must not show to customers")
	}
	// 固定线：能改名、隐藏，不能改种类、不能删
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = 'mail'`)
	mn := "企业邮箱（新）"
	if d, ret := Update(ctx, "mail", SaveReq{Name: &mn}); ret != code.Success || d.Name != mn || d.Title != mn {
		t.Fatalf("rename fixed: %d %+v", ret, d)
	}
	vm := KindVM
	if _, ret := Update(ctx, "mail", SaveReq{Kind: &vm}); ret != code.ProductLineKindInvalid {
		t.Fatalf("change fixed kind: %d", ret)
	}
	if ret := Delete(ctx, "mail"); ret != code.ProductLineFixedUndeletable {
		t.Fatalf("delete fixed: %d", ret)
	}
	if _, ret := Update(ctx, "mail", SaveReq{Visible: &hide}); ret != code.Success {
		t.Fatalf("hide fixed: %d", ret)
	}
	if find(List(ctx, fx.tenant), "mail") != nil {
		t.Fatal("hidden fixed line must not show")
	}
	// 在用的不能删；空的可以删
	if ret := Delete(ctx, rtKey(fx.rtOnSale)); ret != code.ProductLineInUse {
		t.Fatalf("delete in use: %d", ret)
	}
	if ret := Delete(ctx, rtKey(fx.rtEmpty)); ret != code.Success {
		t.Fatalf("delete empty: %d", ret)
	}
	if _, ret := Update(ctx, "rt-999999999", SaveReq{Name: &name}); ret != code.ProductLineNotFound {
		t.Fatalf("update missing: %d", ret)
	}

	// 新建产品线 = 新建资源类型
	nn, prov := "对象存储", "manual"
	created, ret := Create(ctx, SaveReq{Name: &nn, ProvisionerType: &prov})
	if ret != code.Success || created.Type != TypeResource || created.Kind != KindGeneric {
		t.Fatalf("create: %d %+v", ret, created)
	}
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = $1`, created.Key)
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, created.ResourceTypeId)
	if _, ret := Create(ctx, SaveReq{Name: &nn}); ret != code.ProductLineProvisionerRequired {
		t.Fatalf("create without provisioner: %d", ret)
	}
}
