package vmops

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// FeeRecords GET /v1/service-instances/:id/fee-records?page=&limit=（2.6.1 #110 A10）
//
// 客户实例详情「费用」页签：这台实例的订单 + 后付费账单，带支付方式和第三方交易号。
// 只读，子账号只读 / 财务角色也能看（TenantResolver 只拦写操作）。
func FeeRecords(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	utils.Ok(ctx, c, code.Success, service_instance_service.ListFeeRecords(ctx, si.Id, si.TenantId, page, limit))
}
