package route_service

// 选购页接口带「新购能不能下」：分类停用 / 被删时 purchasable=false、purchase_block=category_hidden，
// 但接口照常返回线路树（升降配弹窗也调它，不能报错）。

import (
	"strings"
	"testing"

	"Printf/backend_template/biz/service/route_policy"
	"Printf/backend_template/biz/service/route_policy/routefix"

	"github.com/bytedance/sonic"
)

func TestPlacementsPurchasable(t *testing.T) {
	f := routefix.New(t)
	zone := f.Zone(f.Region("华北"), "北京一区", 0)
	r := f.Route(zone, "BGP", nil)
	p := f.Product("manual", nil, "10.00")
	if _, fl := SaveProductScope(f.Ctx, p, SaveScopeInput{RouteIDs: []int64{r}}); fl != nil {
		t.Fatal(fl)
	}
	get := func() *Placements {
		t.Helper()
		out, fl := ProductPlacements(f.Ctx, p, route_policy.Viewer{}, 0)
		if fl != nil {
			t.Fatalf("选购页接口不该报错: %+v", fl)
		}
		return out
	}
	if out := get(); !out.Purchasable || out.PurchaseBlock != "" || !out.Enabled {
		t.Fatalf("分类正常：应能新购 %+v", out)
	}
	f.Exec(`UPDATE product_categories SET status = 2 WHERE id = (SELECT category_id FROM products WHERE id = $1)`, p)
	out := get()
	if out.Purchasable || out.PurchaseBlock != PurchaseBlockCategoryHidden || !out.Enabled || len(out.Regions) == 0 {
		t.Fatalf("分类停用：不能新购，但线路树照常给 %+v", out)
	}
	raw, _ := sonic.MarshalString(out)
	for _, k := range []string{`"purchasable":false`, `"purchase_block":"category_hidden"`} {
		if !strings.Contains(raw, k) {
			t.Errorf("接口 JSON 缺 %s: %s", k, raw)
		}
	}
}
