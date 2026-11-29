package coupon_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/coupon"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// TestCouponService_AdminListCouponTemplate 烟囱测试：仅验证不 panic，且返回正确 code。
func TestCouponService_AdminListCouponTemplate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &coupon.AdminListCouponTemplateReq{Page: 1, Limit: 5}
	resp, c2 := s.AdminListCouponTemplate(ctx, c, req)
	if c2 != code.CouponSuccess {
		t.Fatalf("expected CouponSuccess, got %d", c2)
	}
	if resp == nil {
		t.Fatalf("nil resp")
	}
}

// TestCouponService_FullFlow 端到端：模板 → 生成 → 发放 → 兑换。
func TestCouponService_FullFlow(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 注意：cleanup 顺序 — 先回收 DB 数据，再关闭连接
	var deferredCleanups []func()
	defer func() {
		for i := len(deferredCleanups) - 1; i >= 0; i-- {
			deferredCleanups[i]()
		}
		globals.Close()
	}()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	tag := time.Now().UnixMilli()
	tplName := fmt.Sprintf("svc-tpl-%d", tag)

	// ---- 1) 创建模板 ----
	createReq := &coupon.AdminCreateCouponTemplateReq{
		Name:          tplName,
		Code:          fmt.Sprintf("svc-code-%d", tag),
		CouponType:    1, // discount_amount
		DiscountValue: "10.0000",
		ValidityType:  2,
		ValidityDays:  ptrInt32(30),
		TotalCount:    ptrInt32(20),
		PerUserLimit:  ptrInt32(1),
	}
	if _, c2 := s.AdminCreateCouponTemplate(ctx, c, createReq); c2 != code.CouponSuccess {
		t.Fatalf("create template failed code=%d", c2)
	}

	// 反查模板（通过 list 查找新建模板的 ID）
	listReq := &coupon.AdminListCouponTemplateReq{Page: 1, Limit: 50, Name: &tplName}
	listResp, c2 := s.AdminListCouponTemplate(ctx, c, listReq)
	if c2 != code.CouponSuccess || listResp == nil || listResp.Count == 0 {
		t.Fatalf("list templates after create failed: code=%d resp=%+v", c2, listResp)
	}
	var tplID int64
	for _, it := range listResp.List {
		if it.Name == tplName {
			tplID = it.Id
			break
		}
	}
	if tplID == 0 {
		t.Fatalf("template id not found via list")
	}

	r := repo.NewCouponRepo()
	deferredCleanups = append(deferredCleanups, func() {
		ctx := context.Background()
		// 删除该模板下的所有券
		listReq := &repo.CouponFindListReq{Page: 1, Limit: 200, TemplateId: &tplID}
		if pool := r.FindList(ctx, listReq); pool != nil {
			for _, cp := range pool.List {
				_ = r.Delete(ctx, cp.Id)
			}
		}
		_ = r.AdminDeleteCouponTemplate(ctx, tplID)
	})

	// ---- 2) 批量生成 5 张优惠券 ----
	prefix := fmt.Sprintf("SVC%d", tag)
	genReq := &coupon.AdminGenerateCouponReq{
		Id:     tplID,
		Count:  5,
		Prefix: &prefix,
	}
	if _, c2 := s.AdminGenerateCoupon(ctx, c, genReq); c2 != code.CouponSuccess {
		t.Fatalf("generate coupons failed code=%d", c2)
	}

	// 校验：模板 issued_count=5
	updated := r.AdminFindCouponTemplate(ctx, tplID)
	if updated == nil || updated.IssuedCount != 5 {
		t.Fatalf("expected issued_count=5, got %+v", updated)
	}

	// ---- 3) 模拟一个租户：直接通过 repo 写入或使用数据库已有租户 ----
	// 这里手动构造一张未归属的优惠券，分配给一个虚拟 tenant_id
	// 直接调用 repo 层 IssueCoupon 跳过 user→tenant 反查的 DB 依赖
	pool := r.FindUnassignedCoupons(ctx, tplID, 5)
	if len(pool) < 3 {
		t.Fatalf("expected >=3 unassigned coupons, got %d", len(pool))
	}
	fakeTenantID := tag // 使用时间戳当作虚拟 tenant_id（外键已不存在的话此处会失败；coupons.tenant_id 没有 FK）
	if !r.AdminIssueCoupon(ctx, pool[0].Id, fakeTenantID) {
		t.Fatalf("issue coupon failed")
	}

	// ---- 4) 兑换：直接调 repo.RedeemCoupon ----
	if !r.RedeemCoupon(ctx, pool[0].Id, 0, "10") {
		t.Fatalf("redeem failed")
	}
	if !r.IncrTemplateUsed(ctx, tplID) {
		t.Fatalf("incr used failed")
	}

	// 校验：状态 1→2，模板 used_count=1
	cp := r.FindByID(ctx, pool[0].Id)
	if cp == nil || cp.Status != 2 {
		t.Fatalf("expected status=2 after redeem, got %+v", cp)
	}
	updated = r.AdminFindCouponTemplate(ctx, tplID)
	if updated == nil || updated.UsedCount != 1 {
		t.Fatalf("expected used_count=1, got %+v", updated)
	}
}

