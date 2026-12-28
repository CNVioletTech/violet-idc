package transfer_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/code"
)

// 过户的每一步都只用一条数据库连接：连接池里只有一条，单个请求也做得完（#124 base-04）。
// 顺带守住续费价：商品配了续费价的，过户单上记的是续费价。
func TestTransfer_OneConnection(t *testing.T) {
	fx := setupTR(t)
	defer fx.cleanup()
	ctx := context.Background()
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO pricing_plans (product_id, name, billing_type, billing_cycle, base_price, renewal_price, currency, status, priority)
		VALUES ($1, '月付', 'prepaid', 'monthly', 59.90, 66, 'CNY', 1, 1)`, fx.product); err != nil {
		t.Fatalf("计价方案: %v", err)
	}
	fx.undo = append(fx.undo, func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, fx.product)
	})
	a, b := fx.inst(""), fx.inst("")
	testsupport.OneConn(t)

	v, ret, reasons := Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: a, Target: fx.bEmail})
	if ret != code.Success {
		t.Fatalf("发起过户 code=%d %v", ret, reasons)
	}
	var price string
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT renewal_price::numeric(12,2)::text FROM instance_transfers WHERE id = $1`, v.Id).Scan(&price); err != nil || price != "66.00" {
		t.Errorf("过户单上的续费价 %s（%v），应为 66.00", price, err)
	}
	if _, ret, _ := Accept(ctx, fx.actorB(), v.Id); ret != code.Success {
		t.Errorf("接受过户 code=%d", ret)
	}
	v, ret, _ = Create(ctx, fx.actorA(), CreateReq{ServiceInstanceID: b, Target: fx.bEmail})
	if ret != code.Success {
		t.Fatalf("发起第二单 code=%d", ret)
	}
	if _, ret := Cancel(ctx, fx.actorA(), v.Id); ret != code.Success {
		t.Errorf("撤回过户 code=%d", ret)
	}
}
