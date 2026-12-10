package product_service

// 2.6.0.0 商品管理（需求表 #13 #14 #15 #16）：删除拦截、批量删除 / 改状态、已删除列表与恢复、
// 列表在用台数与上游来源筛选、按实例取商品详情。两版都跑（go test / go test -tags community）。

import (
	"context"
	"fmt"
	"testing"

	"Printf/backend_template/biz/model/hertz/product"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

// manageFixture 在 setupProductTest 的分类 / 资源类型上再建几个商品、一个租户（两个租户测越权）。
type manageFixture struct {
	t       *testing.T
	ctx     context.Context
	tc      *productTestCtx
	tenant  int64
	other   int64
	prods   []int64
	cleanup []func()
}

func newManageFixture(t *testing.T, tc *productTestCtx, ctx context.Context) *manageFixture {
	t.Helper()
	f := &manageFixture{t: t, ctx: ctx, tc: tc}
	f.tenant = f.mkTenant("a")
	f.other = f.mkTenant("b")
	return f
}

func (f *manageFixture) mkTenant(tag string) int64 {
	pool := globals.DB.Pool
	var uid, tid int64
	if err := pool.QueryRow(f.ctx, `INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`,
		fmt.Sprintf("v26p_u_%s_%d", tag, f.tc.ts)).Scan(&uid); err != nil {
		f.t.Fatal(err)
	}
	if err := pool.QueryRow(f.ctx, `INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'v26p', 1, 1) RETURNING id`, uid).Scan(&tid); err != nil {
		f.t.Fatal(err)
	}
	f.cleanup = append(f.cleanup, func() {
		pool.Exec(f.ctx, `DELETE FROM service_instances WHERE tenant_id = $1`, tid)
		pool.Exec(f.ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		pool.Exec(f.ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	return tid
}

// mkProduct 建一个商品：status、开通参数 JSON、extra JSON。
func (f *manageFixture) mkProduct(tag string, status int, params, extra string) int64 {
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, setup_fee,
			min_purchase_quantity, max_purchase_quantity, auto_provision, status, provision_params, extra)
		VALUES ($1, $2, $3, $3, '{"billing_type":1}'::jsonb, '0', 1, 999, false, $4, $5::jsonb, $6::jsonb) RETURNING id`,
		f.tc.childID, f.tc.crtID, fmt.Sprintf("v26p_%s_%d", tag, f.tc.ts), status, params, extra).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	f.prods = append(f.prods, id)
	return id
}

func (f *manageFixture) mkInstance(tenant, productID int64, status int, deleted bool) int64 {
	var id int64
	del := "NULL"
	if deleted {
		del = "NOW()"
	}
	if err := globals.DB.Pool.QueryRow(f.ctx, `INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, deleted_at)
		VALUES ($1, $2, 'x', '{}'::jsonb, $3, 'prepaid', `+del+`) RETURNING id`, tenant, productID, status).Scan(&id); err != nil {
		f.t.Fatal(err)
	}
	return id
}

func (f *manageFixture) close() {
	// 先删实例（外键挡着商品），再删商品，最后 teardownProductTest 删分类和资源类型
	for i := len(f.cleanup) - 1; i >= 0; i-- {
		f.cleanup[i]()
	}
	for _, id := range f.prods {
		globals.DB.Pool.Exec(f.ctx, `DELETE FROM products WHERE id = $1`, id)
	}
}

func (f *manageFixture) deletedAt(id int64) bool {
	var del bool
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT deleted_at IS NOT NULL FROM products WHERE id = $1`, id).Scan(&del); err != nil {
		f.t.Fatal(err)
	}
	return del
}

// 「在用」口径：待开通 / 运行中 / 已暂停 / 已过期都算，终止、已删除的实例不算。
func TestInUseDefinition(t *testing.T) {
	tc, _, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)
	f := newManageFixture(t, tc, ctx)
	defer f.close()

	p := f.mkProduct("inuse", 1, `{}`, `{}`)
	for _, st := range []int{0, 1, 2, 3} {
		f.mkInstance(f.tenant, p, st, false)
	}
	f.mkInstance(f.tenant, p, 4, false) // 终止
	f.mkInstance(f.tenant, p, 1, true)  // 已删除
	got, err := repo.CountInUseByProducts(ctx, []int64{p, p, 0})
	if err != nil {
		t.Fatal(err)
	}
	if got[p] != 4 {
		t.Fatalf("在用应是 4 台（0/1/2/3 各一），got %d", got[p])
	}
}

// 有在用实例不让删（回 60111 + 台数，商品不动）；实例都终止了就能删。
func TestDeleteProduct_BlockedWhileInUse(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)
	f := newManageFixture(t, tc, ctx)
	defer f.close()

	p := f.mkProduct("del", 1, `{}`, `{}`)
	si1 := f.mkInstance(f.tenant, p, 1, false)
	si2 := f.mkInstance(f.tenant, p, 3, false) // 已过期还没释放也算在用

	res := s.DeleteProductChecked(ctx, p)
	if res.Code != code.ProductInUse || res.InUse != 2 {
		t.Fatalf("有 2 台在用应拦下：%+v", res)
	}
	if f.deletedAt(p) {
		t.Fatal("被拦下的商品不该被删")
	}
	// 老签名同样拦
	if _, ret := s.DeleteProduct(ctx, c, &product.DeleteProductReq{Id: p}); ret != code.ProductInUse {
		t.Fatalf("DeleteProduct 应同样拦下：%d", ret)
	}

	globals.DB.Pool.Exec(ctx, `UPDATE service_instances SET status = 4 WHERE id = ANY($1)`, []int64{si1, si2})
	if res := s.DeleteProductChecked(ctx, p); res.Code != code.ProductSuccess {
		t.Fatalf("实例都终止了应能删：%+v", res)
	}
	if !f.deletedAt(p) {
		t.Fatal("应已软删")
	}
	if res := s.DeleteProductChecked(ctx, p); res.Code != code.ProductNotFound {
		t.Fatalf("删过的再删应回不存在：%+v", res)
	}
}

