package payment

import (
	"testing"

	"Printf/backend_template/pkg/plugin"
)

// 原路退回要管理员自己打款的渠道要声明出来（pay-24）；有退款接口的不能声明。USDT 见 manual_refund_paid_test.go。
func TestRefundIsManual(t *testing.T) {
	for _, c := range []struct {
		name string
		want bool
	}{{"offline", true}, {"epay", true}, {"alipay", false}} {
		p, ok := plugin.Get(c.name)
		pp, isPay := p.(plugin.PaymentPlugin)
		if !ok || !isPay {
			t.Fatalf("%s 没注册", c.name)
		}
		if got := plugin.RefundIsManual(pp); got != c.want {
			t.Errorf("%s：要自己打款=%v，应为 %v", c.name, got, c.want)
		}
	}
}
