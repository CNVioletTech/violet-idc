package service_instance_service

// 2.6.0.0 #10 / #11：后台实例列表的「上游到期」和筛选叠加。
//
//   - 读到上游到期的地方都记一笔：续费同步前读（RenewerUntil）、拉取信息（Describe / 退回 QueryStatus）、开通回来带的；
//   - 管理端列表 / 详情带 5 个字段，客户端不带；「上游先到期」= 本地到期比上游晚 1 分钟以上、实例没终止；
//   - 筛选：upstream_first、product_id、user_id、IP、线路一起 AND 叠加（以前带了 IP 会悄悄丢掉 product_id）。
//
// 需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

// adminList 管理端列表，带 query（主机筛选走 query）。
func adminList(t *testing.T, req *service_instance.AdminListServiceInstanceReq, query string) *service_instance.AdminListServiceInstanceResp {
	t.Helper()
	c := app.NewContext(1)
	if query != "" {
		c.Request.SetRequestURI("/api/v1/admin/service-instances?" + query)
	}
	if req.Page == 0 {
		req.Page, req.Limit = 1, 50
	}
	resp, rc := Get().AdminListServiceInstance(context.Background(), c, req)
	if rc != code.Success || resp == nil {
		t.Fatalf("admin list: rc=%d", rc)
	}
	return resp
}

func listIDs(resp *service_instance.AdminListServiceInstanceResp) map[int64]*service_instance.ServiceInstanceInfo {
	out := map[int64]*service_instance.ServiceInstanceInfo{}
	for _, it := range resp.List {
		out[it.Id] = it
	}
	return out
}

