package order_service

import (
	"context"
	"sync"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// checkOpenAPIQuota 开放供货 API 的下单风控。
//
// 只对携带 API Key 的请求生效——网页端下单不走这里。
// 一把 key 一旦签发，如果不限商品、不限金额，下游系统出个 bug 或者 key 泄露，
// 损失是没有上界的：一夜之间刷出几千台机器，上游照单开通、照单扣代理商余额。
//
// 三道闸，任何一道没配（0 / 空数组）就跳过，兼容既有 key：
//  1. 商品白名单：这把 key 只能进指定的货
//  2. 单笔上限：挡住"一次下一千台"
//  3. 单日累计：挡住"一晚上下一千次，每次一台"
//
// 返回 (状态码, release)。**release 必须在订单落库之后调用**（调用方
// defer + 显式调用各一次，幂等）：单日额度是"先查 orders 的 SUM，再往
// orders 里插一行"，两步之间没有任何互斥时，同一把 key 的 N 个并发请求
// 会同时读到同一个 SUM 全部放行——额度形同虚设（1000 元/日的 key 并发
// 100 次能下出 100 单）。这里在 api_keys 行上开一个事务并 FOR UPDATE，
// 把锁一直握到调用方把订单插进去为止，后来者的 SUM 必然看得到前一单。
//
// 配置/统计查询失败一律 fail-closed 拒绝。此前是 fail-open 放行，理由写着
// "一次查询抖动不该拒绝正常进货"——但风控闸门放行的代价没有上界（额度静默
// 失效，攻击者只要能让这条查询失败就能无限下单），而拒绝的代价是下游重试一次。
func checkOpenAPIQuota(ctx context.Context, c *app.RequestContext, productID int64, payable string) (int, func()) {
	noop := func() {}
	if c == nil {
		return code.OrderSuccess, noop
	}
	v, ok := c.Get(middleware.CtxKeyApiKeyID)
	if !ok {
		return code.OrderSuccess, noop // 非开放 API 调用
	}
	apiKeyID, _ := v.(int64)
	if apiKeyID <= 0 {
		return code.OrderSuccess, noop
	}

	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "[OPENAPI] 开启风控事务失败 key=%d: %v", apiKeyID, err)
		return code.OpenApiDailyLimitExceeded, noop
	}
	// 只读事务，用 Rollback 释放行锁即可；sync.Once 保证调用方
	// 「显式 release + defer release」不会重复回滚。
	var once sync.Once
	release := func() { once.Do(func() { _ = tx.Rollback(ctx) }) }

	// 锁等待要有上界：这把锁横跨调用方的订单插入，插入用的是连接池里的
	// 另一条连接。不设上界时，同一把 key 的大量并发会把连接池全部占在
	// 等锁上，持锁者反而拿不到插入用的连接。3s 内等不到就按超限拒绝。
	if _, err := tx.Exec(ctx, `SET LOCAL lock_timeout = '3s'`); err != nil {
		hlog.CtxWarnf(ctx, "[OPENAPI] 设置 lock_timeout 失败 key=%d: %v", apiKeyID, err)
	}

	var (
		scopeRaw string
		maxOrder string
		dailyCap string
	)
	// FOR UPDATE：既取风控配置，又把这把 key 的下单串行化。
	if err := tx.QueryRow(ctx, `
		SELECT COALESCE(product_scope::text, '[]'), max_order_amount::text, daily_amount_limit::text
		FROM api_keys WHERE id = $1 FOR UPDATE`, apiKeyID).Scan(&scopeRaw, &maxOrder, &dailyCap); err != nil {
		hlog.CtxErrorf(ctx, "[OPENAPI] 读取密钥风控配置失败 key=%d: %v", apiKeyID, err)
		release()
		return code.OpenApiDailyLimitExceeded, noop
	}

	// 1) 商品白名单
	var scope []int64
	if err := sonic.Unmarshal([]byte(scopeRaw), &scope); err == nil && len(scope) > 0 {
		allowed := false
		for _, id := range scope {
			if id == productID {
				allowed = true
				break
			}
		}
		if !allowed {
			hlog.CtxWarnf(ctx, "[OPENAPI] 密钥 %d 无权购买商品 %d", apiKeyID, productID)
			release()
			return code.OpenApiProductNotAllowed, noop
		}
	}

	// 2) 单笔上限
	if money.IsPositive(maxOrder) && money.Cmp(payable, maxOrder) > 0 {
		hlog.CtxWarnf(ctx, "[OPENAPI] 密钥 %d 单笔超限: %s > %s", apiKeyID, payable, maxOrder)
		release()
		return code.OpenApiOrderAmountExceeded, noop
	}

	// 3) 单日累计。按「今天这把 key 已下单金额 + 本单」判断。
	//
	// 只统计本密钥下的单：额度配在密钥上，把同租户网页端下的单也算进来
	// 会让运营莫名其妙地被自己的手动下单挤掉配额。订单在创建时把
	// api_key_id 写进 extra，这里据此归集。
	//
	// 取订单而不是支付：下了单不付也占额度，否则刷单照样能把上游的
	// 开通队列和库存堆满。已取消/已退款/已关闭（status 2/3/4）的单释放额度——
	// 下游试错下错再取消，不该把当天的配额永久烧掉。
	//
	// orders 没有软删列，别照搬别处的 deleted_at IS NULL：整条查询会报错，
	// 而报错现在是 fail-closed 拒绝（以前是静默放行，额度等于没配）。
	if money.IsPositive(dailyCap) {
		var todaySum string
		if err := tx.QueryRow(ctx, `
			SELECT COALESCE(SUM(payable_amount), 0)::text
			FROM orders
			WHERE (extra->>'api_key_id')::bigint = $1
			  AND created_at >= date_trunc('day', NOW())
			  AND status NOT IN (2, 3, 4)`, apiKeyID).Scan(&todaySum); err != nil {
			hlog.CtxErrorf(ctx, "[OPENAPI] 统计当日下单额失败 key=%d: %v", apiKeyID, err)
			release()
			return code.OpenApiDailyLimitExceeded, noop
		}
		if money.Cmp(money.Add(todaySum, payable), dailyCap) > 0 {
			hlog.CtxWarnf(ctx, "[OPENAPI] 密钥 %d 当日超限: %s + %s > %s",
				apiKeyID, todaySum, payable, dailyCap)
			release()
			return code.OpenApiDailyLimitExceeded, noop
		}
	}

	return code.OrderSuccess, release
}
