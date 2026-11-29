package service_instance_service

import (
	"context"
	"sync"

	"Printf/backend_template/biz/model/entity"
)

// ExtFulfiller 订单里非商品行（域名、企业邮箱…）的履约器，由业务包在 init() 里登记。
//
// ProvisionFromOrder 认领订单后先调全部履约器，再按 order_items 逐条开通商品。
// 履约器自己判断这张订单有没有它的行：没有回 handled=false。
//
// 约定：
//   - 必须幂等：MQ 重投、内联兜底、对账补偿都可能再次进来（认领被退回时）。
//   - 只做「把这张单的行转成本业务的待办」这种本地、快速的事（如落上游任务），
//     不在这里同步调上游；上游失败、退款、挂起由业务自己的任务系统处理，不要返回 error。
//   - 返回 error 只表示本地落库失败、需要重跑：纯非商品订单会退回认领让对账任务重来。
type ExtFulfiller func(ctx context.Context, ord *entity.Order) (handled bool, err error)

var (
	extFulfillMu sync.RWMutex
	extFulfill   []namedFulfiller
)

type namedFulfiller struct {
	name string
	fn   ExtFulfiller
}

// RegisterExtFulfiller 登记一个非商品行履约器。
func RegisterExtFulfiller(name string, fn ExtFulfiller) {
	if fn == nil {
		return
	}
	extFulfillMu.Lock()
	extFulfill = append(extFulfill, namedFulfiller{name: name, fn: fn})
	extFulfillMu.Unlock()
}

// runExtFulfillers 逐个调用履约器。handled：至少一个履约器认领了这张单的行。
func runExtFulfillers(ctx context.Context, ord *entity.Order) (handled bool, firstErr error) {
	extFulfillMu.RLock()
	list := append([]namedFulfiller(nil), extFulfill...)
	extFulfillMu.RUnlock()
	for _, f := range list {
		h, err := f.fn(ctx, ord)
		handled = handled || h
		if err != nil && firstErr == nil {
			firstErr = err
		}
	}
	return handled, firstErr
}
