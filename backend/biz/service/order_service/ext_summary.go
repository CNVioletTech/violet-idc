package order_service

import (
	"context"
	"sync"

	"Printf/backend_template/biz/model/hertz/order"
)

// ExtOrderSummarizer 给「没有商品明细的订单」（纯域名单等非商品订单）一个展示名，
// 由业务包登记（见 cart_service/ext_lines.go）。返回 order_id → 展示名（如「域名注册 example.com 等 3 个」）。
type ExtOrderSummarizer func(ctx context.Context, orderIDs []int64) map[int64]string

var (
	extSumMu sync.RWMutex
	extSums  []ExtOrderSummarizer
)

// RegisterExtOrderSummarizer 登记一个非商品订单的展示名来源。
func RegisterExtOrderSummarizer(fn ExtOrderSummarizer) {
	if fn == nil {
		return
	}
	extSumMu.Lock()
	extSums = append(extSums, fn)
	extSumMu.Unlock()
}

// applyExtSummaries 订单列表/详情里商品名为空的行，问各业务要一个展示名。
func applyExtSummaries(ctx context.Context, infos []*order.OrderInfo) {
	extSumMu.RLock()
	fns := append([]ExtOrderSummarizer(nil), extSums...)
	extSumMu.RUnlock()
	if len(fns) == 0 {
		return
	}
	var ids []int64
	for _, info := range infos {
		if info != nil && info.Id > 0 && info.ProductName == "" {
			ids = append(ids, info.Id)
		}
	}
	if len(ids) == 0 {
		return
	}
	for _, fn := range fns {
		names := fn(ctx, ids)
		for _, info := range infos {
			if info != nil && info.ProductName == "" {
				if n := names[info.Id]; n != "" {
					info.ProductName = n
				}
			}
		}
	}
}
