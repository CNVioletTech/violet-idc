package delivery_service

// 交付模块的集成测试：真实 PostgreSQL（APP_DATABASE_URL）+ 模拟的魔方云 / PVE 服务端。
// 连不上库就跳过。全部数据带随机后缀，结束时清理。
//
// 覆盖：测试连接成功 / 失败并落通讯状态、定时探测认领、地域与可用区增删改、上游位置按插件
// 位置参数校验、可用区实名规则（覆盖优先、跟随全站）、镜像按接入点导入与开放可用区、影响面。
// 开通任务那组在 delivery_tasks_test.go（两个版本都跑）。

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/zone_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"

	"github.com/bytedance/sonic"
)

func fakeMofangSrv(t *testing.T) *httptest.Server {
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost && r.URL.Path == "/v1/login" {
			var b map[string]string
			_ = sonic.ConfigDefault.NewDecoder(r.Body).Decode(&b)
			if b["password"] != "right" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`"tok"`))
			return
		}
		if r.Method != http.MethodGet {
			t.Errorf("对上游只允许只读调用，收到 %s %s", r.Method, r.URL.Path)
		}
		switch r.URL.Path {
		case "/v1/areas":
			_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"香港"}]}`))
		case "/v1/nodes":
			_, _ = w.Write([]byte(`{"data":[{"id":10,"name":"HK-01"}]}`))
		case "/v1/node_images":
			_, _ = w.Write([]byte(`{"data":[{"id":1,"name":"Debian","image":[{"id":101,"name":"Debian 12 x64"}]},
				{"id":2,"name":"Windows","image":[{"id":201,"name":"Windows Server 2022"}]}]}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
}