func TestAdminListUpstreamExpiry(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool
	local := time.Now().Add(30 * 24 * time.Hour).Truncate(time.Second)
	newInst := func(name string, status int16) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, expires_at)
			VALUES ($1, $2, $3, '{}'::jsonb, $4, 'prepaid', $5) RETURNING id`, fx.tenantId, fx.productId, name, status, local).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(context.Background(), `DELETE FROM service_instance_upstream_expiry WHERE service_instance_id = $1`, id)
			_, _ = pool.Exec(context.Background(), `DELETE FROM service_instances WHERE id = $1`, id)
		})
		return id
	}
	early := newInst("up-early", repo.ServiceInstanceStatusActive)      // 上游早 10 天：上游先到期
	later := newInst("up-later", repo.ServiceInstanceStatusActive)      // 上游晚半小时（V10 实测常态）
	grace := newInst("up-grace", repo.ServiceInstanceStatusSuspended)   // 上游只早 30 秒：秒级取整，不算
	ended := newInst("up-ended", repo.ServiceInstanceStatusTerminated)  // 已终止：不提示
	noexp := newInst("up-noexpiry", repo.ServiceInstanceStatusActive)   // 上游不按到期管
	expired := newInst("up-expired", repo.ServiceInstanceStatusExpired) // 本地已过期但上游更早：照样算上游先到期
	none := fx.instanceId                                               // 没有上游

	RecordUpstreamExpiry(ctx, early, &plugin.UpstreamExpiry{At: local.Add(-10 * 24 * time.Hour)}, entity.UpstreamExpiryFromPull)
	RecordUpstreamExpiry(ctx, later, &plugin.UpstreamExpiry{At: local.Add(30 * time.Minute)}, entity.UpstreamExpiryFromRenewSync)
	RecordUpstreamExpiry(ctx, grace, &plugin.UpstreamExpiry{At: local.Add(-30 * time.Second)}, entity.UpstreamExpiryFromPull)
	RecordUpstreamExpiry(ctx, ended, &plugin.UpstreamExpiry{At: local.Add(-10 * 24 * time.Hour)}, entity.UpstreamExpiryFromPull)
	RecordUpstreamExpiry(ctx, noexp, &plugin.UpstreamExpiry{NoExpiry: true}, entity.UpstreamExpiryFromStatus)
	RecordUpstreamExpiry(ctx, expired, &plugin.UpstreamExpiry{At: local.Add(-time.Hour)}, entity.UpstreamExpiryFromProvision)
	// 没读到（nil）不动：不能把上一次的冲掉
	RecordUpstreamExpiry(ctx, early, nil, entity.UpstreamExpiryFromPull)

	tid := fx.tenantId
	all := listIDs(adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid}, ""))
	if len(all) != 7 {
		t.Fatalf("租户下应有 7 台，得到 %d", len(all))
	}
	e := all[early]
	if !e.UpstreamFirst || e.UpstreamExpireAt != formatTime(local.Add(-10*24*time.Hour)) || e.UpstreamExpireReadAt == "" ||
		e.UpstreamExpireSource != entity.UpstreamExpiryFromPull || e.UpstreamNoExpiry {
		t.Fatalf("上游早 10 天应标上游先到期、带到期和读取时间: %+v", e)
	}
	if l := all[later]; l.UpstreamFirst || l.UpstreamExpireAt == "" || l.UpstreamExpireSource != entity.UpstreamExpiryFromRenewSync {
		t.Fatalf("上游比本地晚不应标红: %+v", l)
	}
	if all[grace].UpstreamFirst || all[ended].UpstreamFirst {
		t.Fatalf("早 30 秒、已终止的不应标红: grace=%v ended=%v", all[grace].UpstreamFirst, all[ended].UpstreamFirst)
	}
	if n := all[noexp]; !n.UpstreamNoExpiry || n.UpstreamExpireAt != "" || n.UpstreamFirst || n.UpstreamExpireReadAt == "" {
		t.Fatalf("上游不按到期管: %+v", n)
	}
	if !all[expired].UpstreamFirst {
		t.Fatal("本地已过期、上游更早，也算上游先到期")
	}
	if n := all[none]; n.UpstreamExpireAt != "" || n.UpstreamExpireReadAt != "" || n.UpstreamFirst || n.UpstreamNoExpiry || n.UpstreamExpireSource != "" {
		t.Fatalf("没有上游的实例这几个字段应为空: %+v", n)
	}

	// 筛「上游先到期」：只剩 early、expired，和 status / product_id 叠加
	yes := true
	first := listIDs(adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid, UpstreamFirst: &yes}, ""))
	if len(first) != 2 || first[early] == nil || first[expired] == nil {
		t.Fatalf("上游先到期筛选应只剩 2 台: %v", keys(first))
	}
	active := int32(repo.ServiceInstanceStatusActive)
	pid := fx.productId
	if got := listIDs(adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid, UpstreamFirst: &yes, Status: &active, ProductId: &pid}, "")); len(got) != 1 || got[early] == nil {
		t.Fatalf("上游先到期 + 运行中 + 商品应只剩 early: %v", keys(got))
	}
	no := false
	if got := adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid, UpstreamFirst: &no}, ""); got.Count != 7 {
		t.Fatalf("upstream_first=false 不筛: %d", got.Count)
	}

	// 再读一次（续费同步后上游续上了）：整行覆盖，不再标红
	RecordUpstreamExpiry(ctx, early, &plugin.UpstreamExpiry{At: local.Add(time.Hour)}, entity.UpstreamExpiryFromRenewSync)
	// 详情同口径
	info, rc := Get().AdminGetServiceInstance(ctx, app.NewContext(1), &service_instance.AdminGetServiceInstanceReq{Id: early})
	if rc != code.Success || info.UpstreamFirst || info.UpstreamExpireAt != formatTime(local.Add(time.Hour)) || info.UpstreamExpireSource != entity.UpstreamExpiryFromRenewSync {
		t.Fatalf("详情应是最新一次读到的: rc=%d %+v", rc, info)
	}
	info, _ = Get().AdminGetServiceInstance(ctx, app.NewContext(1), &service_instance.AdminGetServiceInstanceReq{Id: expired})
	if !info.UpstreamFirst {
		t.Fatalf("详情也要标上游先到期: %+v", info)
	}

	// 客户端看不到上游信息
	c := app.NewContext(1)
	c.Set("tenant_id", fx.tenantId)
	cl, rc := Get().ListServiceInstance(ctx, c, &service_instance.ListServiceInstanceReq{Page: 1, Limit: 50})
	if rc != code.Success {
		t.Fatalf("客户端列表: %d", rc)
	}
	for _, it := range cl.List {
		if it.UpstreamExpireAt != "" || it.UpstreamExpireReadAt != "" || it.UpstreamFirst || it.UpstreamNoExpiry || it.UpstreamExpireSource != "" {
			t.Fatalf("客户端列表不应带上游到期: %+v", it)
		}
	}
}

func keys(m map[int64]*service_instance.ServiceInstanceInfo) []int64 {
	out := []int64{}
	for k := range m {
		out = append(out, k)
	}
	return out
}

// 筛选叠加：商品列表「在用」链过来带 product_id，再按 IP / 线路 / 用户 ID 搜，条件要一起生效。
func TestAdminListFiltersCombine(t *testing.T) {
	fx := setupFixture(t, repo.ServiceInstanceStatusActive)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprintf("%d", time.Now().UnixNano())

	var p2 int64
	if err := pool.QueryRow(ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($1, $2, '筛选测试商品二', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, fx.categoryId, fx.resourceTypeId, "flt-p2-"+sfx).Scan(&p2); err != nil {
		t.Fatal(err)
	}
	var other int64
	if err := pool.QueryRow(ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type)
		VALUES ($1, $2, 'flt-other', '{}'::jsonb, 1, 'prepaid') RETURNING id`, fx.tenantId, p2).Scan(&other); err != nil {
		t.Fatal(err)
	}
	routeID := time.Now().UnixNano() % 1000000000
	for _, id := range []int64{fx.instanceId, other} {
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, main_ip) VALUES ($1, 'manual', '192.0.2.77')`, id); err != nil {
			t.Fatal(err)
		}
		if _, err := pool.Exec(ctx, `INSERT INTO service_instance_routes (service_instance_id, route_id) VALUES ($1, $2)`, id, routeID); err != nil {
			t.Fatal(err)
		}
	}
	defer func() {
		ctx := context.Background()
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_routes WHERE service_instance_id = ANY($1)`, []int64{fx.instanceId, other})
		_, _ = pool.Exec(ctx, `DELETE FROM service_instance_hosts WHERE service_instance_id = ANY($1)`, []int64{fx.instanceId, other})
		_, _ = pool.Exec(ctx, `DELETE FROM service_instances WHERE id = $1`, other)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, p2)
	}()

	tid := fx.tenantId
	pid := fx.productId
	// 只按 IP：两台都在
	if got := listIDs(adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid}, "ip=192.0.2.77")); len(got) != 2 {
		t.Fatalf("按 IP 应有 2 台: %v", keys(got))
	}
	// IP + 商品：以前 product_id 被丢掉，两台都回来
	resp := adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid, ProductId: &pid}, "ip=192.0.2.77")
	if got := listIDs(resp); len(got) != 1 || got[fx.instanceId] == nil || resp.Count != 1 {
		t.Fatalf("IP + 商品应只剩 1 台: %v count=%d", keys(got), resp.Count)
	}
	if resp.FilterProductName != "si_t_product" {
		t.Fatalf("带 product_id 应回商品名: %q", resp.FilterProductName)
	}
	// 线路 + IP + 商品：以前线路分支不认 IP，IP 分支不认线路
	if got := listIDs(adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid, RouteId: &routeID, ProductId: &p2}, "ip=192.0.2.77")); len(got) != 1 || got[other] == nil {
		t.Fatalf("线路 + IP + 商品二应只剩 other: %v", keys(got))
	}
	// 线路 + 名称
	name := "flt-other"
	if got := listIDs(adminList(t, &service_instance.AdminListServiceInstanceReq{RouteId: &routeID, Name: &name}, "")); len(got) != 1 || got[other] == nil {
		t.Fatalf("线路 + 名称应只剩 other: %v", keys(got))
	}
	// 计费类型（以前是死参数）：1 包周期 → prepaid；2 按量没有；认不出的值返回空集
	for bt, want := range map[int32]int{1: 2, 2: 0, 9: 0} {
		b := bt
		if r := adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid, BillingType: &b}, ""); len(r.List) != want || int(r.Count) != want {
			t.Fatalf("billing_type=%d 应有 %d 台，得到 %d", bt, want, r.Count)
		}
	}
	// 按用户 ID：反查租户；行里带 user_id（「租户」列下面的 ID n）
	uid := fx.userId
	got := listIDs(adminList(t, &service_instance.AdminListServiceInstanceReq{UserId: &uid}, "ip=192.0.2.77"))
	if len(got) != 2 || got[other].UserId != fx.userId || got[other].TenantId != fx.tenantId || got[other].TenantName == "" {
		t.Fatalf("按用户 ID 应有 2 台并带 user_id: %v %+v", keys(got), got[other])
	}
	for _, bad := range []int64{-1, fx.userId + 100000000} {
		b := bad
		if r := adminList(t, &service_instance.AdminListServiceInstanceReq{UserId: &b}, ""); len(r.List) != 0 || r.Count != 0 {
			t.Fatalf("user_id=%d 查不到应返回空集而不是全量: %d", bad, r.Count)
		}
	}
	// 商品删了（软删）：筛选标签照样有名字；没带 product_id 不回
	if _, err := pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, p2); err != nil {
		t.Fatal(err)
	}
	if r := adminList(t, &service_instance.AdminListServiceInstanceReq{ProductId: &p2}, ""); r.FilterProductName != "筛选测试商品二" || r.Count != 1 {
		t.Fatalf("已删除商品也要回名字: %q count=%d", r.FilterProductName, r.Count)
	}
	if r := adminList(t, &service_instance.AdminListServiceInstanceReq{TenantId: &tid}, ""); r.FilterProductName != "" {
		t.Fatalf("没带 product_id 不该回商品名: %q", r.FilterProductName)
	}
	missing := int64(999999999)
	if r := adminList(t, &service_instance.AdminListServiceInstanceReq{ProductId: &missing}, ""); r.FilterProductName != "" || r.Count != 0 {
		t.Fatalf("不存在的商品: %q count=%d", r.FilterProductName, r.Count)
	}
}

