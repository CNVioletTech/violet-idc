package realname

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/realname_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminRecords GET /api/v1/admin/real-name/records?status=&keyword=&tenant_type=&page=&limit=
//
// 「实名认证 › 全部记录」（2.6.0.0）：所有客户的实名状态，证件号打码。权限点 admin:real-name:records:get，
// 升级时自动授给有「实名待审-查看」的角色。返回 {list, count, status_counts}。
func AdminRecords(ctx context.Context, c *app.RequestContext) {
	status := -1
	if s := strings.TrimSpace(c.Query("status")); s != "" {
		if n, err := strconv.Atoi(s); err == nil && n >= 0 && n <= 3 {
			status = n
		}
	}
	tt, _ := strconv.Atoi(c.Query("tenant_type"))
	if tt != 1 && tt != 2 {
		tt = 0
	}
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	res, err := realname_service.ListRecords(ctx, realname_service.RecordFilter{
		Status: status, Keyword: c.Query("keyword"), TenantType: tt, Page: page, Limit: limit,
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "AdminRecords: %v", err)
		utils.Error(ctx, c, code.TenantNotFound)
		return
	}
	utils.Ok(ctx, c, code.TenantSuccess, res)
}
