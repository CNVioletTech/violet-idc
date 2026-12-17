package provisioner

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/bytedance/sonic"
)

// 假老财务：月/年两个周期，内存 2G/4G、带宽 10/20M、操作系统分组；4G 与 20M 有加价且按周期不同。
func TestMofangFinance_GetUpstreamProduct(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		write := func(v any) { b, _ := sonic.Marshal(v); _, _ = w.Write(b) }
		switch r.URL.Path {
		case "/zjmf_api_login":
			write(map[string]any{"status": 200, "jwt": "J1"})
		case "/cart/set_config":
			calls++
			if r.Form.Get("pid") != "67" {
				write(map[string]any{"status": 400, "msg": "no such product"})
				return
			}
			cyc := r.Form.Get("billingcycle")
			mem4, bw20 := "20.00", "100.00"
			if cyc == "annually" {
				mem4, bw20 = "240.00", "1200.00"
			}
			write(map[string]any{"status": 200, "product": map[string]any{
				"id": 67, "name": "十堰电信 - A", "description": "2核2G",
				"cycle": []any{
					map[string]any{"billingcycle": "ontrial", "billingcycle_zh": "试用", "product_price": "5.00"},
					map[string]any{"billingcycle": "monthly", "billingcycle_zh": "月", "product_price": "99.00"},
					map[string]any{"billingcycle": "annually", "billingcycle_zh": "年", "product_price": "990.00"},
				},
			}, "option": []any{
				map[string]any{"id": 1034, "option_name": "内存", "sub": []any{
					map[string]any{"id": 2801, "option_name": "2G", "pricing": "0.00"},
					map[string]any{"id": 2802, "option_name": "4G", "pricing": mem4},
				}},
				map[string]any{"id": 1037, "option_name": "带宽", "sub": []any{
					map[string]any{"id": 2813, "option_name": "10Mbps", "pricing": "0.00"},
					map[string]any{"id": 2908, "option_name": "20Mbps", "pricing": bw20},
				}},
				map[string]any{"id": 1032, "option_name": "操作系统", "sub": map[string]any{
					"CentOS": map[string]any{"child": []any{map[string]any{"id": 2780, "version": "CentOS 7", "pricing": "0.00"}}},
				}},
			}})
		default:
			write(map[string]any{"status": 404, "msg": r.URL.Path})
		}
	}))
	defer srv.Close()
	p := &mofangFinancePlugin{cfgOverride: map[string]string{"base_url": srv.URL, "username": "u", "api_password": "pw"}}
	up, err := p.GetUpstreamProduct(context.Background(), map[string]any{"upstream_pid": "67"})
	if err != nil {
		t.Fatal(err)
	}
	if up.Name != "十堰电信 - A" || len(up.Cycles) != 2 || up.Cycles[0].ID != "monthly" || up.Cycles[0].Price != "99.00" || up.Cycles[1].Months != 12 {
		t.Fatalf("cycles = %+v name=%q", up.Cycles, up.Name)
	}
	got := map[string]map[string]string{}
	for _, pr := range up.Prices {
		got[pr.SpecCode+"/"+pr.Value] = pr.Prices
	}
	want := map[string]map[string]string{
		"1034/2801": {"monthly": "0.00", "annually": "0.00"}, "1034/2802": {"monthly": "20.00", "annually": "240.00"},
		"1037/2813": {"monthly": "0.00", "annually": "0.00"}, "1037/2908": {"monthly": "100.00", "annually": "1200.00"},
		"1032/2780": {"monthly": "0.00", "annually": "0.00"},
	}
	for k, w := range want {
		g, ok := got[k]
		if !ok {
			t.Errorf("缺 %s（有：%v）", k, keysOfPrices(got))
			continue
		}
		for cyc, price := range w {
			if g[cyc] != price {
				t.Errorf("%s %s: want %s got %s", k, cyc, price, g[cyc])
			}
		}
	}
	if len(up.Warnings) != 0 {
		t.Errorf("warnings: %v", up.Warnings)
	}
	// 1 次拿全貌（规格从这次结果里解析）+ 每周期 1 次 = 3
	if calls != 3 {
		t.Errorf("set_config 调了 %d 次，预期 3", calls)
	}
}