// ---- 渠道读到上游到期时记下来 ----

const expiryFakeName = "lcfexpiryfake"
const expiryStatusFakeName = "lcfexpirystatusfake"

var (
	expiryMu  sync.Mutex
	expiryNow = map[string]*plugin.UpstreamExpiry{} // 假上游的到期（按上游实例 ID）
)

func fakeExpiryOf(ext string) *plugin.UpstreamExpiry {
	expiryMu.Lock()
	defer expiryMu.Unlock()
	if e := expiryNow[ext]; e != nil {
		c := *e
		return &c
	}
	return nil
}

// expiryFake 有 Describe 的转售渠道（像魔方 V10 / 老财务）：开通回来不带到期，拉取信息带。
type expiryFake struct{ cfg map[string]string }

func (*expiryFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: expiryFakeName, Type: plugin.TypeProvisioner, Title: "测试上游到期渠道", Version: "0"}
}
func (*expiryFake) WithConfig(cfg map[string]string) plugin.Plugin { return &expiryFake{cfg: cfg} }
func (*expiryFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "exp-" + req.InstanceNo, Status: "active"}, nil
}
func (*expiryFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*expiryFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*expiryFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*expiryFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*expiryFake) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running"}, nil
}
func (*expiryFake) Describe(_ context.Context, ref plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	return &plugin.InstanceInfo{PowerStatus: plugin.PowerOn, UpstreamExpiry: fakeExpiryOf(ref.ExternalID)}, nil
}

