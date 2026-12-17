package product_service

// 商品「实名要求」（2.6.0.0，商业版）：读 / 存 / 校验 / 复制商品时带到副本。需要真实 PostgreSQL，连不上就跳过。

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
)

func TestRealNamePolicy(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	code_ := fmt.Sprintf("rnp-%d", time.Now().UnixNano())
	var catID, rtID, pid int64
	if err := pool.QueryRow(ctx, `INSERT INTO product_categories (name, code) VALUES ('实名要求测试', $1) RETURNING id`, code_).Scan(&catID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `INSERT INTO cloud_resource_types (code, name, provisioner_type) VALUES ($1, '实名要求测试', 'manual') RETURNING id`, code_).Scan(&rtID); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `
		INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status)
		VALUES ($2, $3, '实名要求测试', $1, '{}'::jsonb, 2) RETURNING id`, code_, catID, rtID).Scan(&pid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM product_compliance WHERE product_id IN (SELECT id FROM products WHERE code LIKE $1)`, code_+"%")
		_, _ = pool.Exec(bg, `DELETE FROM products WHERE code LIKE $1`, code_+"%")
		_, _ = pool.Exec(bg, `DELETE FROM cloud_resource_types WHERE id = $1`, rtID)
		_, _ = pool.Exec(bg, `DELETE FROM product_categories WHERE id = $1`, catID)
	})

	v, ret := GetRealNamePolicy(ctx, pid)
	if ret != code.ProductSuccess || v.RealnamePolicy != "inherit" || v.ProductId != pid {
		t.Fatalf("没设置过应是 inherit: %d %+v", ret, v)
	}
	if _, ret := SaveRealNamePolicy(ctx, pid, "must", 1); ret != code.ProductRealNamePolicyInvalid {
		t.Fatalf("非法取值应回 72935，得到 %d", ret)
	}
	if _, ret := SaveRealNamePolicy(ctx, pid+1_000_000_000, "on", 1); ret != code.ProductNotFound {
		t.Fatalf("不存在的商品应回 60104，得到 %d", ret)
	}
	if _, ret := GetRealNamePolicy(ctx, pid+1_000_000_000); ret != code.ProductNotFound {
		t.Fatalf("不存在的商品应回 60104，得到 %d", ret)
	}
	v, ret = SaveRealNamePolicy(ctx, pid, " on ", 1)
	if ret != code.ProductSuccess || v.RealnamePolicy != "on" {
		t.Fatalf("存 on 失败: %d %+v", ret, v)
	}
	v, ret = SaveRealNamePolicy(ctx, pid, "off", 1)
	if ret != code.ProductSuccess || v.RealnamePolicy != "off" {
		t.Fatalf("改成 off 失败: %d %+v", ret, v)
	}
	var n int
	_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM product_compliance WHERE product_id = $1`, pid).Scan(&n)
	if n != 1 {
		t.Fatalf("一个商品只该有一行，得到 %d", n)
	}

	// 复制商品带上实名要求
	newID, ret := Get().CloneProduct(ctx, pid)
	if ret != code.ProductSuccess || newID <= 0 {
		t.Fatalf("复制商品失败: %d", ret)
	}
	if v, _ := GetRealNamePolicy(ctx, newID); v == nil || v.RealnamePolicy != "off" {
		t.Fatalf("副本应带上实名要求 off: %+v", v)
	}

	// 软删的商品当作不存在
	if _, err := pool.Exec(ctx, `UPDATE products SET deleted_at = NOW() WHERE id = $1`, newID); err != nil {
		t.Fatal(err)
	}
	if _, ret := SaveRealNamePolicy(ctx, newID, "on", 1); ret != code.ProductNotFound {
		t.Fatalf("已删除的商品应回 60104，得到 %d", ret)
	}
}
