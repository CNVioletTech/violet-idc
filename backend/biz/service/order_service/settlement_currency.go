package order_service

import (
	"context"
	"strings"

	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgxpool"
)

// requestedCurrency 客户下单时选的结算币种（请求体里的 currency 字段）。
// 生成的请求结构体里没有这个字段，直接从原始 JSON 里取；没传就是空串。
func requestedCurrency(c *app.RequestContext) string {
	if c == nil {
		return ""
	}
	body := c.Request.Body()
	if len(body) == 0 {
		return ""
	}
	v, err := sonic.Get(body, "currency")
	if err != nil {
		return ""
	}
	s, _ := v.String()
	return strings.ToUpper(strings.TrimSpace(s))
}

// settleIn 确定订单的结算币种与折算：客户选了就按客户的，没选按计价方案的币种。
// 返回 (结算币种, 汇率「1 结算币 = N 本位币」, 客户实付的结算币金额)。
// 应付 payable 永远是本位币金额，这里只决定"用什么币收"。
func settleIn(ctx context.Context, db *pgxpool.Pool, requested, fallbackCode, fallbackRate, payable string) (string, string, string, error) {
	code := currency.Normalize(fallbackCode)
	rate := fallbackRate
	if requested != "" && currency.Normalize(requested) != code {
		code = currency.Normalize(requested)
		if currency.IsBase(code) {
			rate = "1"
		} else {
			r, err := currency.Rate(ctx, db, code)
			if err != nil {
				return "", "", "", err
			}
			rate = r.String()
		}
	}
	if currency.IsBase(code) {
		return code, "1", money.Normalize(payable), nil
	}
	if !money.IsPositive(rate) {
		r, err := currency.Rate(ctx, db, code)
		if err != nil {
			return "", "", "", err
		}
		rate = r.String()
	}
	amt := currency.FromBaseAt(payable, rate, currency.Decimals(ctx, db, code))
	if !money.IsPositive(amt) {
		// 0 小数位币种（JPY/KRW）遇上小额订单会折成 0：付款指引写"转账 0"、支付单币种与金额对不上。
		// 这种单按本位币结算。
		return currency.Base(), "1", money.Normalize(payable), nil
	}
	return code, rate, amt, nil
}

// settledGatewayAmount 网关这次要收多少：订单还差的本位币金额按订单锁定的汇率折成结算币。
func settledGatewayAmount(ctx context.Context, q postgres.Querier, remainingBase, orderCurrency, orderRate string) (string, string) {
	code := currency.Normalize(orderCurrency)
	if currency.IsBase(code) {
		return money.Normalize(remainingBase), code
	}
	return currency.FromBaseAt(remainingBase, orderRate, currency.Decimals(ctx, q, code)), code
}
