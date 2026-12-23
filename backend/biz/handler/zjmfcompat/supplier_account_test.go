package zjmfcompat

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
)

// authz-05：代理商账号被禁用 / 锁定 / 注销后，供货口令登不进来，已经发出去的令牌也马上失效；
// 判断口径和网站登录一致：老账号的 0（未指定）、2（未激活）照常能用。重新启用后照常恢复。
func TestSupply_FollowsAccountStatus(t *testing.T) {
	s := newSupplier(t, "acct")
	hostID, _ := s.host(1, "normal", "{}")
	tok := s.token()
	s.h.GET("/zjmf/t-ident", OptionalAuth(), func(_ context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]any{"status": 200, "msg": fmt.Sprint(ident(c) != nil)})
	})
	for _, tc := range []struct {
		name   string
		set    string
		usable bool
	}{
		{"正常", `status = 1`, true},
		{"已禁用", `status = 3`, false},
		{"重新启用", `status = 1`, true},
		{"已锁定", `status = 4`, false},
		{"老账号没填状态", `status = 0`, true},
		{"未激活", `status = 2`, true},
		{"已注销", `status = 1, deleted_at = NOW()`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			s.f.Exec(`UPDATE users SET `+tc.set+` WHERE id = $1`, s.UserID)
			for _, name := range []string{s.Username, s.KeyID} {
				if _, ok := authenticate(s.f.Ctx, name, s.KeyValue); ok != tc.usable {
					t.Errorf("用 %s 登录：成功=%v，应为 %v", name, ok, tc.usable)
				}
			}
			for _, p := range []string{fmt.Sprintf("/console/v1/host/%d", hostID), "/user_info"} {
				r := s.call("GET", p, tok, nil)
				if (r.Status == 200) != tc.usable || (r.Status == 401) == tc.usable {
					t.Errorf("已发出的令牌调 %s：能用应为 %v，返回 %s", p, tc.usable, r)
				}
			}
			if r := s.call("GET", "/t-ident", tok, nil); r.Msg != fmt.Sprint(tc.usable) {
				t.Errorf("公开商品目录按代理身份报价应为 %v，得到 %s", tc.usable, r.Msg)
			}
		})
	}
}

// 登录口本身也走一遍：两种协议面都拒绝被禁用的，回包还是下游认得的 {status, msg}。
func TestSupply_LoginRefusesDisabledAccount(t *testing.T) {
	s := newSupplier(t, "acctlogin")
	form := map[string]string{"username": s.Username, "password": s.KeyValue}
	for _, p := range []string{"/api/v1/auth", "/zjmf_api_login"} {
		if r := s.call("POST", p, "", form); r.Status != 200 || !strings.Contains(r.Raw, `"jwt"`) {
			t.Errorf("正常账号 %s 应能登录: %s", p, r)
		}
	}
	s.f.Exec(`UPDATE users SET status = 3 WHERE id = $1`, s.UserID)
	for _, p := range []string{"/api/v1/auth", "/zjmf_api_login"} {
		if r := s.call("POST", p, "", form); r.HTTP != 200 || r.Status != 400 || r.Msg == "" || strings.Contains(r.Raw, `"jwt"`) {
			t.Errorf("禁用后 %s 应拒绝登录: %s", p, r)
		}
	}
}

