package zjmfcompat

import (
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/errdetail"

	"google.golang.org/protobuf/types/known/structpb"
)

// disableBackup 加一项已经停用、方案里也没有价的规格「备份」。
func disableBackup(s *supplierFx) {
	s.f.Exec(`INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, min_value, max_value, step, default_value, sort_order, status, created_at, updated_at)
		VALUES ($1, '备份', 'bak', 'number', '份', false, 0, 10, 1, '0', 9, 2, NOW(), NOW())`, s.Product)
}

func (s *supplierFx) snapshot(orderID int64) (snap string) {
	_ = globals.DB.Pool.QueryRow(s.f.Ctx, `SELECT COALESCE(string_agg(specs_snapshot::text, ' '), '') FROM order_items WHERE order_id = $1`, orderID).Scan(&snap)
	return snap
}

// 停用的规格页面上看不到，请求里硬带的要拒：方案里没有它的价，放过去就是不收钱还照样开通。
func TestPurchaseRefusesDisabledSpec(t *testing.T) {
	s, _ := setupQuote(t, "dis")
	disableBackup(s)
	one := int32(1)
	buy := func(admin bool, specs map[string]any) (id int64, msg string) {
		st, _ := structpb.NewStruct(specs)
		ctx := errdetail.With(s.f.Ctx)
		if admin {
			r, _ := order_service.Get().AdminCreateOrder(ctx, s.f.Req(1, 0), &order.AdminCreateOrderReq{TenantId: s.Tenant, ProductId: s.Product, BillingType: 1, BillingCycle: &one, Specs: st})
			return r.GetId(), errdetail.Get(ctx)
		}
		r, _ := order_service.Get().CreateOrder(ctx, s.f.Req(s.UserID, s.Tenant), &order.CreateOrderReq{ProductId: s.Product, Specs: st, BillingType: 1, BillingCycle: &one, Quantity: &one})
		return r.GetOrderId(), errdetail.Get(ctx)
	}
	for _, admin := range []bool{false, true} {
		if id, msg := buy(admin, map[string]any{"cpu": "4", "ipn": "10", "bak": "9999"}); id > 0 || !strings.Contains(msg, "备份") {
			t.Errorf("后台=%v：带停用的备份应当拒、说明是哪一项，得到订单 %d，提示 %q，快照 %s", admin, id, msg, s.snapshot(id))
		}
		// 没同步过来的下级、老页面会原样带上「不加」（0）：不算选了它
		if id, msg := buy(admin, map[string]any{"cpu": "4", "ipn": "10", "bak": "0"}); id == 0 || strings.Contains(s.snapshot(id), "bak") {
			t.Errorf("后台=%v：备份填 0 等于没选，应能下单、快照里不带它：%d %q %s", admin, id, msg, s.snapshot(id))
		}
	}
	// 停用的规格方案里有价的，同样不能再买
	s.f.Exec(`UPDATE spec_templates SET status = 2 WHERE product_id = $1 AND code = 'ipn'`, s.Product)
	if id, msg := buy(false, map[string]any{"cpu": "4", "ipn": "10"}); id > 0 || !strings.Contains(msg, "独立IP") {
		t.Errorf("独立IP 停用以后应当买不到，得到订单 %d，提示 %q", id, msg)
	}
	if id, msg := buy(false, map[string]any{"cpu": "4"}); id == 0 {
		t.Errorf("不带它照常能买：%q", msg)
	}
}

// 下级站先问价、收了客户的钱才来下单：停用的规格问价时就要失败，不能报一个下单会被拒的价。
func TestDownstreamQuoteRefusesDisabledSpec(t *testing.T) {
	s, tok := setupQuote(t, "diq")
	disableBackup(s)
	v10 := func(bak string) supplierResp {
		return s.call("POST", fmt.Sprintf("/console/v1/reidcsmart_common/product/%d/configoption/calculate", s.Product), tok,
			map[string]string{"config_options[cycle]": "monthly", "config_options[cpu]": "4", "config_options[ipn]": "10", "config_options[bak]": bak, "qty": "1"})
	}
	fin := func(bak string) supplierResp {
		return s.call("POST", "/cart/get_total", tok,
			map[string]string{"pid": fmt.Sprint(s.Product), "billingcycle": "monthly", "qty": "1", "configoption[cpu]": "4", "configoption[ipn]": "10", "configoption[bak]": bak})
	}
	for name, ask := range map[string]func(string) supplierResp{"魔方V10": v10, "老财务": fin} {
		if r := ask("9999"); r.Status == 200 || !strings.Contains(r.Msg, "备份") {
			t.Errorf("%s：带停用的备份问价应失败、说明是哪一项：%s", name, r.Raw)
		}
		if r := ask("0"); r.Status != 200 || !strings.Contains(r.Raw, "310.00") { // 100 + 4×40 + 10×5
			t.Errorf("%s：备份填 0 等于没选，应照常报 310：%s", name, r.Raw)
		}
	}
}

// 升降配会把机器的整份配置带回来：停用前就有的不能拦，这次新加、改动的才拦。
func TestChangeRefusesOnlyTouchedDisabledSpec(t *testing.T) {
	s, _ := setupQuote(t, "dic")
	disableBackup(s)
	_, si := s.host(1, "active", "{}")
	up := func(had string, specs map[string]any) (int64, string) {
		s.f.Exec(`UPDATE orders SET status = 3 WHERE tenant_id = $1 AND type = 'upgrade'`, s.Tenant)
		s.f.Exec(`UPDATE service_instances SET specs = $2::jsonb, current_price = 185 WHERE id = $1`, si, had)
		st, _ := structpb.NewStruct(specs)
		ctx := errdetail.With(s.f.Ctx)
		r, _ := service_instance_service.Get().UpgradeServiceInstance(ctx, s.f.Req(s.UserID, s.Tenant), &service_instance.UpgradeServiceInstanceReq{Id: si, Specs: st})
		return r.GetOrderId(), errdetail.Get(ctx)
	}
	if id, msg := up(`{"cpu":"2","ipn":"1","bak":5}`, map[string]any{"cpu": "4", "ipn": "1", "bak": "5"}); id == 0 {
		t.Errorf("备份是原来就有的、没动，应能升配：%q", msg)
	}
	if id, msg := up(`{"cpu":"2","ipn":"1","bak":5}`, map[string]any{"cpu": "4", "ipn": "1", "bak": "9999"}); id > 0 || !strings.Contains(msg, "备份") {
		t.Errorf("改了停用的备份应当拒：订单 %d %q", id, msg)
	}
	if id, msg := up(`{"cpu":"2","ipn":"1"}`, map[string]any{"cpu": "4", "ipn": "1", "bak": "9999"}); id > 0 || !strings.Contains(msg, "备份") {
		t.Errorf("新加停用的备份应当拒：订单 %d %q", id, msg)
	}
	if id, msg := up(`{"cpu":"2","ipn":"1"}`, map[string]any{"cpu": "4", "ipn": "1", "bak": "0"}); id == 0 {
		t.Errorf("备份填 0 等于没选，应能升配：%q", msg)
	}
}