func TestEndpointProbeAndImpact(t *testing.T) {
	f := setup(t)
	mf := fakeMofangSrv(t)
	defer mf.Close()
	pve := fakePVESrv(t)
	defer pve.Close()

	mfOK := f.endpoint("mofang", "魔方云-香港", map[string]string{"base_url": mf.URL, "username": "admin", "password": "right"})
	mfBad := f.endpoint("mofang", "魔方云-错密码", map[string]string{"base_url": mf.URL, "username": "admin", "password": "wrong"})
	pveOK := f.endpoint("proxmox", "PVE-广州", map[string]string{"api_url": pve.URL, "token_id": "root@pam!smart", "token_secret": "sec"})
	pveBad := f.endpoint("proxmox", "PVE-错令牌", map[string]string{"api_url": pve.URL, "token_id": "root@pam!smart", "token_secret": "nope"})

	for _, c := range []struct {
		id     int64
		ok     bool
		status string
	}{{mfOK, true, "ok"}, {mfBad, false, "error"}, {pveOK, true, "ok"}, {pveBad, false, "error"}} {
		r, fl := TestEndpoint(f.ctx, c.id)
		if fl != nil {
			t.Fatalf("接入点 %d 测试连接返回错误码 %d", c.id, fl.Code)
		}
		if r.OK != c.ok || r.Status != c.status || !r.Supported {
			t.Fatalf("接入点 %d：想要 ok=%v status=%s，得到 %+v", c.id, c.ok, c.status, r)
		}
		h := healthFor(f.ctx, []int64{c.id})[c.id]
		if h == nil || h.Status != c.status || h.LastSource != ProbeSourceManual || (c.ok && h.LastSuccessAt == "") {
			t.Fatalf("接入点 %d 通讯状态没落库或不对: %+v", c.id, h)
		}
		if !c.ok && (h.ConsecutiveFailures != 1 || h.LastError == "") {
			t.Fatalf("失败应记连续失败次数和错误: %+v", h)
		}
	}
	// 再失败一次，连续失败 +1；成功后清零
	_, _ = TestEndpoint(f.ctx, mfBad)
	if h := healthFor(f.ctx, []int64{mfBad})[mfBad]; h.ConsecutiveFailures != 2 {
		t.Fatalf("连续失败应为 2: %+v", h)
	}

	// 未保存的配置：掩码表示密钥没改，沿用库里的
	r, fl := TestConfig(f.ctx, "", map[string]string{"password": MaskValue}, mfOK)
	if fl != nil || !r.OK {
		t.Fatalf("掩码应沿用库里的密码: %+v %+v", r, fl)
	}
	r, fl = TestConfig(f.ctx, "mofang", map[string]string{"base_url": mf.URL, "username": "admin", "password": "wrong"}, 0)
	if fl != nil || r.OK {
		t.Fatalf("错密码的新配置应测出失败: %+v %+v", r, fl)
	}

	// 不支持探测的插件（manual 不是开通插件 → 报插件无效；这里用一个没实现探测的注册插件不现实，跳过）

	// 影响面：可用区 + 商品 + 实例
	rid, fl2 := CreateRegion(f.ctx, RegionInput{Name: ptr("中国香港" + f.sfx)})
	if fl2 != nil {
		t.Fatal(fl2)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM resource_domains WHERE id = %d`, rid))
	zid, fl2 := CreateZone(f.ctx, ZoneInput{RegionID: &rid, Name: ptr("香港一区"), EndpointID: &mfOK,
		UpstreamParams: &map[string]string{"region": "1", "node": "10"}, UpstreamLabels: map[string]string{"region": "香港", "node": "HK-01"}})
	if fl2 != nil {
		t.Fatalf("新建可用区失败: %+v", fl2)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM resource_domains WHERE id = %d`, zid), fmt.Sprintf(`DELETE FROM zone_settings WHERE zone_id = %d`, zid))
	crt := f.id(`INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, 'mf', 'mofang') RETURNING id`, "dlv-crt"+f.sfx)
	cat := f.id(`INSERT INTO product_categories (name, code) VALUES ('dlv', $1) RETURNING id`, "dlv-cat"+f.sfx)
	pid := f.id(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, provision_params, status)
		VALUES ($1, $2, '香港云 2C4G', $3, '["prepaid"]'::jsonb, jsonb_build_object('endpoint_id', $4::bigint, 'region', '1', 'node', '10'), 1) RETURNING id`,
		cat, crt, "dlv-p"+f.sfx, mfOK)
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM cloud_resource_types WHERE id = %d`, crt),
		fmt.Sprintf(`DELETE FROM product_categories WHERE id = %d`, cat), fmt.Sprintf(`DELETE FROM products WHERE id = %d`, pid))
	uid := f.id(`INSERT INTO users (username, password) VALUES ($1, 'x') RETURNING id`, "dlv-u"+f.sfx)
	tid := f.id(`INSERT INTO tenants (user_id, name) VALUES ($1, 'dlv') RETURNING id`, uid)
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM users WHERE id = %d`, uid), fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, tid))
	si := f.id(`INSERT INTO service_instances (tenant_id, product_id, domain_id, name, specs, billing_type, status, extra)
		VALUES ($1, $2, $3, 'SI-dlv', '{}'::jsonb, 'prepaid', 1, jsonb_build_object('endpoint_id', $4::bigint)) RETURNING id`, tid, pid, zid, mfOK)
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM service_instances WHERE id = %d`, si))

	imp, fl3 := EndpointImpact(f.ctx, mfOK)
	if fl3 != nil {
		t.Fatal(fl3)
	}
	if len(imp.Zones) != 1 || imp.Zones[0].ID != zid || len(imp.Products) != 1 || imp.OnSaleProducts != 1 || imp.ActiveInstances != 1 || imp.InstancesByStatus["1"] != 1 {
		t.Fatalf("影响面不对: %+v", imp)
	}
	// 可用区还有在用实例：不能删
	if fl := DeleteZone(f.ctx, zid); fl == nil || fl.Code != code.ZoneInUse {
		t.Fatalf("有在用实例的可用区不应能删: %+v", fl)
	}
	// 接入点列表的附加字段
	ex := EndpointExtrasFor(f.ctx, []EndpointKey{{ID: mfOK, PluginName: "mofang", Config: map[string]string{"base_url": mf.URL}}})[mfOK]
	if ex.PluginTitle != "魔方云" || !ex.ProbeSupported || !ex.LocationSupported || !ex.ImageImportSupported || ex.Health == nil ||
		ex.Health.Status != "ok" || len(ex.Zones) != 1 || ex.APIURL != mf.URL {
		t.Fatalf("接入点列表附加字段不对: %+v health=%+v", ex, ex.Health)
	}

	// 定时探测：把四个都推到「到期」，跑一轮只探启用了插件的那些；紧接着再跑一轮，一个都不该重复
	f.exec(`UPDATE provisioner_endpoint_health SET last_probe_at = NOW() - interval '1 hour' WHERE endpoint_id = ANY($1)`, []int64{mfOK, mfBad, pveOK, pveBad})
	for _, n := range []string{"mofang", "proxmox"} {
		if !globals.PluginManager.IsEnabled(n) {
			if err := globals.PluginManager.SetEnabled(f.ctx, n, true); err != nil {
				t.Fatalf("启用插件 %s: %v", n, err)
			}
			name := n
			t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), name, false) })
		}
	}
	mine := []int64{mfOK, mfBad, pveOK, pveBad}
	n1 := runScheduledProbes(f.ctx, mine) // 只探本用例建的接入点，不碰库里别的
	n2 := runScheduledProbes(f.ctx, mine)
	if n1 != 4 || n2 != 0 {
		t.Fatalf("定时探测：第一轮应探 4 个（实际 %d），紧接着第二轮应为 0（实际 %d）", n1, n2)
	}
	if h := healthFor(f.ctx, []int64{pveOK})[pveOK]; h.LastSource != ProbeSourceSchedule || h.Status != "ok" {
		t.Fatalf("定时探测结果没落库: %+v", h)
	}
}

