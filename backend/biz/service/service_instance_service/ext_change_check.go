package service_instance_service

import (
	"context"
	"sync"

	"Printf/backend_template/pkg/code"

	"github.com/jackc/pgx/v5"
)

// ExtChangeChecker 付款前核对订单里非商品的变更行（企业邮箱续费、加用户…）还能不能按原价付，由业务包在 init() 里登记。
// 在锁住订单行的事务里调，约定同 CheckChangeOrder：没有自己的行回 Success，没查成回 SystemError，其余是给客户看的错误码。
type ExtChangeChecker func(ctx context.Context, tx pgx.Tx, orderID int64) int

var (
	extChangeMu    sync.RWMutex
	extChangeCheck = map[string]ExtChangeChecker{}
)

// RegisterExtChangeChecker 登记一个非商品变更行的付款核对。
func RegisterExtChangeChecker(name string, fn ExtChangeChecker) {
	extChangeMu.Lock()
	extChangeCheck[name] = fn
	extChangeMu.Unlock()
}

func runExtChangeCheckers(ctx context.Context, tx pgx.Tx, orderID int64) int {
	extChangeMu.RLock()
	defer extChangeMu.RUnlock()
	for _, fn := range extChangeCheck {
		if rc := fn(ctx, tx, orderID); rc != code.Success {
			return rc
		}
	}
	return code.Success
}
