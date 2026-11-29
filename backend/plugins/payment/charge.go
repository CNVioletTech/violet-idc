package payment

import (
	"context"
	"fmt"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
)

// chargeIn 把支付请求的金额换成网关只认的币种（支付宝/微信/易支付只收 CNY）。
// 请求币种就是目标币种时原样返回；否则按当前汇率换，换不了就报一句运营看得懂的话。
func chargeIn(ctx context.Context, req plugin.PaymentRequest, target, gatewayName string) (string, error) {
	from := currency.Normalize(req.Currency)
	if from == target {
		return money.Normalize(req.Amount), nil
	}
	// 网关要的币种就是本位币：直接收记账额，不走「结算币→本位币」的往返换算
	if currency.IsBase(target) && money.IsPositive(req.BaseAmount) {
		return money.Normalize(req.BaseAmount), nil
	}
	if globals.DB == nil || globals.DB.Pool == nil {
		return "", fmt.Errorf("%s 只收 %s，但数据库不可用，无法把 %s 换算成 %s", gatewayName, target, from, target)
	}
	amt, err := currency.Convert(ctx, globals.DB.Pool, req.Amount, from, target)
	if err != nil {
		return "", fmt.Errorf("%s 只收 %s，%s 无法换算成 %s：请在「币种管理」给 %s 录入汇率（%v）",
			gatewayName, target, from, target, target, err)
	}
	return amt, nil
}

// fill 把实际收款金额写回结果，供调用方更新支付单。
func fill(res *plugin.PaymentResult, amount, cur string) *plugin.PaymentResult {
	if res != nil {
		res.ChargedAmount, res.ChargedCurrency = amount, cur
	}
	return res
}

// amountUnit 付款指引里金额后面写什么：人民币写「元」，其它币种写代码。
func amountUnit(cur string) string {
	code := currency.Normalize(cur)
	if code == "CNY" {
		return "元"
	}
	return code
}
