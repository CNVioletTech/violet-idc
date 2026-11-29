package repo

import "testing"

// 这条规则出过一次真实资损：余额支付的订单申请退款（refund_method 默认 "original"）
// 走的老逻辑是 strings.Contains(remark, "balance")，匹配不上 → 余额一分不退，
// 但 refunds.status 已置完成、transaction_records 已记 -amount，
// 三表对账时「流水写了、钱没退」。这里把判定钉死。
func TestRefundToBalance(t *testing.T) {
	cases := []struct {
		name         string
		payType      string
		payMethod    string
		refundMethod string
		want         bool
	}{
		// 触发过资损的那一条
		{"余额支付+original退款", "pay", "balance", "original", true},
		{"余额支付+空退款方式", "pay", "balance", "", true},
		{"内部支付", "pay", "internal", "original", true},
		{"显式指定退余额", "pay", "alipay", "balance", true},
		{"显式指定退余额-大小写与空格", "pay", "alipay", " Balance ", true},

		// 有外部渠道的，由插件原路退回 / 财务手工打款，不能再往余额里加
		{"支付宝原路退回", "pay", "alipay", "original", false},
		{"微信原路退回", "pay", "wechat", "original", false},
		{"USDT 手工打款", "pay", "usdt", "original", false},
		{"线下对公手工打款", "pay", "offline", "original", false},

		// 充值单退款由「充值退款扣减」分支处理，这里再加一遍就是凭空生钱
		{"充值单退款不退余额", "recharge", "alipay", "original", false},
		{"充值单即使写了 balance 也不退余额", "recharge", "usdt", "balance", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := refundToBalance(tc.payType, tc.payMethod, tc.refundMethod); got != tc.want {
				t.Fatalf("refundToBalance(%q,%q,%q) = %v, want %v",
					tc.payType, tc.payMethod, tc.refundMethod, got, tc.want)
			}
		})
	}
}
