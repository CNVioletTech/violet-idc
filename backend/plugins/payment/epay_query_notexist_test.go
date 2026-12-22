package payment

// 易支付查单遇到「没有这笔单」要认成 plugin.ErrTradeNotExist（2.6.3.1 第二轮复核 N2a）：易支付下单只拼一个 submit.php
// 跳转地址，客户的浏览器打开它易支付那边才有这笔单；没打开过就查单，常见实现的 api.php?act=order 回
// {"code":-1,"msg":"订单号不存在"}。认不出来时订单服务把它当「暂时查不清」，放弃付款的订单过期后要挂 24 小时才取消。
// 商户号 / 密钥错之类的报错照旧是普通错误（查不清），不能当成「没付」。
// 「商户订单号」说的就是 out_trade_no，「商户订单号不存在」也是「没有这笔单」（第三轮复核 三-P2-3）。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func epayQueryWith(t *testing.T, body string) error {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(body))
	}))
	defer srv.Close()
	p := epayPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "pid": "1001", "key": "k"}}
	_, err := p.Query(context.Background(), "PAY1797000000000000001")
	return err
}

func TestEpayQuery_OrderNotExist_IsTradeNotExist(t *testing.T) {
	for _, body := range []string{
		`{"code":-1,"msg":"订单号不存在"}`,
		`{"code":-1,"msg":"订单不存在"}`,
		`{"code":"-1","msg":"该订单号不存在！"}`,
		`{"code":0,"msg":"交易不存在"}`,
		`{"code":-1,"msg":"Order not exist"}`,
		`{"code":-1,"msg":"商户订单号不存在"}`,
		`{"code":-1,"msg":"该商户订单号不存在！"}`,
		`{"code":-1,"msg":"merchant order not exist"}`,
	} {
		if err := epayQueryWith(t, body); !errors.Is(err, plugin.ErrTradeNotExist) {
			t.Errorf("%s：网关明说没有这笔单，应回 ErrTradeNotExist，得到 %v", body, err)
		}
	}
}

func TestEpayQuery_OtherFailures_StayUnclear(t *testing.T) {
	for _, body := range []string{
		`{"code":-1,"msg":"商户不存在"}`,
		`{"code":-1,"msg":"KEY校验失败"}`,
		`{"code":-2,"msg":"商户订单号不能为空"}`,
		`{"code":-1,"msg":"merchant not exist"}`,
		`{"code":-1,"msg":"商户订单号不存在，商户号错误"}`,
		`{"code":-1,"msg":"订单不存在或签名错误"}`,
		`{"code":-1,"msg":"pid 不存在"}`,
		`<html>502 Bad Gateway</html>`,
	} {
		err := epayQueryWith(t, body)
		if err == nil || errors.Is(err, plugin.ErrTradeNotExist) {
			t.Errorf("%s：不是「没有这笔单」，应是普通错误（查不清），得到 %v", body, err)
		}
	}
}

func TestEpayQuery_UnpaidAndPaid(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("out_trade_no") == "PAID" {
			_, _ = w.Write([]byte(`{"code":1,"status":1,"trade_no":"2026T1","money":"88.00"}`))
			return
		}
		_, _ = w.Write([]byte(`{"code":1,"status":0,"trade_no":"2026T2","money":"88.00"}`))
	}))
	defer srv.Close()
	p := epayPlugin{cfgOverride: map[string]string{"base_url": srv.URL, "pid": "1001", "key": "k"}}
	if res, err := p.Query(context.Background(), "UNPAID"); err != nil || res == nil || res.Paid {
		t.Fatalf("打开过付款页没付：应是没付、不报错：%+v %v", res, err)
	}
	if res, err := p.Query(context.Background(), "PAID"); err != nil || res == nil || !res.Paid || res.TotalAmount != "88.00" {
		t.Fatalf("已付：%+v %v", res, err)
	}
}

// 文案边界：带「商户」的只排除说商户号本身的（商户不存在、商户号错），「商户订单号 / 商户单号」不算。
func TestEpayTradeNotExist_MerchantOrderNoWording(t *testing.T) {
	for msg, want := range map[string]bool{
		"订单号不存在":             true,
		"商户订单号不存在":           true,
		"该商户订单号不存在！":         true,
		"商户单号不存在":            true,
		"商户不存在":              false,
		"商户订单号不能为空":          false,
		"商户号不存在":             false,
		"订单不存在或密钥错误":         false,
		"Merchant not exist": false,
	} {
		if got := epayTradeNotExist(msg); got != want {
			t.Errorf("%q：认成「没有这笔单」=%v，应为 %v", msg, got, want)
		}
	}
}