func TestZonesComplianceAndImages(t *testing.T) {
	f := setup(t)
	mf := fakeMofangSrv(t)
	defer mf.Close()
	pve := fakePVESrv(t)
	defer pve.Close()
	mfOK := f.endpoint("mofang", "魔方云-香港", map[string]string{"base_url": mf.URL, "username": "admin", "password": "right"})
	pveOK := f.endpoint("proxmox", "PVE-广州", map[string]string{"api_url": pve.URL, "token_id": "root@pam!smart", "token_secret": "sec"})

	rid, fl := CreateRegion(f.ctx, RegionInput{Name: ptr("中国香港" + f.sfx)})
	if fl != nil {
		t.Fatal(fl)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM resource_domains WHERE id = %d`, rid))
	mk := func(name string, in ZoneInput) int64 {
		in.RegionID, in.Name = &rid, ptr(name)
		id, fl := CreateZone(f.ctx, in)
		if fl != nil {
			t.Fatalf("新建可用区 %s: %+v", name, fl)
		}
		f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM resource_domains WHERE id = %d`, id),
			fmt.Sprintf(`DELETE FROM zone_settings WHERE zone_id = %d`, id), fmt.Sprintf(`DELETE FROM os_image_zones WHERE zone_id = %d`, id))
		return id
	}
	on := entity.ZonePolicyOn
	zoneA := mk("香港一区", ZoneInput{EndpointID: &mfOK, UpstreamParams: &map[string]string{"region": "1", "node": "10"},
		RealnamePolicy: &on, MaxPurchaseYears: iptr(3), Address: ptr("将军澳 xx 机房")})
	zoneB := mk("香港二区", ZoneInput{EndpointID: &mfOK, UpstreamParams: &map[string]string{"region": "1"}})
	zoneC := mk("广州一区", ZoneInput{EndpointID: &pveOK, UpstreamParams: &map[string]string{"node": "pve1"}})

	// 上游位置的键必须是插件标了可用区级位置的参数
	if _, fl := CreateZone(f.ctx, ZoneInput{RegionID: &rid, Name: ptr("错键"), EndpointID: &mfOK,
		UpstreamParams: &map[string]string{"template": "1"}}); fl == nil || fl.Code != code.ZoneUpstreamInvalid {
		t.Fatalf("非位置参数应被拒: %+v", fl)
	}
	// 没绑接入点不能填上游位置
	if _, fl := CreateZone(f.ctx, ZoneInput{RegionID: &rid, Name: ptr("无接入点"), UpstreamParams: &map[string]string{"node": "1"}}); fl == nil {
		t.Fatal("没绑接入点却填了上游位置，应被拒")
	}
	// 候选：魔方云 region → node
	loc, fl := UpstreamLocations(f.ctx, mfOK, "", nil)
	if fl != nil || !loc.Supported || len(loc.Fields) != 2 || loc.Fields[1].Key != "node" || loc.Fields[1].DependsOn[0] != "region" {
		t.Fatalf("候选字段不对: %+v %+v", loc, fl)
	}
	loc, fl = UpstreamLocations(f.ctx, mfOK, "node", map[string]string{"region": "1", "junk": "x"})
	if fl != nil || len(loc.List) != 1 || loc.List[0].Value != "10" {
		t.Fatalf("节点候选不对: %+v %+v", loc, fl)
	}
	if _, fl = UpstreamLocations(f.ctx, mfOK, "template", nil); fl == nil || fl.Code != code.EndpointLocationUnsupported {
		t.Fatalf("非位置键应报不支持: %+v", fl)
	}

	// 详情、列表、树
	z, g, fl := GetZone(f.ctx, zoneA)
	if fl != nil || z.RegionID != rid || z.EndpointTitle == "" || z.UpstreamParams["node"] != "10" || z.MaxPurchaseYears != 3 ||
		!z.Compliance.RealName.Required || z.Compliance.RealName.Source != "zone" {
		t.Fatalf("可用区详情不对: %+v", z)
	}
	if g.RealName || g.ICP || g.IPWhitelist {
		t.Fatalf("全站合规开关出厂应为关: %+v", g)
	}
	regions, _, fl := ListRegions(f.ctx)
	found := false
	for _, r := range regions {
		if r.ID == rid {
			found = len(r.Zones) == 3
		}
	}
	if fl != nil || !found {
		t.Fatalf("地域树里应有 3 个可用区")
	}

	// 实名规则：A 单独打开 → 未实名拦、已实名放；B、C 跟随全站（关）→ 不拦
	gate := zone_policy.RealNameGateEnabled()
	if gate != edition.DeliveryHas(edition.DeliveryRealNameGate) || !gate {
		t.Fatalf("商业版下单实名检查应生效")
	}
	if !zone_policy.RealNameBlocked(f.ctx, zoneA, 0) || zone_policy.RealNameBlocked(f.ctx, zoneA, 1) {
		t.Fatal("A 区：未实名应拦、已实名应放")
	}
	if zone_policy.RealNameBlocked(f.ctx, zoneB, 0) || zone_policy.RealNameBlocked(f.ctx, zoneC, 2) {
		t.Fatal("B、C 区跟随全站（关），不应拦")
	}
	// 全站打开后，跟随全局的 B 也拦；C 单独关掉就不拦
	f.exec(`INSERT INTO site_configs (config_key, config_value, value_type, config_group, label, sort, created_at, updated_at)
		VALUES ('compliance.realname_required', 'true', 'bool', 'features', '强制实名', 12, NOW(), NOW())
		ON CONFLICT (config_key) DO UPDATE SET config_value = 'true'`)
	defer f.exec(`UPDATE site_configs SET config_value = 'false' WHERE config_key = 'compliance.realname_required'`)
	off := entity.ZonePolicyOff
	if fl := UpdateZone(f.ctx, zoneC, ZoneInput{RealnamePolicy: &off}); fl != nil {
		t.Fatal(fl)
	}
	if !zone_policy.RealNameBlocked(f.ctx, zoneB, 0) || zone_policy.RealNameBlocked(f.ctx, zoneC, 0) {
		t.Fatal("全站打开：B 跟随应拦，C 单独关掉不应拦")
	}
	// 选购页接口：访客看不到 realname_satisfied，C 隐藏后不出现
	hidden := entity.ZoneStorefrontHidden
	if fl := UpdateZone(f.ctx, zoneC, ZoneInput{StorefrontStatus: &hidden}); fl != nil {
		t.Fatal(fl)
	}
	sf, fl := StorefrontZones(f.ctx, rid, 0, false)
	if fl != nil || len(sf) != 2 || !sf[0].Requirements.RealName || sf[0].RealNameSatisfied != nil {
		t.Fatalf("选购页可用区不对: %+v", sf)
	}

	// 镜像导入：魔方云按两个可用区的位置去列（node=10 / region=1 → 节点 10），去重后 2 个，开放给 A、B
	res, fl := ImportImages(f.ctx, mfOK, 20)
	if fl != nil || res.Listed != 2 || res.Created != 2 || len(res.ZoneIDs) != 2 {
		t.Fatalf("魔方云导入结果不对: %+v %+v", res, fl)
	}
	list, total, fl := ListImages(f.ctx, ImageFilter{EndpointID: mfOK})
	if fl != nil || total != 2 {
		t.Fatalf("应有 2 条镜像: %d %+v", total, fl)
	}
	for _, im := range list {
		wantUser, wantPort := "root", 22
		if strings.Contains(im.Name, "Windows") {
			wantUser, wantPort = "administrator", 3389
		}
		if im.DefaultUsername != wantUser || im.DefaultPort != wantPort || im.SystemDiskGb != 20 || len(im.Zones) != 2 || im.CategoryName == "" {
			t.Fatalf("镜像默认值 / 开放范围不对: %+v", im)
		}
	}
	again, fl := ImportImages(f.ctx, mfOK, 40)
	if fl != nil || again.Created != 0 || again.Existing != 2 {
		t.Fatalf("重复导入不应新建: %+v", again)
	}
	// 逐条改开放范围、隐藏
	if fl := UpdateImage(f.ctx, list[0].Id, ImageInput{ZoneIDs: &[]int64{zoneA}, Name: ptr("Debian 12（推荐）")}); fl != nil {
		t.Fatal(fl)
	}
	if fl := SetImageVisible(f.ctx, list[0].Id, false); fl != nil {
		t.Fatal(fl)
	}
	onlyA, n, _ := ListImages(f.ctx, ImageFilter{ZoneID: zoneB, EndpointID: mfOK})
	if n != 1 || onlyA[0].Id == list[0].Id {
		t.Fatalf("改了开放范围后 B 区只剩 1 条: %d", n)
	}
	vis := false
	hiddenImgs, n, _ := ListImages(f.ctx, ImageFilter{Visible: &vis, EndpointID: mfOK})
	if n != 1 || hiddenImgs[0].Name != "Debian 12（推荐）" {
		t.Fatalf("隐藏筛选不对: %d", n)
	}
	if fl := UpdateImage(f.ctx, list[0].Id, ImageInput{ZoneIDs: &[]int64{rid}}); fl == nil || fl.Code != code.OsImageZoneInvalid {
		t.Fatalf("把地域当可用区开放应被拒: %+v", fl)
	}
	// PVE：镜像是集群级的，可用区 C 绑了它 → 开放给 C
	res, fl = ImportImages(f.ctx, pveOK, 30)
	if fl != nil || res.Created != 2 || len(res.ZoneIDs) != 1 || res.ZoneIDs[0] != zoneC {
		t.Fatalf("PVE 导入不对: %+v %+v", res, fl)
	}
	prev, fl := PreviewUpstreamImages(f.ctx, pveOK)
	if fl != nil || len(prev) != 2 || !prev[0].Imported {
		t.Fatalf("预览应标出已导入: %+v", prev)
	}
	if _, fl := ImportImages(f.ctx, pveOK, 0); fl == nil || fl.Code != code.OsImageDiskInvalid {
		t.Fatal("系统盘 0 应被拒")
	}
	cats, _ := ListCategories(f.ctx)
	names := map[string]bool{}
	for _, c := range cats {
		names[c.Name] = true
	}
	if !names["Debian"] || !names["Windows"] || !names["Rocky Linux"] {
		t.Fatalf("系统类别应自动建出 Debian / Windows / Rocky Linux: %v", names)
	}

	// 删除：地域下还有可用区不能删；可用区没实例能删，开放关系一起清
	if fl := DeleteRegion(f.ctx, rid); fl == nil || fl.Code != code.RegionHasZones {
		t.Fatalf("有可用区的地域不应能删: %+v", fl)
	}
	if fl := DeleteZone(f.ctx, zoneB); fl != nil {
		t.Fatal(fl)
	}
	var left int
	_ = globals.DB.Pool.QueryRow(f.ctx, `SELECT COUNT(*) FROM os_image_zones WHERE zone_id = $1`, zoneB).Scan(&left)
	if left != 0 {
		t.Fatal("删可用区应清掉镜像开放关系")
	}
}