// 批量删除：有人在用的跳过并给原因，不存在的跳过，其余删掉；ids 为空或超上限回 60113。
func TestBatchDeleteProducts(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)
	f := newManageFixture(t, tc, ctx)
	defer f.close()

	free1 := f.mkProduct("bd1", 1, `{}`, `{}`)
	free2 := f.mkProduct("bd2", 2, `{}`, `{}`)
	busy := f.mkProduct("bd3", 1, `{}`, `{}`)
	f.mkInstance(f.tenant, busy, 2, false)

	res, ret := s.BatchDeleteProducts(ctx, []int64{free1, busy, free2, free1, -3, 999999999})
	if ret != code.ProductSuccess {
		t.Fatalf("ret=%d", ret)
	}
	if len(res.Deleted) != 2 || res.Deleted[0].ID != free1 || res.Deleted[1].ID != free2 {
		t.Fatalf("deleted=%+v", res.Deleted)
	}
	if len(res.Skipped) != 2 {
		t.Fatalf("skipped=%+v", res.Skipped)
	}
	if sk := res.Skipped[0]; sk.ID != busy || sk.Reason != SkipReasonInUse || sk.InUseCount != 1 || sk.ReasonText != "还有 1 台在用" || sk.Name == "" {
		t.Fatalf("在用的应跳过并给台数：%+v", sk)
	}
	if sk := res.Skipped[1]; sk.ID != 999999999 || sk.Reason != SkipReasonNotFound {
		t.Fatalf("不存在的应跳过：%+v", sk)
	}
	if !f.deletedAt(free1) || !f.deletedAt(free2) || f.deletedAt(busy) {
		t.Fatal("删除结果和库里对不上")
	}

	if _, ret := s.BatchDeleteProducts(ctx, nil); ret != code.ProductBatchInvalid {
		t.Fatalf("空 ids 应回 60113：%d", ret)
	}
	tooMany := make([]int64, MaxBatchProducts+1)
	for i := range tooMany {
		tooMany[i] = int64(i + 1)
	}
	if _, ret := s.BatchDeleteProducts(ctx, tooMany); ret != code.ProductBatchInvalid {
		t.Fatalf("超过上限应回 60113：%d", ret)
	}
}