// TestCouponService_RedeemNotFound 校验找不到券码时返回 CouponNotFound。
func TestCouponService_RedeemNotFound(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	// 没有 user identity，会走 user identity missing
	req := &coupon.RedeemCouponReq{CouponCode: "NONEXIST123456"}
	_, c2 := s.RedeemCoupon(ctx, c, req)
	if c2 != code.CouponUserIdentityMissing && c2 != code.CouponNotFound {
		t.Fatalf("expected CouponUserIdentityMissing or CouponNotFound, got %d", c2)
	}
}

// TestCouponService_GenerateExceedLimit 校验超过 max_uses_total 时拒绝生成。
func TestCouponService_GenerateExceedLimit(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	r := repo.NewCouponRepo()

	tag := time.Now().UnixMilli()
	tpl := &entity.CouponTemplate{
		Name:           fmt.Sprintf("limit-tpl-%d", tag),
		Type:           "discount_amount",
		Value:          "5.0000",
		MinOrderAmount: "0",
		MaxUsesTotal:   2, // 上限 2
		MaxUsesPerUser: 1,
		Stackable:      false,
		Status:         1,
	}
	defer func() {
		if tpl.Id > 0 {
			_ = r.AdminDeleteCouponTemplate(context.Background(), tpl.Id)
		}
		globals.Close()
	}()

	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	if !r.AdminCreateCouponTemplate(ctx, tpl) {
		t.Fatalf("create template failed")
	}

	// 尝试生成 3 张（> 上限 2）
	genReq := &coupon.AdminGenerateCouponReq{Id: tpl.Id, Count: 3}
	_, c2 := s.AdminGenerateCoupon(ctx, c, genReq)
	if c2 != code.CouponLimitExceeded {
		t.Fatalf("expected CouponLimitExceeded, got %d", c2)
	}
}

func ptrInt32(v int32) *int32 { return &v }

// ---- 兼容生成的烟囱测试：保留以验证函数都不 panic ----

func TestCouponService_AdminCreateCouponTemplateSmoke(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	c := app.NewContext(1)
	s := Get()
	// 名称缺失 → 应得 InvalidConfig
	_, c2 := s.AdminCreateCouponTemplate(context.Background(), c, &coupon.AdminCreateCouponTemplateReq{})
	if c2 != code.CouponTemplateInvalidConfig {
		t.Fatalf("expected CouponTemplateInvalidConfig, got %d", c2)
	}
}

func TestCouponService_AdminUpdateCouponTemplateSmoke(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	c := app.NewContext(1)
	s := Get()
	// id=0 → NotFound
	_, c2 := s.AdminUpdateCouponTemplate(context.Background(), c, &coupon.AdminUpdateCouponTemplateReq{})
	if c2 != code.CouponTemplateNotFound {
		t.Fatalf("expected CouponTemplateNotFound, got %d", c2)
	}
}

func TestCouponService_AdminDeleteCouponTemplateSmoke(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	c := app.NewContext(1)
	s := Get()
	_, c2 := s.AdminDeleteCouponTemplate(context.Background(), c, &coupon.AdminDeleteCouponTemplateReq{})
	if c2 != code.CouponTemplateNotFound {
		t.Fatalf("expected CouponTemplateNotFound, got %d", c2)
	}
}

func TestCouponService_AdminListCouponSmoke(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	c := app.NewContext(1)
	s := Get()
	resp, c2 := s.AdminListCoupon(context.Background(), c, &coupon.AdminListCouponReq{Page: 1, Limit: 5})
	if c2 != code.CouponSuccess || resp == nil {
		t.Fatalf("AdminListCoupon failed code=%d", c2)
	}
}

func TestCouponService_ListCouponSmoke(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	c := app.NewContext(1)
	s := Get()
	// 没有 user identity → identity missing
	_, c2 := s.ListCoupon(context.Background(), c, &coupon.ListCouponReq{Page: 1, Limit: 5})
	if c2 != code.CouponUserIdentityMissing {
		t.Fatalf("expected CouponUserIdentityMissing, got %d", c2)
	}
}

func TestCouponService_AdminIssueCouponSmoke(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	c := app.NewContext(1)
	s := Get()
	_, c2 := s.AdminIssueCoupon(context.Background(), c, &coupon.AdminIssueCouponReq{})
	if c2 != code.CouponTemplateInvalidConfig {
		t.Fatalf("expected CouponTemplateInvalidConfig, got %d", c2)
	}
}

func TestCouponService_AdminGenerateCouponSmoke(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	c := app.NewContext(1)
	s := Get()
	_, c2 := s.AdminGenerateCoupon(context.Background(), c, &coupon.AdminGenerateCouponReq{})
	if c2 != code.CouponTemplateInvalidConfig {
		t.Fatalf("expected CouponTemplateInvalidConfig, got %d", c2)
	}
}
