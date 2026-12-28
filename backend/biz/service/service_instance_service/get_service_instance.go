package service_instance_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/biz/service/accesskey_service"
	"Printf/backend_template/pkg/code"
	"context"
	"slices"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// GetServiceInstance 用户端服务实例详情（带租户校验）
//
// 用户端路由挂的是 JWTAuthOptional，匿名请求同样会进到这里，因此租户必须
// fail-closed：取不到租户一律当作查不到实例，绝不能退化成「不加租户条件」的全表查询。
func (s *ServiceInstanceService) GetServiceInstance(ctx context.Context, c *app.RequestContext, req *service_instance.GetServiceInstanceReq) (*service_instance.ServiceInstanceInfo, int) {
	tenantId, ok := requireTenant(c)
	if !ok {
		hlog.CtxWarnf(ctx, "GetServiceInstance rejected: missing tenant, id=%v", req.Id)
		return nil, code.ServiceInstanceNotFound
	}

	result := s.service_instanceRepo.GetServiceInstance(ctx, req.Id, tenantId)
	if result == nil {
		hlog.CtxWarnf(ctx, "ServiceInstance not found, id=%v", req.Id)
		return nil, code.ServiceInstanceNotFound
	}

	// 用户端详情是唯一会把初始密码解密回明文的出口（列表/管理端都不解），
	// 用户就是靠这个页面拿到第一次登录的口令。
	//
	// 正因为是"唯一出口"，这里必须按租户内角色分流。TenantResolver 的
	// sensitiveReadFragments 只挡住了 /console 与 /ssl/*，这条 GET 不在其列，
	// 于是 readonly / finance 子账号打开实例详情就能读到机器的 root 明文密码 ——
	// 比 /console 那张一次性凭据更彻底（密码不会随会话失效），而且看上去
	// 只是"只读子账号在只读页面上做了一次只读操作"，审计里毫无异常。
	//
	// owner/admin 是租户的管理者，本来就该拿到开机口令；受限子账号走不解密的
	// 那条路径，页面其余信息（规格、到期时间、状态）照常可见。
	//
	// 开放接口再看一层密钥范围：没有「管理资源」的密钥只能看，拿不到登录密码（和 /instances/:id/host 同一口径）。
	// 重置密码之后这里就是现用的密码，不只是开通时那个。
	var info *service_instance.ServiceInstanceInfo
	if !middleware.TenantRoleIsManager(middleware.TenantRoleFromRequest(c)) || !keyMayReadSecrets(c) {
		info = instanceToProto(result)
	} else {
		info = instanceToProtoWithSecrets(result)
	}
	hideAdminFields(info)
	// 详情也补商品名（以前只有列表补）；商品删了照样显示原名
	enrichInstanceProducts(ctx, []*service_instance.ServiceInstanceInfo{info})
	// 地域 / 可用区 / 线路（第三步一期）
	enrichInstancePlacements(ctx, []*service_instance.ServiceInstanceInfo{info})
	return info, code.Success
}

// keyMayReadSecrets 用访问密钥来的请求，密钥有没有「管理资源」范围；不是用密钥来的（网站登录）不管。
func keyMayReadSecrets(c *app.RequestContext) bool {
	v, byKey := c.Get(accesskey_service.CtxKeyScopes)
	if !byKey {
		return true
	}
	scopes, _ := v.([]string)
	return slices.Contains(scopes, accesskey_service.ScopeManage)
}