// 批量上架 / 下架：已删除、不存在的跳过；非法状态回 60106。
func TestBatchSetProductStatus(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)
	f := newManageFixture(t, tc, ctx)
	defer f.close()

	a := f.mkProduct("bs1", 1, `{}`, `{}`)
	b := f.mkProduct("bs2", 3, `{}`, `{}`)
	gone := f.mkProduct("bs3", 1, `{}`, `{}`)
	globals.DB.Pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, gone)

	res, ret := s.BatchSetProductStatus(ctx, []int64{a, b, gone}, 2)
	if ret != code.ProductSuccess || len(res.Updated) != 2 || len(res.Skipped) != 1 || res.Skipped[0].ID != gone || res.Skipped[0].Reason != SkipReasonNotFound {
		t.Fatalf("ret=%d res=%+v", ret, res)
	}
	for _, id := range []int64{a, b} {
		var st int
		globals.DB.Pool.QueryRow(ctx, `SELECT status FROM products WHERE id = $1`, id).Scan(&st)
		if st != 2 {
			t.Fatalf("product %d status=%d, want 2", id, st)
		}
	}
	var st int
	globals.DB.Pool.QueryRow(ctx, `SELECT status FROM products WHERE id = $1`, gone).Scan(&st)
	if st != 1 {
		t.Fatal("已删除的商品不该被改状态")
	}
	if _, ret := s.BatchSetProductStatus(ctx, []int64{a}, 9); ret != code.ProductInvalidStatus {
		t.Fatalf("非法状态应回 60106：%d", ret)
	}
	if _, ret := s.BatchSetProductStatus(ctx, []int64{}, 1); ret != code.ProductBatchInvalid {
		t.Fatalf("空 ids 应回 60113：%d", ret)
	}
}

