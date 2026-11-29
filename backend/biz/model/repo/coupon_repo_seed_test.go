package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
)

// TestSeedCouponData 在 DB 中初始化一条优惠券模板 + 3 张优惠券实例（按时间戳隔离，幂等）。
//
// 用法：
//
//	APP_DATABASE_URL='postgres://...' go test -count=1 \
//	  -run TestSeedCouponData ./biz/model/repo/...
//
// 测试结束会清理掉本次创建的数据；注释掉 cleanup 调用可以保留种子数据。
func TestSeedCouponData(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}

	tag := time.Now().UnixMilli()
	r := NewCouponRepo()

	codes := []string{
		fmt.Sprintf("SEED-%d-A", tag),
		fmt.Sprintf("SEED-%d-B", tag),
		fmt.Sprintf("SEED-%d-C", tag),
	}
	tpl := &entity.CouponTemplate{
		Name:           fmt.Sprintf("seed-tpl-%d", tag),
		Type:           "discount_amount",
		Value:          "10.0000",
		MinOrderAmount: "100.00",
		MaxUsesTotal:   100,
		MaxUsesPerUser: 1,
		Stackable:      false,
		Status:         1,
	}

	// 注意：cleanup 顺序 — 先清数据，再 globals.Close
	defer func() {
		ctx := context.Background()
		for _, code := range codes {
			if cp := r.FindByCode(ctx, code); cp != nil {
				_ = r.Delete(ctx, cp.Id)
			}
		}
		if tpl.Id > 0 {
			_ = r.AdminDeleteCouponTemplate(ctx, tpl.Id)
		}
		globals.Close()
	}()

	ctx := context.Background()

	// 1) 模板
	if !r.AdminCreateCouponTemplate(ctx, tpl) || tpl.Id == 0 {
		t.Fatalf("create template failed")
	}
	t.Logf("seed template id=%d name=%s", tpl.Id, tpl.Name)

	// 2) 3 张优惠券
	if !r.AdminGenerateCoupon(ctx, tpl, codes) {
		t.Fatalf("generate coupons failed")
	}
	for _, code := range codes {
		got := r.FindByCode(ctx, code)
		if got == nil {
			t.Fatalf("seed coupon not found: %s", code)
		}
		t.Logf("seed coupon id=%d code=%s status=%d", got.Id, got.Code, got.Status)
	}

	// 校验：模板 issued_count=3
	updated := r.AdminFindCouponTemplate(ctx, tpl.Id)
	if updated == nil || updated.IssuedCount != 3 {
		t.Fatalf("expected issued_count=3, got %v", updated)
	}

	// 校验过期时间存在
	if cp := r.FindByCode(ctx, codes[0]); cp != nil {
		if cp.ValidTo.ToTime().Before(time.Now()) {
			t.Fatalf("expected valid_to > now, got %v", cp.ValidTo.ToTime())
		}
	}
}
