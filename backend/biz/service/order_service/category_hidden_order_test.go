package order_service

// 分类不可见（停用 / 被删 / 上级停用）时客户自助下单被拒，和商品下架一样回 60723；
// 管理员代客下单不拦。

import (
	"testing"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

func TestCreateOrderCategoryHidden(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("cathide")
	p := f.Product("manual", nil, "10.00")
	specs, _ := structpb.NewStruct(map[string]any{})
	in := createOrderInput{ProductID: p, Specs: specs, BillingType: 1, BillingCycle: 1, Quantity: 1}
	tenant := repo.NewTenantRepo().FindByID(f.Ctx, tid)
	customer := func() createOrderOptions {
		c := f.Req(uid, tid)
		return createOrderOptions{reqCtx: c, pricingCtx: c}
	}
	admin := func() createOrderOptions {
		pc := app.NewContext(0)
		pc.Set("tenant_id", tid)
		return createOrderOptions{pricingCtx: pc, admin: true, adminID: 1}
	}
	setCat := func(sql string) { f.Exec(sql+` WHERE id = (SELECT category_id FROM products WHERE id = $1)`, p) }

	if _, rc := Get().createOrderCore(f.Ctx, tenant, in, customer()); rc != code.OrderSuccess {
		t.Fatalf("分类正常时应能下单，得到 %d", rc)
	}
	setCat(`UPDATE product_categories SET status = 2`)
	if _, rc := Get().createOrderCore(f.Ctx, tenant, in, customer()); rc != code.ProductNotAvailable {
		t.Fatalf("分类停用后客户下单应得 %d，得到 %d", code.ProductNotAvailable, rc)
	}
	if _, rc := Get().createOrderCore(f.Ctx, tenant, in, admin()); rc != code.OrderSuccess {
		t.Fatalf("管理员代客下单不拦分类可见性，得到 %d", rc)
	}
	setCat(`UPDATE product_categories SET status = 1, deleted_at = NOW()`)
	if _, rc := Get().createOrderCore(f.Ctx, tenant, in, customer()); rc != code.ProductNotAvailable {
		t.Fatalf("分类被删后客户下单应得 %d，得到 %d", code.ProductNotAvailable, rc)
	}
	setCat(`UPDATE product_categories SET deleted_at = NULL`)
	if _, rc := Get().createOrderCore(f.Ctx, tenant, in, customer()); rc != code.OrderSuccess {
		t.Fatalf("分类恢复后应能下单，得到 %d", rc)
	}
}
