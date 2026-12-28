// 实例自助运维第三批接口：能力探测、监控曲线、重装系统、ISO、附加 IP/rDNS。
// 与 vmops.go 同一套约定：归属校验 → service → utils.Ok/Error。
package vmops

import (
	"context"
	"net"
	"regexp"
	"time"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// Capabilities GET /v1/service-instances/:id/capabilities
// 前端据此决定显示哪些自助页签，而不是每个功能点一遍才知道渠道不支持。
func Capabilities(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, service_instance_service.VMCapabilities(ctx, si))
}

// ==================== 历史监控 ====================

// MetricsHistory GET /v1/service-instances/:id/metrics-history?timeframe=hour|day|week|month|year
func MetricsHistory(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	tf := c.Query("timeframe")
	if tf == "" {
		tf = plugin.TimeframeHour
	}
	list, ret := service_instance_service.VMMetricsHistory(ctx, si, tf)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"timeframe": tf, "list": list})
}

// ==================== 重装系统 ====================

// OSImages GET /v1/service-instances/:id/os-images
func OSImages(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	list, ret := service_instance_service.ListVMOSImages(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// Reinstall POST /v1/service-instances/:id/reinstall  {image_id, confirm:"REINSTALL", async?:true}
//
// async=true：先受理、后台做，马上回 {accepted:true}，调用方看实例状态等结果（0 = 还在装，1 = 装好了，
// extra.reinstall_failed = 失败）。Smart 对接 Smart 用它，重装常常比反向代理的超时还久。
//
// 重装会清空系统盘，所以要求请求体里带一个固定确认串：光靠前端弹窗挡不住
// 误调接口（脚本、旧页面、手滑的 curl），这一层必须在服务端。
func Reinstall(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		ImageId string `json:"image_id"`
		Confirm string `json:"confirm"`
		Async   bool   `json:"async"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.ImageId == "" || b.Confirm != "REINSTALL" {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if b.Async {
		// 受理成功由 ActionLog 记；后台失败了在这里补一条，不然操作记录里只看得到「成功」
		id, tenantID, start := si.Id, si.TenantId, time.Now()
		actor := actorOf(c, logActorType(c))
		ret := service_instance_service.StartReinstallVM(ctx, si, b.ImageId, func(bg context.Context, rc int, errMsg string) {
			if rc == code.Success {
				return
			}
			if errMsg == "" {
				errMsg = "渠道重装失败"
			}
			service_instance_service.RecordAction(bg, id, tenantID, actor, "reinstall", map[string]any{"image_id": b.ImageId}, false, errMsg, time.Since(start), 0)
		})
		if ret != code.Success {
			respondErr(ctx, c, ret)
			return
		}
		utils.Ok(ctx, c, code.Success, map[string]any{"accepted": true})
		return
	}
	access, ret := service_instance_service.ReinstallVM(ctx, si, b.ImageId)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	// 新的初始密码只在这次响应里给一次，前端须提示用户立即保存
	utils.Ok(ctx, c, code.Success, map[string]any{"access": access})
}

// ==================== ISO 光驱 ====================

// ISOs GET /v1/service-instances/:id/isos
func ISOs(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	list, current, ret := service_instance_service.ListVMISOs(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list, "current": current})
}

// AttachISO POST /v1/service-instances/:id/isos/attach  {iso_id}
func AttachISO(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		IsoId string `json:"iso_id"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if ret := service_instance_service.AttachVMISO(ctx, si, b.IsoId); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// DetachISO POST /v1/service-instances/:id/isos/detach
func DetachISO(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	if ret := service_instance_service.DetachVMISO(ctx, si); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ==================== 附加 IP / rDNS ====================

// rdnsNameRe 反解域名：普通主机名字符集，最长 253。清空反解传空串。
var rdnsNameRe = regexp.MustCompile(`^[A-Za-z0-9]([A-Za-z0-9.-]{0,251}[A-Za-z0-9])?$`)

// IPs GET /v1/service-instances/:id/ips
func IPs(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	list, ret := service_instance_service.ListVMIPs(ctx, si)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// AttachIP POST /v1/service-instances/:id/ips  {ip, gateway, prefix}
func AttachIP(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var addr plugin.IPAddress
	if err := sonic.Unmarshal(c.Request.Body(), &addr); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	addr.Primary = false // 主 IP 只能由开通流程分配
	// 地址/网关会被拼进渠道网络配置串，这里先卡一道（service 层还会再校验一次）
	if net.ParseIP(addr.IP) == nil || (addr.Gateway != "" && net.ParseIP(addr.Gateway) == nil) {
		utils.Error(ctx, c, code.VMInvalidIP)
		return
	}
	if ret := service_instance_service.AttachVMIP(ctx, si, addr); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// DetachIP POST /v1/service-instances/:id/ips/detach  {ip}
// 用 POST 而不是 DELETE /:ip：IPv6 地址里的冒号在路径参数里很容易被中间层改写。
func DetachIP(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		IP string `json:"ip"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if ret := service_instance_service.DetachVMIP(ctx, si, b.IP); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// SetRDNS POST /v1/service-instances/:id/rdns  {ip, name}
func SetRDNS(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	var b struct {
		IP   string `json:"ip"`
		Name string `json:"name"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if b.Name != "" && !rdnsNameRe.MatchString(b.Name) {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := service_instance_service.SetVMRDNS(ctx, si, b.IP, b.Name); ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// ==================== 流量用量 ====================

// Traffic GET /v1/service-instances/:id/traffic?start=YYYY-MM-DD&end=YYYY-MM-DD&daily=1（2.6.1 #110 B5）
// 已用 / 额度（GB）+ 按天进 / 出（GB）。默认本月 1 号到今天，跨度最多 92 天；daily=0 不要按天数据。
func Traffic(ctx context.Context, c *app.RequestContext) {
	_, si, ok := ownedInstance(ctx, c)
	if !ok {
		utils.Error(ctx, c, code.ServiceInstanceNotFound)
		return
	}
	start, end, err := service_instance_service.ResolveTrafficRange(c.Query("start"), c.Query("end"), time.Now())
	if err != nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	daily := c.Query("daily") != "0"
	view, ret := service_instance_service.VMTraffic(ctx, si, start, end, daily)
	if ret != code.Success {
		respondErr(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, view)
}
