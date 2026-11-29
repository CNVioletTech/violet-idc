// Package crm 租户详情页的聚合与 CRM 接口（管理端）：
// 客户摘要 / 资料扩展字段 / 跟进记录 / 客户分组 / 客户维度日志 / 通知日志 / 交易汇总 / 模拟登录。
//
// 全部手写路由，见 internal/app/common_routes.go 注册；权限点见 tools/seed/seedmenu。
// 按客户过滤一律走 tenant_id —— 业务表大多没有 user_id（见 repo.ResolveTenantFilter 的说明）。
package crm

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

const timeFmt = "YYYY-MM-DD HH24:MI:SS"

// tenantIDParam 取路径里的租户 id 并确认它存在（软删的视为不存在）。
// 返回 0 表示已经写好了错误响应，调用方直接 return。
func tenantIDParam(ctx context.Context, c *app.RequestContext) int64 {
	tid, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		utils.Error(ctx, c, code.CrmTenantNotFound)
		return 0
	}
	var n int
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT 1 FROM tenants WHERE id = $1 AND deleted_at IS NULL`, tid).Scan(&n); err != nil {
		utils.Error(ctx, c, code.CrmTenantNotFound)
		return 0
	}
	return tid
}

// pageArgs 解析 page/limit，钳制到 [1,200]。
func pageArgs(c *app.RequestContext) (page, limit int) {
	page, _ = strconv.Atoi(c.Query("page"))
	limit, _ = strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	return
}

// currentAdminName 取当前管理员用户名（审计留痕用）。
// 与 realname handler 同款写法：不 import biz/middleware，按方法集识别身份对象。
func currentAdminName(c *app.RequestContext) string {
	v, ok := c.Get("admin_id")
	if !ok || v == nil {
		return ""
	}
	if n, ok := v.(interface{ GetAdminName() string }); ok {
		return n.GetAdminName()
	}
	return ""
}

// trunc 按 rune 截断，避免超列宽把写入打挂。
func trunc(s string, n int) string {
	s = strings.TrimSpace(s)
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n])
}

func nz(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
