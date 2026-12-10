package crm

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/tenant_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// SetRealNameStatus POST /api/v1/admin/tenants/:id/real-name-status  {status: 0|1, reason}
//
// 后台手工设置实名状态（两个版本都有）：必须填原因，改状态 + 变更记录 + 操作日志同一个事务，
// 见 tenant_service/real_name_status.go。权限点 admin:tenants::real-name-status:post（单独授权）。
func SetRealNameStatus(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	var b struct {
		Status *int32 `json:"status"`
		Reason string `json:"reason"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Status == nil {
		utils.Error(ctx, c, code.TenantRealNameStatusInvalid)
		return
	}
	res, ret := tenant_service.SetRealNameStatus(ctx, tid, *b.Status, b.Reason, tenant_service.RealNameActor{
		AdminId:   utils.CurrentAdminID(c),
		AdminName: currentAdminName(c),
		Ip:        c.ClientIP(),
		Url:       string(c.Request.URI().Path()),
		Method:    string(c.Method()),
		UserAgent: string(c.UserAgent()),
	})
	if ret != code.TenantSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, res)
}

// RealNameStatusLogs GET /api/v1/admin/tenants/:id/real-name-status/logs?page=&limit=
//
// 某个客户的实名状态手工变更记录。权限沿用「租户-详情」（admin:tenants::get，见 middleware.adminAuthorityAliases）。
func RealNameStatusLogs(ctx context.Context, c *app.RequestContext) {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	page, limit := pageArgs(c)
	list, total, ret := tenant_service.ListRealNameLogs(ctx, tid, page, limit)
	if ret != code.TenantSuccess {
		utils.Error(ctx, c, ret)
		return
	}
	utils.SuccessPage(ctx, c, code.TenantSuccess, total, list)
}