// authz-06：冻结 / 注销的代理商从供货接口不能续费、下单、扣款；查询、暂停恢复自己停的机器、
// 放弃未付订单、退订不拦。解冻后照常能续费付款。
func TestSupply_FrozenTenantCannotSpend(t *testing.T) {
	s := newSupplier(t, "frozen")
	hostID, siID := s.host(1, "normal", "{}")
	tok := s.token()
	acc := s.f.ID(`INSERT INTO asset_accounts (tenant_id, type, name, balance, status) VALUES ($1, 'cash', '现金', 1000, 1) RETURNING id`, s.Tenant)
	s.f.Later(fmt.Sprintf(`DELETE FROM asset_accounts WHERE id = %d`, acc))
	for _, tbl := range []string{"payments", "transaction_records"} {
		s.f.Later(fmt.Sprintf(`DELETE FROM %s WHERE tenant_id = %d`, tbl, s.Tenant))
	}
	s.f.Later(fmt.Sprintf(`DELETE FROM asset_transactions WHERE account_id = %d`, acc))

	text := func(sql string, args ...any) (v string) {
		t.Helper()
		if err := globals.DB.Pool.QueryRow(s.f.Ctx, sql, args...).Scan(&v); err != nil {
			t.Fatal(err)
		}
		return v
	}
	snapshot := func() string {
		return "余额 " + text(`SELECT balance::text FROM asset_accounts WHERE id = $1`, acc) +
			"，订单 " + text(`SELECT count(*)::text FROM orders WHERE tenant_id = $1`, s.Tenant) +
			"，已付 " + text(`SELECT count(*)::text FROM orders WHERE tenant_id = $1 AND status = $2`, s.Tenant, orderPaid) +
			"，到期 " + text(`SELECT expires_at::text FROM service_instances WHERE id = $1`, siID)
	}
	freeze := func(status int) { s.f.Exec(`UPDATE tenants SET status = $2 WHERE id = $1`, s.Tenant, status) }

	renewPath := fmt.Sprintf("/console/v1/host/%d/renew", hostID)
	renewForm := map[string]string{"billing_cycle": "月付"}
	first := s.call("POST", renewPath, tok, renewForm)
	unpaid := fmt.Sprint(num(first.Data, "id"))
	if first.Status != 200 || unpaid == "0" {
		t.Fatalf("前提：冻结前能下续费单: %s", first)
	}
	cart := map[string]string{"product_id": fmt.Sprint(s.Product), "qty": "1", "config_options[cycle]": "monthly"}
	if r := s.call("POST", "/console/v1/cart", tok, cart); r.Status != 200 {
		t.Fatalf("前提：加购物车: %s", r)
	}

	spends := []struct {
		path string
		form map[string]string
	}{
		{renewPath, renewForm},
		{"/host/renew", map[string]string{"hostid": fmt.Sprint(hostID), "billingcycles": "monthly"}},
		{"/console/v1/cart/settle", nil},
		{"/cart/settle", nil},
		{"/console/v1/pay", map[string]string{"id": unpaid, "gateway": "credit"}},
		{"/console/v1/credit", map[string]string{"id": unpaid, "use": "1"}},
		{"/apply_credit", map[string]string{"invoiceid": unpaid, "use_credit": "1"}},
		{"/apply_credit_limit", map[string]string{"invoiceid": unpaid, "use_credit_limit": "1"}},
	}
	for _, st := range []struct {
		name   string
		status int
	}{{"冻结", 2}, {"注销", 4}} {
		freeze(st.status)
		for _, sp := range spends {
			t.Run(st.name+strings.ReplaceAll(sp.path, "/", "."), func(t *testing.T) {
				before := snapshot()
				r := s.call("POST", sp.path, tok, sp.form)
				if r.HTTP != 200 || r.Status != 400 {
					t.Errorf("%s 应拒绝，回 {status:400}: %s", sp.path, r)
				}
				if after := snapshot(); after != before {
					t.Errorf("%s 不该动账：%s → %s", sp.path, before, after)
				}
			})
		}
	}

	freeze(2)
	hid := fmt.Sprint(hostID)
	for _, ok := range []struct {
		name, method, path string
		form               map[string]string
	}{
		{"查机器", "GET", "/console/v1/host/" + hid, nil},
		{"查余额", "GET", "/console/v1/credit", nil},
		{"查续费价", "GET", renewPath, nil},
		{"查订单", "GET", "/console/v1/order/" + unpaid, nil},
		{"暂停", "POST", "/console/v1/host/" + hid + "/module/suspend", nil},
		{"恢复自己停的", "POST", "/console/v1/host/" + hid + "/module/unsuspend", nil},
		{"放弃未付订单", "POST", "/apply_credit", map[string]string{"invoiceid": unpaid, "use_credit": "0"}},
	} {
		if r := s.call(ok.method, ok.path, tok, ok.form); r.Status != 200 {
			t.Errorf("冻结后「%s」应照常能用: %s", ok.name, r)
		}
	}

	freeze(1)
	again := s.call("POST", renewPath, tok, renewForm)
	oid := fmt.Sprint(num(again.Data, "id"))
	exp := text(`SELECT expires_at::text FROM service_instances WHERE id = $1`, siID)
	if r := s.call("POST", "/console/v1/pay", tok, map[string]string{"id": oid, "gateway": "credit"}); r.Status != 200 {
		t.Errorf("解冻后应能续费付款: %s / %s", again, r)
	}
	if b := text(`SELECT (balance = 900)::text FROM asset_accounts WHERE id = $1`, acc); b != "true" {
		t.Errorf("解冻后应扣 100: %s", snapshot())
	}
	if exp == text(`SELECT expires_at::text FROM service_instances WHERE id = $1`, siID) {
		t.Error("付款后应延长到期时间")
	}
	// 已经付过的订单，冻结后下游重试仍回「已付」，免得它把付过的单当失败处理
	freeze(2)
	for _, p := range []struct {
		path string
		form map[string]string
	}{{"/console/v1/pay", map[string]string{"id": oid, "gateway": "credit"}}, {"/apply_credit", map[string]string{"invoiceid": oid, "use_credit": "1"}}} {
		before := snapshot()
		if r := s.call("POST", p.path, tok, p.form); r.Status == 400 || r.Status == 401 {
			t.Errorf("已付的单重试 %s 应回已付: %s", p.path, r)
		}
		if after := snapshot(); after != before {
			t.Errorf("已付的单重试不该再动账：%s → %s", before, after)
		}
	}
	// 冻结后退订也不拦
	if r := s.call("POST", "/console/v1/refund", tok, map[string]string{"host_id": hid}); r.Status != 200 {
		t.Errorf("冻结后应能退订: %s", r)
	}
}
