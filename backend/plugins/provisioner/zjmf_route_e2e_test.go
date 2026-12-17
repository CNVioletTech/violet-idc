package provisioner

// 验收 7（第三步一期）：魔方 V10 商品「从规格生成线路」后下单，上游收到的线路（config_options[line_id]）
// 和客户所选的线路一致。走的是真实链路：迁移小工具生成线路并勾进可售范围 → 客户下单选线路 → 记已付款 →
// 开通任务 → zjmf 插件向（模拟的）上游加购。需要真实 PostgreSQL 和本机回环（模拟上游是 httptest），
// 连不上库就跳过。

import (
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/biz/service/route_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestZJMFRouteFromSpecsOrderReachesUpstream(t *testing.T) {
	f := routefix.New(t)
	if err := globals.InitPluginManager(f.Ctx); err != nil {
		t.Skipf("skip: 插件管理器初始化失败: %v", err)
	}
	if !globals.PluginManager.IsEnabled("zjmf") {
		if err := globals.PluginManager.SetEnabled(f.Ctx, "zjmf", true); err != nil {
			t.Skipf("skip: 启用 zjmf 插件失败: %v", err)
		}
		t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(f.Ctx, "zjmf", false) })
	}
	fz, srv := newFakeZJMF(t)
	defer srv.Close()
	raw, _ := sonic.MarshalString(zjmfTestConfig(srv.URL, false))
	ep := f.ID(`INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled) VALUES ('zjmf', $1, $2::jsonb, true) RETURNING id`,
		"V10 模拟上游-"+f.Sfx, raw)
	f.Later(fmt.Sprintf(`DELETE FROM provisioner_endpoints WHERE id = %d`, ep))

	uid, tid := f.Tenant("v10e2e")
	zone := f.Zone(f.Region("香港"), "香港一区", 0)
	p := f.Product("zjmf", map[string]any{"endpoint_id": ep, "upstream_product_id": "1",
		"config_options": `{"cycle":"monthly"}`, "spec_map": `{"cpu":"cpu","line_id":"line_id"}`}, "10.00")
	f.SelectSpec(p, "line_id", "58", "59")
	f.SelectSpec(p, "cpu", "2")
	f.Later(fmt.Sprintf(`DELETE FROM routes WHERE code LIKE 'v10-p%d-%%'`, p))

	// 1. 从规格生成线路（预览 → 带 token 写入），两条都勾进可售范围
	pv, fl := route_service.PreviewFromSpecs(f.Ctx, p, route_service.FromSpecsInput{ZoneID: zone})
	if fl != nil || len(pv.Items) != 2 || !pv.ScopeOK {
		t.Fatalf("预览: %+v %+v", pv, fl)
	}
	res, fl := route_service.ApplyFromSpecs(f.Ctx, p, route_service.FromSpecsInput{ZoneID: zone, Token: pv.Token})
	if fl != nil || len(res.Created) != 2 {
		t.Fatalf("生成线路: %+v %+v", res, fl)
	}
	var r59 int64
	for _, id := range res.Created {
		if in, _ := route_policy.Load(f.Ctx, id); in != nil && in.UpstreamParams["line_id"] == "59" {
			r59 = id
		}
	}
	if r59 == 0 {
		t.Fatal("没生成 line_id=59 的线路")
	}

	// 2. 客户在选购页选了「line_id-59」这条线路下单（规格里只选 CPU，line_id 由线路注入）
	specs, _ := structpb.NewStruct(map[string]any{"cpu": "2"})
	cycle := int32(1)
	resp, rc := order_service.Get().CreateOrder(f.Ctx, f.Req(uid, tid), &order.CreateOrderReq{ProductId: p, RouteId: &r59,
		Specs: specs, BillingType: 1, BillingCycle: &cycle})
	if rc != code.OrderSuccess {
		t.Fatalf("下单失败 %d", rc)
	}
	if !repo.NewOrderRepo().MarkPaid(f.Ctx, resp.OrderId, "balance", resp.PayableAmount) {
		t.Fatal("记已付款失败")
	}
	if err := service_instance_service.ProvisionFromOrder(f.Ctx, resp.OrderId); err != nil {
		t.Fatalf("开通: %v", err)
	}
	var si int64
	_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT service_instance_id FROM order_items WHERE order_id = $1`, resp.OrderId).Scan(&si)
	if route_policy.InstanceRouteID(f.Ctx, si) != r59 {
		t.Fatalf("实例 %d 应归线路 %d", si, r59)
	}

	// 3. 等开通任务向上游加购
	deadline := time.Now().Add(20 * time.Second)
	for time.Now().Before(deadline) {
		fz.mu.Lock()
		n := len(fz.cartForms)
		fz.mu.Unlock()
		if n > 0 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	fz.mu.Lock()
	defer fz.mu.Unlock()
	if len(fz.cartForms) == 0 {
		var st, lastErr string
		_ = globals.DB.Pool.QueryRow(f.Ctx, `SELECT status, COALESCE(last_error, '') FROM provision_tasks WHERE service_instance_id = $1 ORDER BY id DESC LIMIT 1`, si).Scan(&st, &lastErr)
		t.Fatalf("上游没收到加购请求（开通任务 %s：%s）；上游收到的调用：%v", st, lastErr, fz.calls)
	}
	got := fz.cartForms[len(fz.cartForms)-1]
	if got.Get("config_options[line_id]") != "59" {
		t.Fatalf("上游收到的线路应是所选线路的 59，得到 %q（完整表单 %s）", got.Get("config_options[line_id]"), got.Encode())
	}
	t.Logf("上游收到的加购表单：%s", got.Encode())
}
