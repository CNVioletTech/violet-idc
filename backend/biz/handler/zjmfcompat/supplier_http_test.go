package zjmfcompat

// 供货接口的 HTTP 测试夹具：真实路由 + 真实数据库，按下游对接系统的样子登录、带令牌调用。

import (
	"fmt"
	"net/url"
	"strings"
	"testing"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

// supplierFx 一个审核通过的代理商：登录名、密钥、名下一台机器（首购订单 = 下游眼里的主机 id）。
type supplierFx struct {
	f               *routefix.Fix
	h               *server.Hertz
	UserID, Tenant  int64
	Username        string
	KeyID, KeyValue string
	Product         int64
}

func newSupplier(t *testing.T, tag string) *supplierFx {
	t.Helper()
	return newSupplierOn(t, routefix.New(t), tag)
}

func newSupplierOn(t *testing.T, f *routefix.Fix, tag string) *supplierFx {
	t.Helper()
	s := &supplierFx{f: f, h: server.New()}
	Register(s.h)
	s.UserID, s.Tenant = f.Tenant(tag)
	f.Reseller(s.Tenant)
	if err := globals.DB.Pool.QueryRow(f.Ctx, `SELECT username FROM users WHERE id = $1`, s.UserID).Scan(&s.Username); err != nil {
		t.Fatal(err)
	}
	s.KeyID, s.KeyValue = "ak_"+tag+f.Sfx, strings.Repeat("0", 40)+tag+f.Sfx
	f.Exec(`INSERT INTO api_keys (tenant_id, key_id, secret, name, status) VALUES ($1, $2, $3, '供货', 1)`, s.Tenant, s.KeyID, s.KeyValue)
	f.Later(fmt.Sprintf(`DELETE FROM api_keys WHERE tenant_id = %d`, s.Tenant))
	f.Later(fmt.Sprintf(`DELETE FROM api_call_logs WHERE tenant_id = %d`, s.Tenant))
	s.Product = f.Product("manual", nil, "100.00")
	return s
}

// host 名下一台机器和它的首购订单，返回（下游眼里的主机 id, 实例 id）。
func (s *supplierFx) host(status int, billing, extra string) (orderID, siID int64) {
	s.f.T.Helper()
	siID = s.f.ID(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle,
		current_price, purchased_at, expires_at, billing_status, extra, suspended_at)
		VALUES ($1, $2, '供货测试机', '{}'::jsonb, $3::smallint, 'prepaid', 'monthly', 100, NOW(),
		        NOW() + CASE WHEN $3::smallint = 3 THEN interval '-1 day' ELSE interval '20 days' END, $4, $5::jsonb,
		        CASE WHEN $3::smallint = 2 THEN NOW() END) RETURNING id`, s.Tenant, s.Product, status, billing, extra)
	orderID = s.f.ID(`INSERT INTO orders (tenant_id, order_no, type, status) VALUES ($1, $2, 'new', 1) RETURNING id`,
		s.Tenant, fmt.Sprintf("SP%s%d", s.f.Sfx, siID))
	s.f.Exec(`INSERT INTO order_items (order_id, product_id, product_name, specs_snapshot, pricing_snapshot, unit_price, amount, type, billing_type, service_instance_id)
		VALUES ($1, $2, '供货测试', '{}', '{}', 100, 100, 'new', 'prepaid', $3)`, orderID, s.Product, siID)
	return
}

type supplierResp struct {
	HTTP   int
	Status int
	Msg    string
	Data   map[string]any
	Raw    string
}

func (r supplierResp) String() string { return fmt.Sprintf("HTTP %d %s", r.HTTP, r.Raw) }

// call 表单调用（下游对接系统发的就是表单）。token 为空就不带 Authorization。
func (s *supplierFx) call(method, path, token string, form map[string]string) supplierResp {
	s.f.T.Helper()
	v := url.Values{}
	for k, x := range form {
		v.Set(k, x)
	}
	body := v.Encode()
	hs := []ut.Header{{Key: "Content-Type", Value: "application/x-www-form-urlencoded"}}
	if token != "" {
		hs = append(hs, ut.Header{Key: "Authorization", Value: "Bearer " + token})
	}
	w := ut.PerformRequest(s.h.Engine, method, "http://supplier.example.com/zjmf"+path, &ut.Body{Body: strings.NewReader(body), Len: len(body)}, hs...)
	r := w.Result()
	out := supplierResp{HTTP: r.StatusCode(), Raw: string(r.Body())}
	var m map[string]any
	_ = sonic.Unmarshal(r.Body(), &m)
	st, _ := m["status"].(float64)
	out.Status = int(st)
	out.Msg, _ = m["msg"].(string)
	out.Data, _ = m["data"].(map[string]any)
	return out
}

// token 直接签一张供货令牌（登录口有限流，只在专门测登录时走 login）。
func (s *supplierFx) token() string {
	s.f.T.Helper()
	id := s.f.ID(`SELECT id FROM api_keys WHERE key_id = $1`, s.KeyID)
	tok, err := issueJWT(identity{APIKeyID: id, KeyCode: s.KeyID, TenantID: s.Tenant, UserID: s.UserID, Username: s.Username})
	if err != nil {
		s.f.T.Fatal(err)
	}
	return tok
}