// 已删除列表带在用台数（老数据里删了还有人在用的）；恢复后上架的变下架、不在已删除列表里；再恢复回 60112。
func TestDeletedListAndRestore(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)
	f := newManageFixture(t, tc, ctx)
	defer f.close()

	onSale := f.mkProduct("rs1", 1, `{"endpoint_id":"7"}`, `{}`)
	draft := f.mkProduct("rs2", 3, `{}`, `{}`)
	f.mkInstance(f.tenant, onSale, 1, false) // 2.6 以前删除时不拦：模拟删了还有人在用
	globals.DB.Pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() - interval '1 hour' WHERE id = $1`, onSale)
	globals.DB.Pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, draft)

	name := fmt.Sprintf("v26p_rs%%_%d", tc.ts) // ILIKE 模糊：rs1 / rs2 都命中
	list, ret := s.ListDeletedProducts(ctx, 1, 20, name)
	if ret != code.ProductSuccess || list.Count != 2 || len(list.List) != 2 {
		t.Fatalf("ret=%d list=%+v", ret, list)
	}
	if list.List[0].ID != draft || list.List[1].ID != onSale {
		t.Fatalf("应按删除时间倒序：%+v", list.List)
	}
	it := list.List[1]
	if it.InUseCount != 1 || it.EndpointID != 7 || it.Provisioner != "svc" || it.CategoryName != "Svc Child" || it.DeletedAt == "" {
		t.Fatalf("已删除列表字段不对：%+v", it)
	}

	res, ret := s.RestoreProduct(ctx, onSale)
	if ret != code.ProductSuccess || res.Status != 2 || len(res.Warnings) != 0 {
		t.Fatalf("上架的恢复后应是下架：ret=%d res=%+v", ret, res)
	}
	if f.deletedAt(onSale) {
		t.Fatal("恢复后删除时间应清掉")
	}
	res, ret = s.RestoreProduct(ctx, draft)
	if ret != code.ProductSuccess || res.Status != 3 {
		t.Fatalf("草稿恢复后保持草稿：ret=%d res=%+v", ret, res)
	}
	if _, ret := s.RestoreProduct(ctx, onSale); ret != code.ProductNotDeleted {
		t.Fatalf("没删除的再恢复应回 60112：%d", ret)
	}
	if _, ret := s.RestoreProduct(ctx, 999999999); ret != code.ProductNotFound {
		t.Fatalf("不存在应回 60104：%d", ret)
	}
	if list, _ := s.ListDeletedProducts(ctx, 1, 20, name); list.Count != 0 {
		t.Fatalf("恢复后不该还在已删除列表：%+v", list)
	}

	// 分类被删了：恢复照样成功，给提示
	globals.DB.Pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, draft)
	globals.DB.Pool.Exec(ctx, `UPDATE product_categories SET deleted_at = NOW() WHERE id = $1`, tc.childID)
	defer globals.DB.Pool.Exec(ctx, `UPDATE product_categories SET deleted_at = NULL WHERE id = $1`, tc.childID)
	res, ret = s.RestoreProduct(ctx, draft)
	if ret != code.ProductSuccess || len(res.Warnings) != 1 {
		t.Fatalf("分类被删应给一条提示：ret=%d res=%+v", ret, res)
	}
}

// 管理端列表：每行带在用台数和来源；按对接平台 / 接入点 / 批次筛选；来源筛选项按（平台, 接入点）分组带批次。
func TestListProductAdmin_InUseAndSourceFilter(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)
	f := newManageFixture(t, tc, ctx)
	defer f.close()

	batch := fmt.Sprintf("bj%d", tc.ts)
	imp := fmt.Sprintf(`{"upstream_import":{"plugin":"svc","endpoint_id":5,"batch":%q,"at":"2026-12-06T10:00:00+08:00"}}`, batch)
	p1 := f.mkProduct("ls1", 1, `{"endpoint_id":"5"}`, imp)
	p2 := f.mkProduct("ls2", 2, `{"endpoint_id":5}`, imp) // 数字形式的 endpoint_id 也认
	p3 := f.mkProduct("ls3", 1, `{"endpoint_id":"6"}`, `{}`)
	p4 := f.mkProduct("ls4", 1, `{"endpoint_id":"bad"}`, `{}`) // 脏数据按 0
	f.mkInstance(f.tenant, p1, 1, false)
	f.mkInstance(f.tenant, p1, 2, false)
	f.mkInstance(f.tenant, p1, 4, false)

	name := fmt.Sprintf("_%d", tc.ts)
	list := func(flt repo.ProductSourceFilter) map[int64]AdminProductItem {
		res, ret := s.ListProductAdmin(ctx, &product.ListProductReq{Page: 1, Limit: 50, Name: &name}, flt)
		if ret != code.ProductSuccess {
			t.Fatalf("ret=%d", ret)
		}
		out := map[int64]AdminProductItem{}
		for _, it := range res.List {
			out[it.Id] = it
		}
		if int(res.Count) != len(out) {
			t.Fatalf("count=%d list=%d", res.Count, len(out))
		}
		return out
	}
	all := list(repo.ProductSourceFilter{})
	if len(all) != 4 {
		t.Fatalf("不筛应 4 个：%d", len(all))
	}
	if it := all[p1]; it.InUseCount != 2 || it.Provisioner != "svc" || it.EndpointID != 5 || it.ImportBatch != batch || it.CategoryName != "Svc Child" || it.Name == "" {
		t.Fatalf("p1 行字段不对：%+v / %+v", it, it.ProductInfo)
	}
	if it := all[p4]; it.EndpointID != 0 || it.InUseCount != 0 {
		t.Fatalf("p4：%+v", it)
	}
	five, zero := int64(5), int64(0)
	if got := list(repo.ProductSourceFilter{Provisioner: "svc", EndpointID: &five}); len(got) != 2 || got[p1].Id == 0 || got[p2].Id == 0 {
		t.Fatalf("按接入点 5 应得 p1 p2：%v", got)
	}
	if got := list(repo.ProductSourceFilter{ImportBatch: batch}); len(got) != 2 {
		t.Fatalf("按批次应得 2 个：%v", got)
	}
	if got := list(repo.ProductSourceFilter{Provisioner: "svc", EndpointID: &zero}); len(got) != 1 || got[p4].Id == 0 {
		t.Fatalf("接入点 0 应只得 p4：%v", got)
	}
	if got := list(repo.ProductSourceFilter{EndpointID: &zero}); len(got) != 4 {
		t.Fatalf("没给 provisioner 时 endpoint_id=0 不筛：%d", len(got))
	}
	if got := list(repo.ProductSourceFilter{Provisioner: "no_such_module"}); len(got) != 0 {
		t.Fatalf("别的平台应为空：%v", got)
	}
	_ = p3

	srcs, ret := s.ListUpstreamSources(ctx)
	if ret != code.ProductSuccess {
		t.Fatalf("ret=%d", ret)
	}
	var hit *UpstreamSource
	for i := range srcs {
		if srcs[i].Provisioner == "svc" && srcs[i].EndpointID == 5 {
			hit = &srcs[i]
		}
	}
	if hit == nil || hit.ProductCount < 2 || len(hit.Batches) != 1 || hit.Batches[0].Batch != batch || hit.Batches[0].ProductCount != 2 ||
		hit.EndpointTitle != "接入点 #5（已删除）" || hit.ProvisionerTitle != "svc" {
		t.Fatalf("来源筛选项不对：%+v", hit)
	}
}

// 按实例取商品：主人能取到下架、已删除商品的详情（含规格），别的租户 / 匿名取不到；公开详情照旧不给。
func TestGetInstanceProduct_OwnerOnly(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	defer teardownProductTest(tc)
	f := newManageFixture(t, tc, ctx)
	defer f.close()

	si := f.mkInstance(f.tenant, tc.prodID, 1, false)

	got, ret := s.GetInstanceProduct(ctx, si, f.tenant)
	if ret != code.Success || got.Product == nil || got.Product.Id != tc.prodID || got.ProductDeleted || !got.ProductOnSale ||
		len(got.SpecTemplates) != 1 || got.Product.ProvisionParams != nil || got.HiddenSpecs == nil {
		t.Fatalf("上架时：ret=%d got=%+v", ret, got)
	}

	globals.DB.Pool.Exec(ctx, `UPDATE products SET status = 2 WHERE id = $1`, tc.prodID)
	if _, ret := s.GetPublicProduct(ctx, c, &product.GetProductReq{Id: tc.prodID}); ret != code.ProductOffline {
		t.Fatalf("公开详情对下架商品应照旧回 60107：%d", ret)
	}
	got, ret = s.GetInstanceProduct(ctx, si, f.tenant)
	if ret != code.Success || got.ProductOnSale || got.ProductDeleted || len(got.SpecTemplates) != 1 {
		t.Fatalf("下架后主人应照样取到：ret=%d got=%+v", ret, got)
	}

	globals.DB.Pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, tc.prodID)
	defer globals.DB.Pool.Exec(ctx, `UPDATE products SET deleted_at = NULL, status = 1 WHERE id = $1`, tc.prodID)
	if _, ret := s.GetPublicProduct(ctx, c, &product.GetProductReq{Id: tc.prodID}); ret != code.ProductNotFound {
		t.Fatalf("公开详情对已删除商品应照旧回 60104：%d", ret)
	}
	got, ret = s.GetInstanceProduct(ctx, si, f.tenant)
	if ret != code.Success || !got.ProductDeleted || got.ProductOnSale || len(got.SpecTemplates) != 1 {
		t.Fatalf("删除后主人应照样取到：ret=%d got=%+v", ret, got)
	}

	if _, ret := s.GetInstanceProduct(ctx, si, f.other); ret != code.ServiceInstanceNotFound {
		t.Fatalf("别的租户应取不到：%d", ret)
	}
	if _, ret := s.GetInstanceProduct(ctx, si, 0); ret != code.ServiceInstanceNotFound {
		t.Fatalf("匿名应取不到：%d", ret)
	}
}
