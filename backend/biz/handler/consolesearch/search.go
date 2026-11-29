// Package consolesearch 顶栏全局搜索的 HTTP 薄层（路由见 internal/app/console_modules.go）。
package consolesearch

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/search_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func types(c *app.RequestContext) []string {
	if s := strings.TrimSpace(c.Query("types")); s != "" {
		return strings.Split(s, ",")
	}
	return nil
}

// Search GET /api/v1/search?keyword=&types=instance,order&limit=5
func Search(ctx context.Context, c *app.RequestContext) {
	uid, _ := middleware.GetUserIDFromClaims(ctx, c)
	limit, _ := strconv.Atoi(c.Query("limit"))
	groups, ret := search_service.SearchUser(ctx, search_service.UserQuery{
		TenantID: middleware.TenantIDFromRequest(c), UserID: uid,
		SeesWholeTenant: middleware.TenantRoleIsManager(middleware.TenantRoleFromRequest(c)),
		Keyword:         c.Query("keyword"), Limit: limit,
	}, types(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"keyword": strings.TrimSpace(c.Query("keyword")), "groups": groups})
}

// Types GET /api/v1/search/types
func Types(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, map[string]any{"list": search_service.UserTypes()})
}

// AdminSearch GET /api/v1/admin/search?keyword=&types=&limit=
// 结果类型按权限点过滤：没有「客户-查看」的管理员搜不出客户，以此类推。
func AdminSearch(ctx context.Context, c *app.RequestContext) {
	limit, _ := strconv.Atoi(c.Query("limit"))
	adminID, _ := middleware.GetAdminIDFromContext(ctx, c)
	can := func(a string) bool { return middleware.AdminCan(ctx, c, a) }
	groups, ret := search_service.SearchAdmin(ctx, search_service.AdminQuery{
		AdminID: adminID, Keyword: c.Query("keyword"), Limit: limit,
	}, can, types(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"keyword": strings.TrimSpace(c.Query("keyword")), "groups": groups})
}

// AdminTypes GET /api/v1/admin/search/types
func AdminTypes(ctx context.Context, c *app.RequestContext) {
	can := func(a string) bool { return middleware.AdminCan(ctx, c, a) }
	utils.Ok(ctx, c, code.Success, map[string]any{"list": search_service.AdminTypes(can)})
}
