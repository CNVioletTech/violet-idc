// Package admininst 管理端实例控制台接口：主机信息 / 凭据 / 开通控制 / 财务字段 /
// 改配 / 转移 / 关联订单 / 任务与日志 / 插件自定义动作 / 面板直达。
//
// 手写路由，见 internal/app/common_routes.go（AdminJWTAuth + vmops.AdminOps + vmops.ActionLog）。
// 运维动词（电源/快照/重装…）不在这里：它们复用 biz/handler/vmops 同一组 handler。
package admininst

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/suspendreason"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

func instanceOf(ctx context.Context, c *app.RequestContext) *entity.ServiceInstance {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		return nil
	}
	si := repo.NewServiceInstanceRepo().FindByID(ctx, id)
	if si == nil {
		return nil
	}
	// Logs / Actions / RunAction 也挂在用户端 /api/v1/service-instances 下（vmops 组没有
	// AdminOps 标记）。那里必须校验归属，否则任何登录用户改个 id 就能读别人实例的
	// 操作日志（含来源 IP、参数）、对别人的机器执行插件动作。与 vmops.ownedInstance 同一口径。
	if !service_instance_service.IsAdminOps(ctx) {
		tid, _ := c.Get("tenant_id")
		if t, ok := tid.(int64); !ok || t <= 0 || si.TenantId != t {
			return nil
		}
	}
	return si
}

func adminActor(c *app.RequestContext) service_instance_service.TaskActor {
	return service_instance_service.TaskActor{Type: entity.ActorAdmin, ID: utils.CurrentAdminID(c)}
}

func bind(c *app.RequestContext, v any) bool {
	if len(c.Request.Body()) == 0 {
		return true
	}
	return sonic.Unmarshal(c.Request.Body(), v) == nil
}

func pageArgs(c *app.RequestContext) (int, int) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	return page, limit
}

// GetHost GET /:id/host
func GetHost(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, service_instance_service.HostViewOf(ctx, si))
}

// UpdateHost PUT /:id/host
func UpdateHost(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var in service_instance_service.HostPatchInput
	if !bind(c, &in) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.AdminUpdateHost(ctx, si, in); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, service_instance_service.HostViewOf(ctx, si))
}

// Credentials GET /:id/credentials —— 独立权限点，每次调用由 ActionLog 落 credentials.read
func Credentials(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	c.Response.Header.Set("Cache-Control", "no-store")
	utils.Ok(ctx, c, code.Success, service_instance_service.HostCredentials(ctx, si))
}

// Provision POST /:id/provision —— 重试开通 / 首次手动触发
func Provision(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	if si.Status == repo.ServiceInstanceStatusTerminated {
		utils.Error(ctx, c, code.VMNotRunnable)
		return
	}
	id, err := service_instance_service.RetryProvision(ctx, si, adminActor(c))
	if err != nil {
		if strings.Contains(err.Error(), "执行中") {
			utils.Error(ctx, c, code.ProvisionRetryBusy)
			return
		}
		utils.Error(ctx, c, code.VMOpFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"task_id": id})
}

// Activate POST /:id/activate —— 手工激活（body 同 PUT /host）
func Activate(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var in service_instance_service.HostPatchInput
	if !bind(c, &in) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.AdminActivate(ctx, si, in); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, service_instance_service.HostViewOf(ctx, si))
}

// Sync POST /:id/sync —— 拉取信息（同步执行）
func Sync(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	if err := service_instance_service.SyncHost(ctx, si); err != nil {
		utils.ErrorWithData(ctx, c, code.VMSyncFailed, map[string]any{"error": err.Error()})
		return
	}
	utils.Ok(ctx, c, code.Success, service_instance_service.HostViewOf(ctx, si))
}