// expiryStatusFake 没有 Describe 的转售渠道（像 Smart 对接 Smart）：开通回来带到期，拉取信息退回 QueryStatus 也带。
type expiryStatusFake struct{ cfg map[string]string }

func (*expiryStatusFake) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: expiryStatusFakeName, Type: plugin.TypeProvisioner, Title: "测试上游到期渠道（只查状态）", Version: "0"}
}
func (*expiryStatusFake) WithConfig(cfg map[string]string) plugin.Plugin {
	return &expiryStatusFake{cfg: cfg}
}
func (*expiryStatusFake) Provision(_ context.Context, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return &plugin.ProvisionResult{ExternalID: "exps-" + req.InstanceNo, Status: "active",
		UpstreamExpiry: &plugin.UpstreamExpiry{At: time.Date(2030, 1, 2, 3, 4, 5, 0, time.Local)}}, nil
}
func (*expiryStatusFake) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*expiryStatusFake) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*expiryStatusFake) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*expiryStatusFake) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*expiryStatusFake) QueryStatus(_ context.Context, ref plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{Status: "running", UpstreamExpiry: fakeExpiryOf(ref.ExternalID)}, nil
}

func init() {
	plugin.Register(&expiryFake{})
	plugin.Register(&expiryStatusFake{})
}

