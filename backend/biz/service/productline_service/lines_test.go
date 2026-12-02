package productline_service

import (
	"context"
	"fmt"
	"sort"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/productline"

	"github.com/bytedance/sonic"
)

func TestAutoKindAndIcons(t *testing.T) {
	cases := []struct{ code, name, prov, want string }{
		{"pve_vm", "云服务器", "manual", KindVM},
		{"mf_dcim", "独立服务器", "zjmf", KindDedicated},
		{"bm", "物理机", "manual", KindDedicated},
		{"baremetal_hk", "香港", "manual", KindBaremetal},
		{"x", "裸金属专区", "manual", KindBaremetal},
		{"bare-metal", "x", "manual", KindBaremetal},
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
	if ic := parseIcon("", KindBaremetal); ic.Value != "icons-product-2" {
		t.Fatalf("baremetal default icon: %+v", ic)
	}
	if !IsCustomKey("cl-3") || IsCustomKey("cl-0") || IsCustomKey("cl-x") || IsCustomKey("rt-3") {
		t.Fatal("custom key pattern")
	}
}

// plFixture 念冬云式的结构：三个「云主机」渠道（两个魔方云接入点 + 一个老财务上游）、一个手动开通，
// 各挂在售商品，测试客户各有一台实例；另有一个配过图标的证书渠道（2.5 兼容）和一个 2.5 里隐藏过的裸金属渠道。
type plFixture struct {
	tenant, other               int64
	rtHW, rtCN, rtFin, rtManual int64
	rtSSL, rtBare               int64
	cleanup                     func()
}

// 内置线的设置行是全局的：测试改过的一律收拾掉
var builtinKeys = []string{KindVM, KindDedicated, KindBaremetal, KindSSL, KindGeneric}

func setupPL(t *testing.T) *plFixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	ts := time.Now().UnixNano()
	fx := &plFixture{}
	var (
		users, tenants, rts, products []int64
		cat                           int64
	)
	fx.cleanup = func() {
		for _, tid := range tenants {
			_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tid)
		}
		for _, id := range products {
			_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, id)
		}
		for _, id := range rts {
			_, _ = pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = $1`, rtKey(id))
			_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, id)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = ANY($1) OR line_key LIKE 'cl-%'`, builtinKeys)
		if cat > 0 {
			_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		}
		for _, id := range tenants {
			_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, id)
		}
		for _, id := range users {
			_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, id)
		}
	}
	must := func(err error, what string) {
		if err != nil {
			fx.cleanup()
			t.Fatalf("setup %s: %v", what, err)
		}
	}
	// 别的测试残留的渠道会混进内置线：本测试要求库里没有别的渠道（测试库专用）
	var others int64
	must(pool.QueryRow(ctx, `SELECT COUNT(*) FROM cloud_resource_types WHERE deleted_at IS NULL`).Scan(&others), "count rts")
	if others > 0 {
		t.Skipf("skip: 测试库里已有 %d 个资源类型，业务线是按全部渠道汇总的，断言会被干扰（用空的测试库跑）", others)
	}
	mkTenant := func(tag string) int64 {
		var uid, tid int64
		must(pool.QueryRow(ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, fmt.Sprintf("pl_t_%s_%d", tag, ts)).Scan(&uid), "user")
		users = append(users, uid)
		must(pool.QueryRow(ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, "pl_t").Scan(&tid), "tenant")
		tenants = append(tenants, tid)
		return tid
	}
	fx.tenant, fx.other = mkTenant("a"), mkTenant("b")
	must(pool.QueryRow(ctx, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0) RETURNING id`, fmt.Sprintf("pl_t_c_%d", ts)).Scan(&cat), "cat")
	mkRT := func(code, name, icon string) int64 {
		var id int64
		must(pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (name, code, icon, provisioner_type, status, sort_order) VALUES ($1, $2, NULLIF($3, ''), 'manual', 1, 0) RETURNING id`,
			name, fmt.Sprintf("%s_%d", code, ts), icon).Scan(&id), "rt")
		rts = append(rts, id)
		return id
	}
	mkProduct := func(rt int64) int64 {
		var id int64
		must(pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'x', $3, '["prepaid"]'::jsonb, 1) RETURNING id`,
			cat, rt, fmt.Sprintf("pl_t_p_%d_%d", rt, time.Now().UnixNano())).Scan(&id), "product")
		products = append(products, id)
		return id
	}
	mkInstance := func(tenant, product int64) {
		_, err := pool.Exec(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, 1, 'prepaid')`, tenant, product)
		must(err, "instance")
	}
	// 编码带 vps：测试里没注册对接插件，AutoKind 靠编码认出云主机（生产上魔方云 / 老财务插件实现了电源接口）
	fx.rtHW = mkRT("pl_vps_hw", "魔方云·海外主控", "")
	fx.rtCN = mkRT("pl_vps_cn", "魔方云·国内主控", "")
	fx.rtFin = mkRT("pl_vps_fin", "zxiyun.example.com", "")
	fx.rtManual = mkRT("pl_manual", "手动开通", "")
	fx.rtSSL = mkRT("pl_ssl", "高防证书", "icons-product-4") // 2.5 里在产品线配置改过名称和图标
	fx.rtBare = mkRT("pl_baremetal", "裸金属渠道", "")
	for _, rt := range []int64{fx.rtHW, fx.rtCN, fx.rtFin, fx.rtManual} {
		mkInstance(fx.tenant, mkProduct(rt))
	}
	mkProduct(fx.rtSSL)
	mkProduct(fx.rtBare)
	// 2.5 里把裸金属渠道那条资源类型线设成了不显示
	_, err := pool.Exec(ctx, `INSERT INTO product_line_settings (line_key, kind, visible) VALUES ($1, '', false)`, rtKey(fx.rtBare))
	must(err, "legacy hidden")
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