// Tasks GET /:id/tasks
func Tasks(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	page, limit := pageArgs(c)
	list, total := service_instance_service.ListTasks(ctx, si.Id, page, limit)
	if list == nil {
		list = []entity.ProvisionTask{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// Logs GET /:id/logs
func Logs(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	page, limit := pageArgs(c)
	// 用户端（/api/v1/service-instances/:id/logs）：只给当前主人名下的记录、白名单字段，
	// 管理员的名字、IP、请求参数、渠道原话都不给。instanceOf 已校验 si 归当前租户。
	if !service_instance_service.IsAdminOps(ctx) {
		list, total := service_instance_service.ListClientActionLogs(ctx, si.Id, si.TenantId, page, limit)
		utils.SuccessPage(ctx, c, code.Success, total, list)
		return
	}
	list, total := service_instance_service.ListActionLogs(ctx, si.Id, page, limit)
	if list == nil {
		list = []entity.InstanceActionLog{}
	}
	utils.SuccessPage(ctx, c, code.Success, total, list)
}

// Actions GET /:id/actions —— 插件自定义动作声明
func Actions(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	scope := plugin.ActionScopeAdmin
	if !service_instance_service.IsAdminOps(ctx) {
		scope = plugin.ActionScopeUser
	}
	list, ret := service_instance_service.ListVMActions(ctx, si, scope)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// RunAction POST /:id/actions/:key
func RunAction(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var params map[string]any
	if !bind(c, &params) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	scope := plugin.ActionScopeAdmin
	if !service_instance_service.IsAdminOps(ctx) {
		scope = plugin.ActionScopeUser
	}
	res, ret := service_instance_service.RunVMAction(ctx, si, scope, c.Param("key"), params)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, res)
}

// PanelURL GET /:id/panel-url
func PanelURL(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	u, ret := service_instance_service.PanelURLOf(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"url": u})
}

// UpdateBilling PUT /:id/billing
func UpdateBilling(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var p service_instance_service.BillingPatch
	if !bind(c, &p) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.AdminUpdateBilling(ctx, si, p); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ChangeSpecs POST /:id/change-specs  {specs, sync_remote, reason}
func ChangeSpecs(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		Specs      map[string]any `json:"specs"`
		SyncRemote bool           `json:"sync_remote"`
		Reason     string         `json:"reason"`
	}
	if !bind(c, &b) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	warns := service_instance_service.AdminChangeSpecsWarnings(ctx, si, b.Specs)
	taskID, ret := service_instance_service.AdminChangeSpecs(ctx, si, b.Specs, b.SyncRemote, adminActor(c))
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	// warnings：改后的配置违反了哪些组合规则（只提示，已照改）
	if warns == nil {
		warns = []string{}
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"task_id": taskID, "warnings": warns})
}

// Transfer POST /:id/transfer  {tenant_id}
func Transfer(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		TenantId int64 `json:"tenant_id"`
	}
	if !bind(c, &b) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	notice, ret := service_instance_service.AdminTransfer(ctx, si, b.TenantId, adminActor(c))
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	if notice == nil {
		utils.Ok(ctx, c, code.Success, nil)
		return
	}
	// 本站已经转过去了，上游的归属由后台任务接着改：和暂停 / 恢复同一种提示
	utils.Ok(ctx, c, code.Success, map[string]any{"notice": notice})
}

// Related GET /:id/related —— 关联订单 / 首单摘要
func Related(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, service_instance_service.RelatedOrders(ctx, si.Id))
}

// Hosts GET /admin/service-instance-hosts?ids=1,2,3 —— 列表页批量补主机列
func Hosts(ctx context.Context, c *app.RequestContext) {
	var ids []int64
	for _, s := range strings.Split(c.Query("ids"), ",") {
		if id, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && id > 0 {
			ids = append(ids, id)
		}
	}
	if len(ids) > 500 {
		ids = ids[:500]
	}
	m := service_instance_service.ListHostViews(ctx, ids)
	out := make(map[string]*service_instance_service.HostView, len(m))
	for id, v := range m {
		out[strconv.FormatInt(id, 10)] = v
	}
	utils.Ok(ctx, c, code.Success, out)
}

// respondErr 回错并附渠道原话（槽由 vmops.ActionLog 中间件放入 c）。
func respondErr(ctx context.Context, c *app.RequestContext, ret int) {
	if v, ok := c.Get("vm_channel_err"); ok {
		if slot, ok := v.(*service_instance_service.ChannelErr); ok && slot.TextFor(ctx) != "" {
			utils.ErrorDetail(ctx, c, ret, slot.TextFor(ctx))
			return
		}
	}
	utils.Error(ctx, c, ret)
}

// UpdateSuspendReason PUT /api/v1/admin/service-instances/:id/suspend-reason {"customer_reason": "…"}
//
// 改已暂停实例的「给客户看的说明」（#100 第 6 项）：只改说明，不碰上游、不改状态、不动内部备注；空串恢复默认文案。
// 权限和「暂停」同一个权限点（middleware.adminAuthorityAliases），挂在管理端实例运维组，实例操作日志自动记一条
// suspend-reason.update。回包 data.suspend_reason 是客户现在看到的说明。
func UpdateSuspendReason(ctx context.Context, c *app.RequestContext) {
	si := instanceOf(ctx, c)
	if si == nil {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var req struct {
		CustomerReason *string `json:"customer_reason"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &req); err != nil || req.CustomerReason == nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.UpdateSuspendCustomerReason(ctx, si, *req.CustomerReason); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	reason := ""
	if fresh := repo.NewServiceInstanceRepo().FindByID(ctx, si.Id); fresh != nil {
		reason = suspendreason.Text(fresh.Status, fresh.BillingStatus, fresh.Extra)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"suspend_reason": reason})
}
