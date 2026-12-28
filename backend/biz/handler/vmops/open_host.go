package vmops

import (
	"context"
	"slices"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/accesskey_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// OpenHost GET /api/open/v1/instances/:id/host —— 开放接口看机器的 IP、登录账号、系统、电源态（#127）。
//
// password 只给「管理资源」范围、且创建人是所有者 / 管理员的密钥；其余的只有 has_password。
// 面板地址、渠道名、上游编号不给。
func OpenHost(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	service_instance_service.SyncHostIfStale(ctx, si, 2*time.Minute)
	out := map[string]any{}
	if v := service_instance_service.HostViewFor(ctx, si); v != nil {
		out = map[string]any{
			"main_ip": v.MainIp, "extra_ips": v.ExtraIps, "ipv6": v.Ipv6, "hostname": v.Hostname, "username": v.Username,
			"port": v.Port, "os_name": v.OsName, "os_icon": v.OsIcon, "power_status": v.PowerStatus, "has_password": v.HasPassword,
		}
	}
	if keyMayManage(c) && middleware.TenantRoleIsManager(middleware.TenantRoleFromRequest(c)) {
		cred := service_instance_service.HostCredentials(ctx, si)
		if pw, _ := cred["password"].(string); pw != "" {
			out["password"], out["has_password"] = pw, true
		}
	}
	c.Response.Header.Set("Cache-Control", "no-store")
	utils.Ok(ctx, c, code.Success, out)
}

// OpenCapabilities GET /api/open/v1/instances/:id/capabilities —— 这把密钥能对这台机器做什么（#127）。
// 键与控制台的 /capabilities 相同；密钥没有「管理资源」范围、机器不在运行中的，全是 false。
func OpenCapabilities(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	caps := service_instance_service.VMCapabilities(ctx, si)
	if !keyMayManage(c) {
		for k := range caps {
			caps[k] = false
		}
	}
	utils.Ok(ctx, c, code.Success, caps)
}

// keyMayManage 密钥（和创建人当前的角色求交之后）有没有「管理资源」范围。
func keyMayManage(c *app.RequestContext) bool {
	v, _ := c.Get(accesskey_service.CtxKeyScopes)
	scopes, _ := v.([]string)
	return slices.Contains(scopes, accesskey_service.ScopeManage)
}