func findAdmin(list []AdminLine, key string) *AdminLine {
	for i := range list {
		if list[i].Key == key {
			return &list[i]
		}
	}
	return nil
}

func sortedKeys(keys []string) string {
	k := append([]string{}, keys...)
	sort.Strings(k)
	return strings.Join(k, ",")
}

func TestBusinessLines(t *testing.T) {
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
	defer globals.DB.Pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key = 'mail'`)

	// ---- 客户侧栏：三个云主机渠道合成一条「云服务器」，手动开通在「其他」 ----
	list := List(ctx, fx.tenant)
	vm := find(list, KindVM)
	wantVM := sortedKeys([]string{rtKey(fx.rtHW), rtKey(fx.rtCN), rtKey(fx.rtFin)})
	if vm == nil || vm.Type != TypeBuiltin || vm.Name != "云服务器" || vm.InstanceCount != 3 || sortedKeys(vm.LegacyKeys) != wantVM || vm.Icon.Value != "icons-product-1" {
		t.Fatalf("vm line: %+v", vm)
	}
	if g := find(list, KindGeneric); g == nil || g.Name != "其他" || g.InstanceCount != 1 {
		t.Fatalf("generic line: %+v", g)
	}
	for _, l := range list {
		if strings.HasPrefix(l.Key, "rt-") {
			t.Fatalf("resource type leaked as a line: %+v", l)
		}
	}
	// 2.5 兼容：证书线只有一个渠道且配过图标 → 名称图标沿用；裸金属渠道 2.5 里全部隐藏 → 业务线默认不显示
	if s := find(list, KindSSL); s == nil || s.Name != "高防证书" || s.Icon.Value != "icons-product-4" {
		t.Fatalf("ssl legacy name/icon: %+v", s)
	}
	if find(list, KindBaremetal) != nil {
		t.Fatal("baremetal line hidden in 2.5 must stay hidden")
	}
	// 客户端接口里搜不到任何渠道名、插件名、渠道 id 字段
	raw, _ := sonic.MarshalString(list)
	for _, leak := range []string{"魔方云", "zxiyun", "手动开通", "manual", "provisioner", "resource_type_id", "kind_source", "\"code\""} {
		if strings.Contains(raw, leak) {
			t.Fatalf("client lines leak %q: %s", leak, raw)
		}
	}
	// 访客：看得到在售的线，没有实例数；别的客户同理
	visitor := List(ctx, 0)
	if v := find(visitor, KindVM); v == nil || v.InstanceCount != 0 {
		t.Fatalf("visitor vm line: %+v", v)
	}
	// 固定线：不可用也列出来，带 reason
	if m := find(list, "mail"); m == nil || m.Available || m.Reason == "" || m.InstanceCount != 3 || len(m.LegacyKeys) != 0 {
		t.Fatalf("fixed line: %+v", m)
	}

	// ---- 渠道 ↔ 业务线 ----
	lines := ChannelLineKeys(ctx)
	if lines[fx.rtFin] != KindVM || lines[fx.rtManual] != KindGeneric || LineKeyOf(lines, 0) != "" || LineKeyOf(lines, 999999999) != KindGeneric {
		t.Fatalf("channel lines: %v", lines)
	}
	if ids, known := ResourceTypesOfLine(ctx, KindVM); !known || len(ids) != 3 {
		t.Fatalf("vm channels: %v %v", ids, known)
	}
	if ids, known := ResourceTypesOfLine(ctx, rtKey(fx.rtCN)); !known || len(ids) != 1 || ids[0] != fx.rtCN {
		t.Fatalf("legacy key filter: %v", ids)
	}
	if _, known := ResourceTypesOfLine(ctx, "no-such"); known {
		t.Fatal("unknown key must be unknown")
	}
	if ids, known := ResourceTypesOfLine(ctx, KindDedicated); !known || len(ids) != 0 {
		t.Fatalf("empty builtin line: %v %v", ids, known)
	}

	// ---- 管理端：全部内置线都在（含没渠道的），每条带渠道 ----
	admin := AdminList(ctx)
	for _, k := range builtinKeys {
		if findAdmin(admin, k) == nil {
			t.Fatalf("admin list misses builtin %s", k)
		}
	}
	av := findAdmin(admin, KindVM)
	if av == nil || len(av.Channels) != 3 || av.Channels[0].ResourceTypeId != fx.rtHW || av.Channels[0].Assign != "auto" || av.Channels[0].AutoLine != KindVM || av.IconCustomized {
		t.Fatalf("admin vm line: %+v", av)
	}
	if b := findAdmin(admin, KindBaremetal); b == nil || b.Visible || len(b.Channels) != 1 {
		t.Fatalf("admin baremetal: %+v", b)
	}
	if m := findAdmin(admin, "mail"); m == nil || m.InstanceCount != 42 || m.Channels == nil {
		t.Fatalf("admin fixed line: %+v", m)
	}

	// ---- 改渠道归属：手动开通归「物理服务器」 → 侧栏出现物理服务器、「其他」消失 ----
	if _, ret := AssignChannel(ctx, fx.rtManual, KindDedicated); ret != code.Success {
		t.Fatalf("assign: %d", ret)
	}
	list = List(ctx, fx.tenant)
	if d := find(list, KindDedicated); d == nil || d.InstanceCount != 1 || d.Name != "物理服务器" {
		t.Fatalf("dedicated after assign: %+v", d)
	}
	if find(list, KindGeneric) != nil {
		t.Fatal("generic must disappear after its only channel moved")
	}
	if a := findAdmin(AdminList(ctx), KindDedicated); a == nil || a.Channels[0].Assign != "manual" || a.Channels[0].AutoLine != KindGeneric {
		t.Fatalf("manual assign shown: %+v", a)
	}
	if _, ret := AssignChannel(ctx, fx.rtManual, "mail"); ret != code.ProductLineKindInvalid {
		t.Fatalf("fixed line as owner: %d", ret)
	}
	if _, ret := AssignChannel(ctx, fx.rtManual, "cl-999999"); ret != code.ProductLineNotFound {
		t.Fatalf("missing custom line: %d", ret)
	}
	if _, ret := AssignChannel(ctx, 999999999, KindVM); ret != code.ProductLineNotFound {
		t.Fatalf("missing channel: %d", ret)
	}

	// ---- 自建业务线「托管」：沿用物理机页面 ----
	nm, kind, icon := "托管", KindDedicated, "icons-product-3"
	cl, ret := Create(ctx, SaveReq{Name: &nm, Kind: &kind, Icon: &icon})
	if ret != code.Success || cl.Type != TypeCustom || !IsCustomKey(cl.Key) || cl.Kind != KindDedicated || !cl.IconCustomized || !cl.Visible {
		t.Fatalf("create custom: %d %+v", ret, cl)
	}
	bad := KindSSL
	if _, ret := Create(ctx, SaveReq{Name: &nm, Kind: &bad}); ret != code.ProductLineKindInvalid {
		t.Fatalf("custom line kind ssl: %d", ret)
	}
	if _, ret := Create(ctx, SaveReq{Kind: &kind}); ret != code.ProductLineNameRequired {
		t.Fatalf("custom line without name: %d", ret)
	}
	if _, ret := AssignChannel(ctx, fx.rtManual, cl.Key); ret != code.Success {
		t.Fatalf("assign to custom: %d", ret)
	}
	list = List(ctx, fx.tenant)
	if c := find(list, cl.Key); c == nil || c.Kind != KindDedicated || c.InstanceCount != 1 || c.Name != "托管" {
		t.Fatalf("custom line on sidebar: %+v", c)
	}
	if find(list, KindDedicated) != nil {
		t.Fatal("dedicated must disappear after the channel moved to the custom line")
	}
	if ids, known := ResourceTypesOfLine(ctx, cl.Key); !known || len(ids) != 1 || ids[0] != fx.rtManual {
		t.Fatalf("custom line channels: %v", ids)
	}
	if ret := Delete(ctx, cl.Key); ret != code.ProductLineInUse {
		t.Fatalf("delete custom in use: %d", ret)
	}
	gen := KindGeneric
	if u, ret := Update(ctx, cl.Key, SaveReq{Kind: &gen}); ret != code.Success || u.Kind != KindGeneric || u.Name != "托管" {
		t.Fatalf("change custom kind: %d %+v", ret, u)
	}
	if _, ret := AssignChannel(ctx, fx.rtManual, ""); ret != code.Success {
		t.Fatalf("back to auto: %d", ret)
	}
	if ret := Delete(ctx, cl.Key); ret != code.Success {
		t.Fatalf("delete custom: %d", ret)
	}
	if _, ret := Get(ctx, cl.Key); ret != code.ProductLineNotFound {
		t.Fatalf("deleted custom line still there: %d", ret)
	}
	if lines := ChannelLineKeys(ctx); lines[fx.rtManual] != KindGeneric {
		t.Fatalf("manual channel back to auto: %v", lines[fx.rtManual])
	}

	// ---- 改内置线：名称、图标、隐藏；页面样式不能改、不能删 ----
	vn, vi := "云主机", "icons-product-4"
	if u, ret := Update(ctx, KindVM, SaveReq{Name: &vn, Icon: &vi}); ret != code.Success || u.Name != vn || u.Title != vn || u.Icon.Value != vi || !u.IconCustomized {
		t.Fatalf("rename builtin: %d %+v", ret, u)
	}
	empty := ""
	if u, ret := Update(ctx, KindVM, SaveReq{Icon: &empty}); ret != code.Success || u.IconCustomized || u.Icon.Value != "icons-product-1" || u.Name != vn {
		t.Fatalf("reset builtin icon: %d %+v", ret, u)
	}
	if _, ret := Update(ctx, KindVM, SaveReq{Kind: &gen}); ret != code.ProductLineKindInvalid {
		t.Fatalf("change builtin kind: %d", ret)
	}
	badIcon := "javascript:alert(1)"
	if _, ret := Update(ctx, KindVM, SaveReq{Icon: &badIcon}); ret != code.ProductLineIconInvalid {
		t.Fatalf("bad icon: %d", ret)
	}
	if ret := Delete(ctx, KindVM); ret != code.ProductLineFixedUndeletable {
		t.Fatalf("delete builtin: %d", ret)
	}
	hide := false
	if _, ret := Update(ctx, KindVM, SaveReq{Visible: &hide}); ret != code.Success {
		t.Fatalf("hide builtin: %d", ret)
	}
	if find(List(ctx, fx.tenant), KindVM) != nil {
		t.Fatal("hidden builtin line must not show")
	}
	// 裸金属：业务线自己设成显示后以它为准（不再看 2.5 渠道的隐藏）
	show := true
	if _, ret := Update(ctx, KindBaremetal, SaveReq{Visible: &show}); ret != code.Success {
		t.Fatalf("show baremetal: %d", ret)
	}
	if b := find(List(ctx, 0), KindBaremetal); b == nil || b.Kind != KindBaremetal || b.Name != "裸金属" {
		t.Fatalf("baremetal shown: %+v", b)
	}

	// ---- 固定线：能改名、隐藏，不能改种类、不能删 ----
	mn := "企业邮箱（新）"
	if d, ret := Update(ctx, "mail", SaveReq{Name: &mn}); ret != code.Success || d.Name != mn || d.Title != mn {
		t.Fatalf("rename fixed: %d %+v", ret, d)
	}
	vmk := KindVM
	if _, ret := Update(ctx, "mail", SaveReq{Kind: &vmk}); ret != code.ProductLineKindInvalid {
		t.Fatalf("change fixed kind: %d", ret)
	}
	if ret := Delete(ctx, "mail"); ret != code.ProductLineFixedUndeletable {
		t.Fatalf("delete fixed: %d", ret)
	}
	if _, ret := Update(ctx, "rt-1", SaveReq{Name: &mn}); ret != code.ProductLineNotFound {
		t.Fatalf("old rt line key must be gone: %d", ret)
	}
	if ret := Delete(ctx, "no_such"); ret != code.ProductLineNotFound {
		t.Fatalf("delete unknown: %d", ret)
	}
}
