package cart_service

// 分类不可见（停用 / 被删 / 上级停用）：加购被拒；已经在车里的结算也被拒（60723，和商品下架一样）。

import (
	"testing"

	"Printf/backend_template/biz/service/route_policy/routefix"
	"Printf/backend_template/pkg/code"
)

func TestCartCategoryHidden(t *testing.T) {
	f := routefix.New(t)
	uid, tid := f.Tenant("cartcat")
	c := f.Req(uid, tid)
	p := f.Product("manual", nil, "10.00")
	parent := f.ID(`INSERT INTO product_categories (name, code, sort_order, status) VALUES ('上级', $1, 0, 1) RETURNING id`, "cc-parent-"+f.Sfx)
	f.Later(`DELETE FROM product_categories WHERE code = 'cc-parent-` + f.Sfx + `'`)
	f.Exec(`UPDATE product_categories SET parent_id = $2 WHERE id = (SELECT category_id FROM products WHERE id = $1)`, p, parent)
	s := Get()
	t.Cleanup(func() { _ = s.Clear(f.Ctx, c) })

	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1}); rc != code.CartSuccess {
		t.Fatalf("分类正常时加购失败 %d", rc)
	}
	// 上级分类停用：整组在目录里看不到
	f.Exec(`UPDATE product_categories SET status = 2 WHERE id = $1`, parent)
	if rc := s.Add(f.Ctx, c, &AddReq{ProductId: p, BillingType: 1, BillingCycle: 1}); rc != code.ProductNotAvailable {
		t.Fatalf("上级分类停用后加购应拒 %d，得到 %d", code.ProductNotAvailable, rc)
	}
	if _, rc := s.Checkout(f.Ctx, c, &CheckoutReq{}); rc != code.ProductNotAvailable {
		t.Fatalf("上级分类停用后已在车里的也不能结算，应得 %d，得到 %d", code.ProductNotAvailable, rc)
	}
	f.Exec(`UPDATE product_categories SET status = 1 WHERE id = $1`, parent)
	out, rc := s.Checkout(f.Ctx, c, &CheckoutReq{})
	if rc != code.CartSuccess || out == nil {
		t.Fatalf("分类恢复后应能结算，得到 %d", rc)
	}
}