type expiryRow struct {
	at       *time.Time
	noExpiry bool
	source   string
	readAt   time.Time
}

func readExpiryRow(t *testing.T, siID int64) *expiryRow {
	t.Helper()
	var r expiryRow
	err := globals.DB.Pool.QueryRow(context.Background(), `SELECT expires_at, no_expiry, source, read_at FROM service_instance_upstream_expiry WHERE service_instance_id = $1`,
		siID).Scan(&r.at, &r.noExpiry, &r.source, &r.readAt)
	if err != nil {
		return nil
	}
	return &r
}

func TestUpstreamExpiryRecordedFromChannels(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	for _, n := range []string{expiryFakeName, expiryStatusFakeName, untilFakeName} {
		f.enablePlugin(n)
	}
	untilReadErr.Store(false)
	untilNeedsMan.Store(false)
	cleanupExpiry := func(pid int64) {
		f.cleanup = append(f.cleanup, func() {
			_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM service_instance_upstream_expiry WHERE service_instance_id IN (SELECT id FROM service_instances WHERE product_id = $1)`, pid)
		})
	}

	// 1. 有 Describe 的渠道：开通时补的 Describe 带了就记（provision），之后「拉取信息」覆盖（pull）
	pd := f.product(expiryFakeName, f.endpoint(expiryFakeName, true))
	cleanupExpiry(pd)
	a := f.buyActive(pd)
	if r := readExpiryRow(t, a.Id); r != nil {
		t.Fatalf("上游还没给到期时不该有记录: %+v", r)
	}
	ext := GetHost(ctx, a.Id).ExternalId
	due := time.Time(a.ExpiresAt).Add(-72 * time.Hour).Truncate(time.Second)
	expiryMu.Lock()
	expiryNow[ext] = &plugin.UpstreamExpiry{At: due}
	expiryMu.Unlock()
	if err := SyncHost(ctx, a); err != nil {
		t.Fatal(err)
	}
	r := readExpiryRow(t, a.Id)
	if r == nil || r.at == nil || !r.at.Equal(due) || r.source != entity.UpstreamExpiryFromPull || r.noExpiry {
		t.Fatalf("拉取信息应记下上游到期: %+v", r)
	}
	info, _ := Get().AdminGetServiceInstance(ctx, app.NewContext(1), &service_instance.AdminGetServiceInstanceReq{Id: a.Id})
	if !info.UpstreamFirst || info.UpstreamExpireAt != formatTime(due) {
		t.Fatalf("上游比本地早 3 天应标红: %+v", info)
	}
	// 上游改成不按到期管
	expiryMu.Lock()
	expiryNow[ext] = &plugin.UpstreamExpiry{NoExpiry: true}
	expiryMu.Unlock()
	_ = SyncHost(ctx, a)
	if r := readExpiryRow(t, a.Id); r == nil || r.at != nil || !r.noExpiry {
		t.Fatalf("上游不按到期管应覆盖成 no_expiry: %+v", r)
	}
	// 这次没读到（nil）：保留上一次的，读取时间不动
	prev := readExpiryRow(t, a.Id)
	expiryMu.Lock()
	delete(expiryNow, ext)
	expiryMu.Unlock()
	_ = SyncHost(ctx, a)
	if r := readExpiryRow(t, a.Id); r == nil || !r.noExpiry || !r.readAt.Equal(prev.readAt) {
		t.Fatalf("没读到不该动记录: %+v prev=%+v", r, prev)
	}

	// 2. 没有 Describe 的渠道：开通回来带的记成 provision；拉取信息退回 QueryStatus 也记
	ps := f.product(expiryStatusFakeName, f.endpoint(expiryStatusFakeName, true))
	cleanupExpiry(ps)
	b := f.buyActive(ps)
	if r := readExpiryRow(t, b.Id); r == nil || r.at == nil || !r.at.Equal(time.Date(2030, 1, 2, 3, 4, 5, 0, time.Local)) || r.source != entity.UpstreamExpiryFromProvision {
		t.Fatalf("开通回来带的到期应记下: %+v", r)
	}
	extB := GetHost(ctx, b.Id).ExternalId
	dueB := time.Time(b.ExpiresAt).Add(time.Hour).Truncate(time.Second)
	expiryMu.Lock()
	expiryNow[extB] = &plugin.UpstreamExpiry{At: dueB}
	expiryMu.Unlock()
	if err := SyncHost(ctx, b); err != nil {
		t.Fatal(err)
	}
	if r := readExpiryRow(t, b.Id); r == nil || r.at == nil || !r.at.Equal(dueB) || r.source != entity.UpstreamExpiryFromPull {
		t.Fatalf("退回 QueryStatus 的拉取信息也要记: %+v", r)
	}
	// 查远端状态带的（status）
	dueB2 := dueB.Add(24 * time.Hour)
	expiryMu.Lock()
	expiryNow[extB] = &plugin.UpstreamExpiry{At: dueB2}
	expiryMu.Unlock()
	if _, rc := RemoteStatusOf(ctx, b); rc != code.Success {
		t.Fatalf("查远端状态: %d", rc)
	}
	if r := readExpiryRow(t, b.Id); r == nil || r.at == nil || !r.at.Equal(dueB2) || r.source != entity.UpstreamExpiryFromStatus {
		t.Fatalf("查远端状态带的到期要记: %+v", r)
	}

	// 3. 续费同步前读到的：上游落后，续了以后记续之后的到期（renew_sync），不再标红
	pu := f.product(untilFakeName, f.endpoint(untilFakeName, true))
	cleanupExpiry(pu)
	c := f.buyActive(pu)
	extC := GetHost(ctx, c.Id).ExternalId
	untilMu.Lock()
	untilExpiry[extC] = time.Time(c.ExpiresAt)
	untilMu.Unlock()
	periods := int32(1)
	if _, rc := Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: c.Id, Periods: &periods}); rc != code.Success {
		t.Fatalf("手工续费: %d", rc)
	}
	untilMu.Lock()
	upNow := untilExpiry[extC]
	untilMu.Unlock()
	r = readExpiryRow(t, c.Id)
	if r == nil || r.at == nil || !r.at.Equal(upNow) || r.source != entity.UpstreamExpiryFromRenewSync {
		t.Fatalf("续费同步应记续之后的上游到期 %v: %+v", upNow, r)
	}
	info, _ = Get().AdminGetServiceInstance(ctx, app.NewContext(1), &service_instance.AdminGetServiceInstanceReq{Id: c.Id})
	if info.UpstreamFirst || info.UpstreamExpireSource != entity.UpstreamExpiryFromRenewSync {
		t.Fatalf("续上以后不应标红: %+v", info)
	}
	// 续费同步读不到（网络）：不动记录
	prev = readExpiryRow(t, c.Id)
	untilReadErr.Store(true)
	defer untilReadErr.Store(false)
	_, _ = Get().AdminRenewServiceInstance(ctx, app.NewContext(0), &service_instance.AdminRenewServiceInstanceReq{Id: c.Id, Periods: &periods})
	if r := readExpiryRow(t, c.Id); r == nil || !r.readAt.Equal(prev.readAt) {
		t.Fatalf("读不到上游到期时不该动记录: %+v prev=%+v", r, prev)
	}

	// 4. 续费结果直接记：上游不按到期管 / 已经够了（只有 UpstreamBefore 也认）
	noteRenewOutcome(ctx, c.Id, &plugin.RenewOutcome{NoExpiry: true})
	if r := readExpiryRow(t, c.Id); r == nil || !r.noExpiry || r.at != nil {
		t.Fatalf("续费同步说上游不按到期管: %+v", r)
	}
	before := time.Date(2031, 5, 6, 7, 8, 9, 0, time.Local)
	noteRenewOutcome(ctx, c.Id, &plugin.RenewOutcome{UpstreamBefore: before})
	if r := readExpiryRow(t, c.Id); r == nil || r.at == nil || !r.at.Equal(before) {
		t.Fatalf("只有续之前的到期也要记: %+v", r)
	}
}
