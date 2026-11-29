package payment

import (
	"context"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

// 网关只收的币种恰好是本位币：直接收本位币记账额，不做「结算币→本位币」的往返换算
// （往返两次取整后几乎不可能等于记账额，回调核对必然失败）。
func TestChargeIn_BaseAmountWhenTargetIsBase(t *testing.T) {
	req := plugin.PaymentRequest{Amount: "100.00", Currency: "USD", BaseAmount: "699.99"}
	got, err := chargeIn(context.Background(), req, "CNY", "支付宝")
	if err != nil || got != "699.99" {
		t.Fatalf("want 699.99, got %q err=%v", got, err)
	}
	// 请求币种就是目标币种：原样
	got, err = chargeIn(context.Background(), plugin.PaymentRequest{Amount: "12.5", Currency: "CNY", BaseAmount: "99"}, "CNY", "x")
	if err != nil || got != "12.50" {
		t.Fatalf("want 12.50, got %q err=%v", got, err)
	}
}
