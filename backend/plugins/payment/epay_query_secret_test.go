package payment

// 易支付查单把商户密钥放在查询串里（协议如此），网络出错时报错文字里不能带出密钥（cr-1210 pay-07：
// Go 的 *url.Error 会带上完整请求地址，补单接口会把它写进日志）。

import (
	"context"
	"strings"
	"testing"
)

func TestEpayQuery_TransportErrorDoesNotLeakKey(t *testing.T) {
	const key = "EPAYKEY-fix2602-0123456789abcdef"
	p := epayPlugin{cfgOverride: map[string]string{"base_url": "https://pay.example.com", "pid": "1001", "key": key}}
	// 请求还没发出去就被取消：和超时、连不上一样是传输层错误，不用连网
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := p.Query(ctx, "PAY9004")
	if err == nil {
		t.Fatal("取消了的请求应报错")
	}
	if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "key=") {
		t.Fatalf("报错里带着易支付商户密钥：%v", err)
	}
	if !strings.Contains(err.Error(), "context canceled") {
		t.Fatalf("底层原因应保留：%v", err)
	}
}
