// Package vmops 租户实例自助运维接口（电源操作 / 远端状态）。
// 手写路由，见 internal/app/common_routes.go 注册（JWTAuth + TenantResolver）。
//
// 子账号：电源操作属非财务写操作，finance/readonly 会被 TenantResolver
// 的角色守卫拦下，owner/admin 放行——正好是想要的语义。
package vmops

import (
	"context"
	"regexp"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// ownedInstance 归属校验：实例存在且属于当前租户。
//
// 管理端镜像路由（AdminOps 中间件把 ctx 打了标）不做租户校验：管理员按 id 直取，
// 同一组 handler 因此可以同时挂在用户端与管理端两个路由组下。
func ownedInstance(ctx context.Context, c *app.RequestContext) (siID int64, si *entity.ServiceInstance, ok bool) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		return 0, nil, false
	}
	existing := repo.NewServiceInstanceRepo().FindByID(ctx, id)
	if existing == nil {
		return 0, nil, false
	}
	if service_instance_service.IsAdminOps(ctx) {
		return id, existing, true
	}
	tid := int64(0)
	if v, has := c.Get("tenant_id"); has {
		tid, _ = v.(int64)
	}
	if tid <= 0 || existing.TenantId != tid {
		return 0, nil, false
	}
	return id, existing, true
}

var validActions = map[string]bool{
	plugin.PowerStart:      true,
	plugin.PowerStop:       true,
	plugin.PowerReboot:     true,
	plugin.PowerHardStop:   true,
	plugin.PowerHardReboot: true,
}

