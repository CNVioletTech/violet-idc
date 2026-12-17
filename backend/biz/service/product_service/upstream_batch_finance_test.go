package product_service

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/netguard"
	"Printf/backend_template/plugins/provisioner/mfapi"

	_ "Printf/backend_template/plugins/provisioner"

	"github.com/bytedance/sonic"
)

// 真的 mofang_finance 插件 + 真的接入点（bi_main 里建一行）走一遍批量导入：
// 目录（api/product/list + cart/all）→ 预览（cart/set_config，客户案例的上游数据）→ 导入。
func TestBatchImport_RealFinancePlugin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	if globals.PluginManager == nil {
		if err := globals.InitPluginManager(ctx); err != nil {
			t.Fatal(err)
		}
	}
	if was := globals.PluginManager.IsEnabled("mofang_finance"); !was {
		if err := globals.PluginManager.SetEnabled(ctx, "mofang_finance", true); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = globals.PluginManager.SetEnabled(context.Background(), "mofang_finance", false) })
	}
	ts := time.Now().UnixNano()

	raw, err := os.ReadFile("../../../plugins/provisioner/testdata/mofang_finance_cn2_hk.json")
	if err != nil {
		t.Fatal(err)
	}
	setConfig := func(cycle string) map[string]any {
		var doc map[string]any
		_ = sonic.Unmarshal(raw, &doc)
		sc := doc["set_config"].(map[string]any)
		if cycle == "" {
			cycle = "monthly"
		}
		pm, _ := doc["cycle_pricing"].(map[string]any)[cycle].(map[string]any)
		fill := func(s map[string]any) { s["pricing"] = pm[mfapi.ToString(s["id"])] }
		for _, oAny := range sc["option"].([]any) {
			switch subs := oAny.(map[string]any)["sub"].(type) {
			case []any:
				for _, s := range subs {
					fill(s.(map[string]any))
				}
			case map[string]any:
				for _, g := range subs {
					for _, ch := range g.(map[string]any)["child"].([]any) {
						fill(ch.(map[string]any))
					}
				}
			}
		}
		return sc
	}
	groupName := fmt.Sprintf("香港云%d", ts)
	upstream := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = r.ParseForm()
		w.Header().Set("Content-Type", "application/json")
		var v any = map[string]any{"status": 404, "msg": r.URL.Path}
		authed := r.Header.Get("Authorization") == "Bearer J1"
		switch r.URL.Path {
		case "/zjmf_api_login":
			v = map[string]any{"status": 200, "jwt": "J1"}
		case "/api/product/list":
			v = map[string]any{"status": 200, "data": map[string]any{"currency": "CNY", "list": []any{
				map[string]any{"id": 1203, "type": "dcimcloud", "gid": 7, "name": "香港云服务器CN2精品十一区 2C2G", "pay_type": "recurring", "product_price": "10.00", "billingcycle_zh": "月"},
				map[string]any{"id": 1300, "type": "other", "gid": 8, "name": "免费体验", "pay_type": "free"},
			}}}
		case "/cart/all":
			if !authed {
				v = map[string]any{"status": 401, "msg": "login"}
				break
			}
			v = map[string]any{"status": 200, "data": map[string]any{"products": []any{
				map[string]any{"id": 7, "name": groupName, "products": []any{map[string]any{"id": 1203, "type": "dcimcloud", "name": "香港云服务器CN2精品十一区 2C2G"}}},
				map[string]any{"id": 8, "name": "体验区", "products": []any{map[string]any{"id": 1300, "type": "other", "name": "免费体验"}}},
			}}}
		case "/cart/set_config":
			if !authed {
				v = map[string]any{"status": 401, "msg": "login"}
				break
			}
			v = setConfig(r.Form.Get("billingcycle"))
		}
		b, _ := sonic.Marshal(v)
		_, _ = w.Write(b)
	})
	// 假上游起在 127.0.0.1：开通插件的传输层在拨号阶段拦内网地址（netguard.PluginTransport），
	// 不再走 http.DefaultTransport，以前在那上面挂进程内 Handler 的做法用不上了；测试里放行内网
	t.Setenv(netguard.AllowPrivatePluginURLEnv, "true")
	srv := httptest.NewServer(upstream)
	t.Cleanup(srv.Close)
	base := srv.URL

	var epID int64
	cfg := fmt.Sprintf(`{"base_url":%q,"username":"u","api_password":"pw"}`, base)
	if err := pool.QueryRow(ctx, `INSERT INTO provisioner_endpoints (plugin_name, title, config, enabled, created_at, updated_at)
		VALUES ('mofang_finance', $1, $2::jsonb, true, NOW(), NOW()) RETURNING id`, fmt.Sprintf("BI 老财务 %d", ts), cfg).Scan(&epID); err != nil {
		t.Fatal(err)
	}
	rtName := fmt.Sprintf("BI 老财务云 %d", ts)
	t.Cleanup(func() {
		rows, _ := pool.Query(ctx, `SELECT id FROM products WHERE provision_params->>'endpoint_id' = $1`, fmt.Sprint(epID))
		var ids []int64
		for rows.Next() {
			var id int64
			_ = rows.Scan(&id)
			ids = append(ids, id)
		}
		rows.Close()
		for _, id := range ids {
			cleanupFollowProduct(ctx, id)
		}
		prefix := batchCodePrefix(siteKey("mofang_finance", base, epID))
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE code LIKE $1`, prefix+"-%")
		_, _ = pool.Exec(ctx, `DELETE FROM product_line_settings WHERE line_key IN (SELECT 'rt-' || id FROM cloud_resource_types WHERE name = $1)`, rtName)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE name = $1`, rtName)
		_, _ = pool.Exec(ctx, `DELETE FROM provisioner_endpoints WHERE id = $1`, epID)
	})

	// 接入点列表里有它
	eps, err := ListBatchEndpoints(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range eps {
		if e.EndpointID == epID && e.Plugin == "mofang_finance" && e.Enabled && e.BaseURL == base {
			found = true
		}
	}
	if !found {
		t.Fatalf("接入点列表里没有这个老财务接入点：%+v", eps)
	}

	cat, err := GetBatchCatalog(ctx, epID, "", true)
	if err != nil {
		t.Fatal(err)
	}
	if cat.Source.Plugin != "mofang_finance" || cat.Currency != "CNY" || len(cat.Items) != 2 || len(cat.Groups) != 2 || cat.Groups[0].Name != groupName {
		t.Fatalf("目录：%+v", cat)
	}
	if it := cat.Items[0]; it.ID != "1203" || it.Kind != "vm" || it.TypeName != "魔方云" || it.Params["upstream_pid"] != "1203" || len(it.Imported) != 0 {
		t.Errorf("1203：%+v", it)
	}
	if it := cat.Items[1]; it.Unsupported == "" {
		t.Errorf("免费商品应不支持：%+v", it)
	}

	pv, err := StartBatchPreview(ctx, &BatchImportReq{EndpointID: epID, Items: []BatchItemReq{{ID: "1203"}, {ID: "1300"}},
		ResourceTypes: map[string]BatchKindReq{"vm": {Action: "create", Name: rtName}},
		Markup:        map[string]any{"type": "percent", "value": "100"}}, 7)
	if err != nil {
		t.Fatal(err)
	}
	pv = waitBatchJob(t, pv.ID)
	it := jobItem(pv, "1203")
	if pv.Status != "done" || it.Action != "create" || it.Currency != "CNY" || len(it.Cycles) != 2 || it.Cycles[0].Price != "40.00" || it.Cycles[0].UpstreamPrice != "20.00" {
		t.Fatalf("预览：%s / %+v", pv.Status, it)
	}
	if u := jobItem(pv, "1300"); u.Action != "unsupported" {
		t.Errorf("1300 预览：%+v", u)
	}
	im, err := StartBatchImport(ctx, pv.ID, 7)
	if err != nil {
		t.Fatal(err)
	}
	im = waitBatchJob(t, im.ID)
	r := jobItem(im, "1203")
	if im.Status != "done" || r.Action != "created" || r.ProductID == 0 {
		t.Fatalf("导入：%s / %+v", im.Status, r)
	}
	prod := Get().productRepo.FindByID(ctx, r.ProductID)
	params := productParams(prod)
	if fmt.Sprint(params["upstream_pid"]) != "1203" || fmt.Sprint(params["endpoint_id"]) != fmt.Sprint(epID) || prod.Status != 2 {
		t.Errorf("商品开通参数 / 状态：%v / %d", params, prod.Status)
	}
	var catName string
	_ = pool.QueryRow(ctx, `SELECT name FROM product_categories WHERE id = $1`, prod.CategoryId).Scan(&catName)
	if catName != groupName {
		t.Errorf("分类应按 cart/all 的分组名建：%q", catName)
	}
	var basePrice, lineKind string
	_ = pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'monthly' AND status = 1`, prod.Id).Scan(&basePrice)
	if basePrice != "40.00" {
		t.Errorf("月付基础价应为 40.00（与单个导入同一个客户案例）：%q", basePrice)
	}
	_ = pool.QueryRow(ctx, `SELECT kind FROM product_line_settings WHERE line_key = $1`, fmt.Sprintf("rt-%d", prod.ResourceTypeId)).Scan(&lineKind)
	if lineKind != "vm" {
		t.Errorf("新建的资源类型应归到云服务器线：%q", lineKind)
	}
	if st, _ := loadFollowState(prod); st == nil || st.PluginVersion == "" || st.Mode != "follow" {
		t.Errorf("跟随状态应记插件版本：%+v", st)
	}

	// 同一个上游、不带接入点 id 的老商品也认得出（全局配置的 base_url 一样时）——这里换个角度：
	// 再拉目录，1203 已导入，且记的是这个接入点
	cat, err = GetBatchCatalog(ctx, epID, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if imp := cat.Items[0].Imported; len(imp) != 1 || imp[0].ID != prod.Id || imp[0].EndpointID != epID || imp[0].Mode != "follow" {
		t.Errorf("再拉目录应标已导入：%+v", imp)
	}
	if !strings.HasPrefix(cat.Groups[0].Category.Reason, "上次批量导入") {
		t.Errorf("分组建议应是上次建的分类：%+v", cat.Groups[0].Category)
	}
}
