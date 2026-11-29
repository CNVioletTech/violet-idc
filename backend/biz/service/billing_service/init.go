package billing_service

import (
	"context"
	"sync"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/repo"

	"github.com/cloudwego/hertz/pkg/app"
)

var (
	svc  *BillingService
	once sync.Once
)

type BillingService struct {
	billingRepo repo.BillingRepo
	tenantRepo  repo.TenantRepo
}

func Get() *BillingService {
	once.Do(func() {
		svc = &BillingService{
			billingRepo: repo.NewBillingRepo(),
			tenantRepo:  repo.NewTenantRepo(),
		}
	})
	return svc
}

// findTenantIDByUserID 解析当前请求的租户 ID。
// 优先取 TenantResolver 注入的上下文（含子账号成员解析），
// 回退按所有者直查（老调用路径/未挂中间件的场景）。找不到时返回 0。
func (s *BillingService) findTenantIDByUserID(ctx context.Context, c *app.RequestContext, userID int64) int64 {
	if c != nil {
		if tid := middleware.TenantIDFromRequest(c); tid > 0 {
			return tid
		}
	}
	if userID <= 0 || s.tenantRepo == nil {
		return 0
	}
	t := s.tenantRepo.FindByUserId(ctx, userID)
	if t == nil {
		return 0
	}
	return t.Id
}