// Power POST /v1/service-instances/:id/power  body: {"action":"start|stop|reboot"}
func Power(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		Action string `json:"action"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if !validActions[b.Action] {
		utils.Error(ctx, c, code.VMInvalidAction)
		return
	}
	if ret := service_instance_service.PowerInstance(ctx, si, b.Action); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// RemoteStatus GET /v1/service-instances/:id/remote-status
func RemoteStatus(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	st, ret := service_instance_service.RemoteStatusOf(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	metrics := st.Metrics
	if !service_instance_service.IsAdminOps(ctx) {
		metrics = customerMetrics(metrics)
	}
	utils.Ok(ctx, c, code.Success, map[string]any{
		"status":  st.Status,
		"metrics": metrics,
	})
}

// customerMetrics 客户端、开放接口回给客户的远端指标：只留 customerMetricKeys 里的键（2.6.3.1 C9）。
// 转售渠道在 metrics 里放了我们在上游那一单的到期时间、上游状态（zjmf / 老魔方财务的 upstream_status、
// upstream_due_time，通用上游的 upstream_expires_at）、计费状态（PVE 云的 billing_state），那不是客户的，客户看了会
// 拿上游到期去对自己的到期。renew-04 只剥 upstream_ 开头的键，第三方 HTTP 驱动回什么键都原样给客户，换个键名就漏，
// 现在改成白名单。管理端照旧全给。Smart 对接 Smart 的到期时间读的是对方的实例详情，这个接口只取电源状态和用量。
func customerMetrics(m map[string]any) map[string]any {
	if m == nil {
		return nil
	}
	out := make(map[string]any, len(m))
	for k, v := range m {
		if customerMetricKeys[k] {
			out[k] = v
		}
	}
	return out
}

// customerMetricKeys 远端指标里能给客户看的键：机器自己的用量、运行 / 电源状态、正在执行的任务、SSL 证书状态。
// 内置渠道回的都在这里（魔方云实时数据、PVE / PVE 云、老魔方财务的电源态、SSL 证书）；第三方 HTTP 驱动按
// 「监控历史」那一组通用名（provisioner-http-driver.md）。新渠道要给客户看新键，在这里加。
var customerMetricKeys = map[string]bool{
	// 用量
	"cpu_usage": true, "memory_usage": true, "memory_total": true, "memory_usable": true, "uptime": true,
	"current_in_bw": true, "current_out_bw": true, "current_read_byte": true, "current_write_byte": true,
	"cpu": true, "mem": true, "maxmem": true, "netin": true, "netout": true, "diskread": true, "diskwrite": true,
	"mem_usage": true, "mem_used": true, "mem_total": true, "disk_usage": true, "disk_used": true, "disk_total": true,
	"disk_read": true, "disk_write": true, "net_in": true, "net_out": true,
	// 运行 / 电源状态、正在执行的任务
	"power_status": true, "qmpstatus": true, "vm_status": true, "task": true, "task_name": true,
	// SSL 证书（证书本身的状态、域名、到期）
	"ssl_status": true, "domains": true, "expires_at": true,
}

// ==================== 快照 ====================

// Snapshots GET /v1/service-instances/:id/snapshots
func Snapshots(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	list, ret := service_instance_service.ListVMSnapshots(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	// can_create / create_hint：渠道眼下建不了时（老财务拿不到磁盘 id）前端隐藏「创建」，列表 / 回滚 / 删除照常
	canCreate, hint := service_instance_service.VMCreateGate(ctx, si)
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "can_create": canCreate, "create_hint": hint})
}

// CreateSnapshot POST /v1/service-instances/:id/snapshots  {name, description}
func CreateSnapshot(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		Name        string `json:"name"`
		Description string `json:"description"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	// PVE snapname 约束：字母开头、字母数字下划线连字符
	if !snapNameRe.MatchString(b.Name) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.CreateVMSnapshot(ctx, si, b.Name, b.Description); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// 快照名：PVE 要求字母开头（snapname），魔方云回的是数字 id，两种都放行；
// 仍禁止路径字符，因为它会被拼进渠道 API 路径。
var snapNameRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,63}$`)

// DeleteSnapshot DELETE /v1/service-instances/:id/snapshots/:name
func DeleteSnapshot(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	name := c.Param("name")
	if !snapNameRe.MatchString(name) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.DeleteVMSnapshot(ctx, si, name); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// RollbackSnapshot POST /v1/service-instances/:id/snapshots/:name/rollback
func RollbackSnapshot(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	name := c.Param("name")
	if !snapNameRe.MatchString(name) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.RollbackVMSnapshot(ctx, si, name); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ==================== 备份 ====================

// Backups GET /v1/service-instances/:id/backups
func Backups(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	list, ret := service_instance_service.ListVMBackups(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	canCreate, hint := service_instance_service.VMCreateGate(ctx, si)
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "can_create": canCreate, "create_hint": hint})
}

// CreateBackup POST /v1/service-instances/:id/backups  可带 {"note": "..."}（备注最多 100 字，渠道支持才带给上游）
func CreateBackup(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		Note string `json:"note"`
	}
	if body := c.Request.Body(); len(strings.TrimSpace(string(body))) > 0 {
		if err := sonic.Unmarshal(body, &b); err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
	}
	note, fits := service_instance_service.NormalizeCustomerNote(b.Note)
	if !fits {
		utils.Error(ctx, c, code.VMNoteTooLong)
		return
	}
	if ret := service_instance_service.CreateVMBackupNote(ctx, si, note); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// backupIDBody 备份操作请求体（备份 ID 含 / 与 :，不适合放路径参数）
type backupIDBody struct {
	BackupId string `json:"backup_id"`
}

// RestoreBackup POST /v1/service-instances/:id/backups/restore  {backup_id}
func RestoreBackup(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b backupIDBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.BackupId == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.RestoreVMBackup(ctx, si, b.BackupId); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// DeleteBackup POST /v1/service-instances/:id/backups/delete  {backup_id}
func DeleteBackup(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b backupIDBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil || b.BackupId == "" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.DeleteVMBackup(ctx, si, b.BackupId); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ==================== 防火墙 ====================

// FirewallRules GET /v1/service-instances/:id/firewall
func FirewallRules(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	list, ret := service_instance_service.ListVMFirewallRules(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// AddFirewallRule POST /v1/service-instances/:id/firewall
func AddFirewallRule(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var rule plugin.FirewallRule
	if err := sonic.Unmarshal(c.Request.Body(), &rule); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if ret := service_instance_service.AddVMFirewallRule(ctx, si, rule); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// DeleteFirewallRule DELETE /v1/service-instances/:id/firewall/:pos
func DeleteFirewallRule(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	pos, err := strconv.Atoi(c.Param("pos"))
	if err != nil || pos < 0 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.DeleteVMFirewallRule(ctx, si, pos); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ==================== 控制台 ====================

// Console GET /v1/service-instances/:id/console
func Console(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	u, ret := service_instance_service.VMConsoleURL(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"console_url": u})
}

// Host GET /v1/service-instances/:id/host —— 用户看自己实例的主机运行态
// （IP / 主机名 / 用户名 / 端口 / 系统 / 规格 / 电源态；密码只给 has_password 标记）。
//
// 管理端早就有同名接口，用户端一直没有 —— 于是控制台里「登录信息 / 系统信息 / 实例规格」
// 三块都没有数据源，转售来的实例尤其明显（规格只在渠道那边有，本地订单快照是空的）。
func Host(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	// 超过 2 分钟没同步就现拉一次：用户点进详情看到的就是当前的 IP/电源/规格，
	// 而不是开通那天的快照（后台还有 10 分钟一轮的定时刷新兜底）
	service_instance_service.SyncHostIfStale(ctx, si, 2*time.Minute)
	utils.Ok(ctx, c, code.Success, service_instance_service.HostViewFor(ctx, si))
}

// Credentials GET /v1/service-instances/:id/credentials —— 明文登录凭据，用户自己的实例。
// 与管理端同一实现；单独一个接口而不是并进详情，是为了「看密码」这一下能单独记日志、不进缓存。
func Credentials(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	c.Response.Header.Set("Cache-Control", "no-store")
	utils.Ok(ctx, c, code.Success, service_instance_service.HostCredentials(ctx, si))
}
