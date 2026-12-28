package zjmfcompat

// 下游站点的客户自己管机器（#127）：开机、关机、重启、强制关机 / 重启、看状态、重装、重置密码、控制台。
//
// 魔方有两套协议面（v10 的 host/:hid/provision/:func、老财务的 provision/default），动作名是同一套，
// 所以都走 operate，两边只管把结果翻成自己的格式。规则和本站网页一致：
//   - 只能操作现在还归这个代理商的机器（过户走的不行），而且机器得在运行中；
//   - 按钮按这台机器的真实能力给，渠道不支持的不给；直接调接口也会被拒；
//   - 每次操作都记进实例操作记录，操作人是「下游（密钥编号）」。客户填的密码不进日志、不进记录。

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/accesskey_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const (
	imagesCachePrefix = "zjmf:os-images:"
	panelCachePrefix  = "zjmf:panel:"
	panelCacheTTL     = 30 * time.Minute // 比重装最长的时间（14 分钟）多留一截
	imagesCacheTTL    = 5 * time.Minute
	imagesFailTTL     = 30 * time.Second // 渠道取不到系统列表时也记一下，免得每次开详情都卡着等
	imagesTimeout     = 10 * time.Second
)

// 魔方动作名 → 本平台电源动作。
var powerFuncs = map[string]string{
	"on": plugin.PowerStart, "off": plugin.PowerStop, "reboot": plugin.PowerReboot,
	"hard_off": plugin.PowerHardStop, "hard_reboot": plugin.PowerHardReboot,
}

// machineOf 取下游这台主机对应的实例。订单是它的、但机器已经过户给别人（或删了）的返回 nil：
// 主机 id 是按首购订单认的，订单不会跟着过户走，机器密码和控制台不能再给原来的代理商。
func machineOf(ctx context.Context, c *app.RequestContext, h *hostRef) *entity.ServiceInstance {
	if h == nil || h.InstanceID <= 0 {
		return nil
	}
	si := repo.NewServiceInstanceRepo().FindByID(ctx, h.InstanceID)
	if si == nil || si.TenantId != ident(c).TenantID {
		return nil
	}
	return si
}

// opResult 一次操作的结果。
type opResult struct {
	OK   bool
	Msg  string
	Data map[string]any
}

func refused(msg string) opResult { return opResult{Msg: msg} }

// operate 执行一个魔方动作；第二个返回值 false = 不认识这个动作。
func operate(ctx context.Context, c *app.RequestContext, h *hostRef, fn string, f map[string]any) (opResult, bool) {
	fn = strings.ToLower(strings.TrimSpace(fn))
	_, isPower := powerFuncs[fn]
	switch {
	case isPower, fn == "status", fn == "crack_pass", fn == "reinstall", fn == "vnc":
	default:
		return opResult{}, false
	}
	si := machineOf(ctx, c, h)
	if si == nil {
		return refused("host_not_found"), true
	}
	if fn == "status" {
		st, des := machineStatus(ctx, si)
		return opResult{OK: true, Msg: "ok", Data: map[string]any{"status": st, "des": des, "desc": des}}, true
	}
	if si.Status != repo.ServiceInstanceStatusActive {
		return refused(notOperableReason(si)), true
	}

	ctx, slot := service_instance_service.WithChannelErr(ctx)
	log := newOpLog(c, si)
	failed := func(action string, params map[string]any, rc int) opResult {
		msg := codeMessage(ctx, rc)
		if msg == "" {
			msg = "操作失败"
		}
		if t := slot.TextFor(ctx); t != "" {
			msg += "：" + t
		}
		log.write(ctx, action, params, false, msg)
		return refused(msg)
	}

	switch fn {
	case "crack_pass":
		want, _ := f["password"].(string)
		if want == "" {
			return refused("请填写新密码"), true
		}
		got, rc := service_instance_service.ResetVMPasswordTo(ctx, si, want)
		if rc != code.Success {
			return failed("reset-password", nil, rc), true
		}
		log.write(ctx, "reset-password", nil, true, "")
		if got != want {
			return opResult{OK: true, Msg: "密码重置成功，但新密码是自动生成的，不是您填写的密码，请刷新页面查看"}, true
		}
		return opResult{OK: true, Msg: "密码重置成功"}, true

	case "reinstall":
		image := canonicalImage(ctx, si, firstStr(f, "os", "os_id"))
		if image == "" {
			return refused("请选择要安装的系统"), true
		}
		params := map[string]any{"image_id": image}
		rc := service_instance_service.StartReinstallVM(ctx, si, image, func(bg context.Context, rc int, errMsg string) {
			if rc != code.Success && errMsg == "" {
				errMsg = "渠道重装失败"
			}
			log.write(bg, "reinstall", params, rc == code.Success, errMsg)
		})
		if rc != code.Success {
			return failed("reinstall", params, rc), true
		}
		return opResult{OK: true, Msg: "已开始重装系统，一般需要几分钟，完成后请刷新页面查看新密码"}, true

	case "vnc":
		u, rc := service_instance_service.VMConsoleURL(ctx, si)
		if rc != code.Success {
			return failed("console.read", nil, rc), true
		}
		log.write(ctx, "console.read", nil, true, "")
		return opResult{OK: true, Msg: "ok", Data: map[string]any{"url": consoleURL(ctx, c, u)}}, true
	}

	act := powerFuncs[fn]
	if (act == plugin.PowerHardStop || act == plugin.PowerHardReboot) && !service_instance_service.VMCapabilities(ctx, si)["power_hard"] {
		return failed("power."+act, nil, code.VMPowerUnsupported), true
	}
	if rc := service_instance_service.PowerInstance(ctx, si, act); rc != code.Success {
		return failed("power."+act, nil, rc), true
	}
	log.write(ctx, "power."+act, nil, true, "")
	return opResult{OK: true, Msg: "操作成功"}, true
}

// notOperableReason 机器不在运行中时为什么不能操作。
func notOperableReason(si *entity.ServiceInstance) string {
	switch {
	case service_instance_service.Reinstalling(si):
		return "正在重装系统，请等完成后再操作"
	case service_instance_service.ReinstallFailed(si):
		return "上次重装未成功，正在等待服务商处理，暂时无法操作"
	case si.Status == repo.ServiceInstanceStatusPending:
		return "服务器正在开通，暂时无法操作"
	case si.Status == repo.ServiceInstanceStatusSuspended:
		return "服务器已暂停，无法操作"
	case si.Status == repo.ServiceInstanceStatusExpired:
		return "服务器已到期，续费后才能操作"
	}
	return "服务器当前状态无法操作"
}

// machineStatus 电源状态，用魔方的词：on / off / operating / suspend / fault。
func machineStatus(ctx context.Context, si *entity.ServiceInstance) (status, des string) {
	switch {
	case service_instance_service.Reinstalling(si):
		return "operating", "重装中"
	case service_instance_service.ReinstallFailed(si):
		return "fault", "重装失败，等待处理"
	case si.Status == repo.ServiceInstanceStatusPending:
		return "operating", "开通中"
	case si.Status == repo.ServiceInstanceStatusSuspended, si.Status == repo.ServiceInstanceStatusExpired:
		return "suspend", "已暂停"
	}
	st, rc := service_instance_service.RemoteStatusOf(ctx, si)
	if rc != code.Success || st == nil {
		return "fault", "状态未知"
	}
	if ps, _ := st.Metrics["power_status"].(string); ps == plugin.PowerOff {
		return "off", "关机"
	}
	switch st.Status {
	case "running":
		return "on", "开机"
	case "stopped":
		return "off", "关机"
	case "operating", "provisioning":
		return "operating", "操作中"
	case "suspended":
		return "suspend", "已暂停"
	}
	return "fault", "状态未知"
}

// machineButtons 按机器的真实能力给按钮，分电源（control）和控制台（console）两组。
// 不在运行中的机器两组都是空的（重装中的见 machinePanel）。
func machineButtons(ctx context.Context, si *entity.ServiceInstance, images []plugin.OSImage) (control, console []map[string]any) {
	control, console = []map[string]any{}, []map[string]any{}
	if si == nil || si.Status != repo.ServiceInstanceStatusActive {
		return
	}
	btn := func(fn, name string) map[string]any {
		return map[string]any{"type": "default", "func": fn, "name": name}
	}
	caps := service_instance_service.VMCapabilities(ctx, si)
	if caps["power"] {
		control = append(control, btn("on", "开机"), btn("off", "关机"), btn("reboot", "重启"))
		if caps["power_hard"] {
			control = append(control, btn("hard_off", "强制关机"), btn("hard_reboot", "强制重启"))
		}
	}
	if caps["set_password"] {
		console = append(console, btn("crack_pass", "重置密码"))
	}
	if caps["reinstall"] && len(images) > 0 {
		console = append(console, btn("reinstall", "重装系统"))
	}
	if caps["console"] {
		console = append(console, btn("vnc", "控制台"))
	}
	return
}

// panelCache 上一次运行中时给出去的按钮和系统列表。
type panelCache struct {
	Images  []plugin.OSImage `json:"images"`
	Control []map[string]any `json:"control"`
	Console []map[string]any `json:"console"`
}

// machinePanel 机器页面的操作区：可重装的系统、电源按钮、控制台按钮。
//
// 重装中的机器问不出能力，给的是重装前那一份，点了会回「正在重装系统」。魔方的页面提交重装后马上重读详情、
// 之后不再自己刷新，这时不给按钮，它会把整个「管理」页签收走，看着像机器坏了。
func machinePanel(ctx context.Context, si *entity.ServiceInstance) (images []plugin.OSImage, control, console []map[string]any) {
	if !service_instance_service.Reinstalling(si) {
		images = machineImages(ctx, si)
		control, console = machineButtons(ctx, si, images)
		if globals.CacheClient != nil && len(control)+len(console) > 0 {
			if raw, err := sonic.MarshalString(panelCache{images, control, console}); err == nil {
				_ = globals.CacheClient.Set(ctx, panelCachePrefix+strconv.FormatInt(si.Id, 10), raw, panelCacheTTL)
			}
		}
		return
	}
	last := panelCache{Control: []map[string]any{}, Console: []map[string]any{}}
	if globals.CacheClient != nil {
		if raw, err := globals.CacheClient.Get(ctx, panelCachePrefix+strconv.FormatInt(si.Id, 10)); err == nil && raw != "" {
			_ = sonic.UnmarshalString(raw, &last)
		}
	}
	return last.Images, last.Control, last.Console
}

// machineImages 这台机器能重装的系统。详情接口下游会频繁调，结果缓存几分钟；取不到按空算（页面不显示重装）。
func machineImages(ctx context.Context, si *entity.ServiceInstance) []plugin.OSImage {
	if si == nil || si.Status != repo.ServiceInstanceStatusActive || !service_instance_service.VMCapabilities(ctx, si)["reinstall"] {
		return nil
	}
	key := imagesCachePrefix + strconv.FormatInt(si.Id, 10)
	if globals.CacheClient != nil {
		if raw, err := globals.CacheClient.Get(ctx, key); err == nil && raw != "" {
			var list []plugin.OSImage
			if sonic.UnmarshalString(raw, &list) == nil {
				return list
			}
		}
	}
	tctx, cancel := context.WithTimeout(ctx, imagesTimeout)
	defer cancel()
	list, rc := service_instance_service.ListVMOSImages(tctx, si)
	ttl := imagesCacheTTL
	if rc != code.Success {
		hlog.CtxWarnf(ctx, "zjmfcompat: os images si=%d rc=%d", si.Id, rc)
		list, ttl = []plugin.OSImage{}, imagesFailTTL
	}
	if globals.CacheClient != nil {
		if raw, err := sonic.MarshalString(list); err == nil {
			_ = globals.CacheClient.Set(ctx, key, raw, ttl)
		}
	}
	return list
}

// canonicalImage 把下游传回来的系统编号还原成渠道的写法：魔方 v10 的老财务页面会把编号整个转成小写。
// 认不出来的原样返回，由重装那边按镜像列表拒绝。
func canonicalImage(ctx context.Context, si *entity.ServiceInstance, id string) string {
	id = strings.TrimSpace(id)
	if id == "" || id == strings.ToUpper(id) && id == strings.ToLower(id) {
		return id // 空的，或者纯数字：没有大小写问题
	}
	found := ""
	for _, img := range machineImages(ctx, si) {
		if img.ID == id {
			return id
		}
		if strings.EqualFold(img.ID, id) {
			if found != "" {
				return id // 有两个只差大小写的，不猜
			}
			found = img.ID
		}
	}
	if found != "" {
		return found
	}
	return id
}

// imageGroup 系统按发行版分组；键是分组名（魔方页面拿它的小写去找图标）。
type imageGroup struct {
	Name   string
	Images []plugin.OSImage
}

var imageFamilies = []struct{ key, name string }{
	{"windows", "Windows"}, {"centos", "CentOS"}, {"ubuntu", "Ubuntu"}, {"debian", "Debian"}, {"alma", "AlmaLinux"},
	{"rocky", "Rocky"}, {"openeuler", "OpenEuler"}, {"fedora", "Fedora"}, {"arch", "ArchLinux"}, {"freebsd", "FreeBSD"},
	{"esxi", "ESXi"}, {"xenserver", "XenServer"},
}

const otherFamily = "其他"

// groupImages 分组，有图标的发行版单独成组，其余归「其他」。only 非空时只有列在里面的（小写名）单独成组。
func groupImages(images []plugin.OSImage, only map[string]bool) []imageGroup {
	byName := map[string][]plugin.OSImage{}
	for _, img := range images {
		name, text := otherFamily, strings.ToLower(img.Name+" "+img.OS)
		for _, fam := range imageFamilies {
			if strings.Contains(text, fam.key) && (only == nil || only[strings.ToLower(fam.name)]) {
				name = fam.name
				break
			}
		}
		if name == otherFamily && strings.HasPrefix(strings.ToLower(img.Name), "win") {
			name = "Windows"
		}
		byName[name] = append(byName[name], img)
	}
	out := []imageGroup{}
	for _, fam := range imageFamilies {
		if list := byName[fam.name]; len(list) > 0 {
			out = append(out, imageGroup{fam.name, list})
		}
	}
	if list := byName[otherFamily]; len(list) > 0 {
		out = append(out, imageGroup{otherFamily, list})
	}
	return out
}

// machineLogin 登录信息和系统名；机器不归它（过户、已删）时全空。
func machineLogin(ctx context.Context, si *entity.ServiceInstance) (username, password string, port int, osName string) {
	if si == nil {
		return
	}
	cred := service_instance_service.HostCredentials(ctx, si)
	username, _ = cred["username"].(string)
	password, _ = cred["password"].(string)
	port, _ = cred["port"].(int)
	if v := service_instance_service.HostViewFor(ctx, si); v != nil {
		osName = v.OsName
	}
	return
}

// consoleURL 给下游的完整控制台网址：站长设了「下游控制台域名」用它，没设用下游连进来的这个域名。
func consoleURL(ctx context.Context, c *app.RequestContext, u string) string {
	if !strings.HasPrefix(u, "/") {
		return u // 渠道自己的完整网址
	}
	base := accesskey_service.DownstreamConsoleBase(ctx)
	if base == "" {
		base = utils.PublicBaseURL(c)
	}
	return base + u
}

// specValues 机器的配置，给下游页面显示：规格名 → 选中的值（有选项的显示选项名）。
func specValues(ctx context.Context, h *hostRef) []specValue {
	specs := instanceSpecs(ctx, h.InstanceID)
	out := []specValue{}
	for _, t := range loadSpecs(ctx, h.ProductID) {
		v := str(specs, t.Code)
		if v == "" {
			continue
		}
		label := v
		for _, o := range t.Options {
			if o.Value == v {
				label = o.Label
				break
			}
		}
		if len(t.Options) == 0 && t.Unit != "" {
			label += t.Unit
		}
		out = append(out, specValue{ID: t.ID, Name: t.Name, Value: label})
	}
	return out
}

type specValue struct {
	ID          int64
	Name, Value string
}

// opLog 实例操作记录。操作人在建的时候就取好：重装在后台收尾时，请求上下文已经被回收了。
type opLog struct {
	siID, tenantID int64
	actor          service_instance_service.LogActor
	start          time.Time
}

func newOpLog(c *app.RequestContext, si *entity.ServiceInstance) *opLog {
	id := ident(c)
	return &opLog{siID: si.Id, tenantID: si.TenantId, start: time.Now(), actor: service_instance_service.LogActor{
		Type: entity.ActorOpenAPI, ID: id.UserID, Name: "下游（" + id.KeyCode + "）", IP: c.ClientIP()}}
}

func (l *opLog) write(ctx context.Context, action string, params map[string]any, ok bool, errMsg string) {
	service_instance_service.RecordAction(ctx, l.siID, l.tenantID, l.actor, action, params, ok, errMsg, time.Since(l.start), 0)
}

func firstStr(f map[string]any, keys ...string) string {
	for _, k := range keys {
		if s := str(f, k); s != "" {
			return s
		}
	}
	return ""
}

// ---- v10 协议面 ----

// HostConfigOption GET /zjmf/console/v1/(re)idcsmart_common/host/:hid/configoption
// 下游机器页面的全部数据：IP、账号密码、配置、按钮、可重装的系统。
func HostConfigOption(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil {
		return
	}
	si := machineOf(ctx, c, h)
	host := hostPayload(ctx, h)
	user, pw, port, osName := machineLogin(ctx, si)
	ipd := map[string]any{}
	if si != nil {
		ipd = hostIPData(ctx, h)
	}
	host["host_name"], host["dedicatedip"], host["assignedips"] = h.Name, str(ipd, "dedicate_ip"), str(ipd, "assign_ip")
	host["username"], host["password"], host["port"], host["os"] = user, pw, port, osName
	host["bwlimit"], host["bwusage"] = 0, 0

	options := []map[string]any{}
	for _, v := range specValues(ctx, h) {
		options = append(options, map[string]any{"id": v.ID, "option_name": v.Name, "option_type": "select", "unit": "", "qty": 0,
			"repeat": 0, "is_show": 1, "subs": []map[string]any{{"id": v.ID, "option_name": v.Value, "country": ""}}})
	}
	images, control, console := machinePanel(ctx, si)
	groups := []map[string]any{}
	for _, g := range groupImages(images, nil) {
		vers := make([]map[string]any, 0, len(g.Images))
		for _, img := range g.Images {
			vers = append(vers, map[string]any{"id": img.ID, "option_name": img.Name, "option_param": img.ID})
		}
		groups = append(groups, map[string]any{"os": g.Name, "version": vers})
	}
	c.Response.Header.Set("Cache-Control", "no-store")
	ok(c, map[string]any{
		"host": host, "configoptions": options, "chart": []any{}, "client_area": []any{},
		"client_button": map[string]any{"control": control, "console": console},
		"os":            map[string]any{"id": 0, "option_name": "操作系统", "option_type": "os", "subs": groups},
	})
}

// HostProvision POST /zjmf/console/v1/(re)idcsmart_common/host/:hid/provision/:func
func HostProvision(ctx context.Context, c *app.RequestContext) {
	h := mustHost(ctx, c, hidParam(c))
	if h == nil {
		return
	}
	res, known := operate(ctx, c, h, c.Param("func"), form(c))
	if !known {
		fail(c, "func_not_supported")
		return
	}
	sendOp(c, res)
}

// sendOp 回操作结果。控制台网址两处都放：v10 的页面读最外层的 url，老财务读 data.url。
func sendOp(c *app.RequestContext, res opResult) {
	if !res.OK {
		fail(c, res.Msg)
		return
	}
	body := map[string]any{"status": 200, "msg": res.Msg}
	if res.Data != nil {
		body["data"] = res.Data
		if u, _ := res.Data["url"].(string); u != "" {
			body["url"] = u
		}
	}
	c.Response.Header.Set("Cache-Control", "no-store")
	okRaw(c, body)
}

// ---- 老财务协议面 ----

// 魔方 v10「老财务」类型的机器页面只带了这几个发行版的图标，其余归「其他」。
var financeIcons = map[string]bool{"archlinux": true, "centos": true, "debian": true, "fedora": true, "freebsd": true,
	"ubuntu": true, "windows": true, "xenserver": true}

// financeMachine host/header 里机器操作要的部分：按钮、配置、系统列表。
func financeMachine(ctx context.Context, h *hostRef, si *entity.ServiceInstance) map[string]any {
	images, control, console := machinePanel(ctx, si)
	options := []map[string]any{}
	for _, v := range specValues(ctx, h) {
		options = append(options, map[string]any{"id": v.ID, "name": v.Name, "sub_name": v.Value, "option_type": 1})
	}
	osList, osGroups := []map[string]any{}, []map[string]any{}
	for _, g := range groupImages(images, financeIcons) {
		id := strings.ToLower(g.Name)
		osGroups = append(osGroups, map[string]any{"id": id, "name": g.Name})
		for _, img := range g.Images {
			osList = append(osList, map[string]any{"id": img.ID, "name": img.Name, "group": id})
		}
	}
	return map[string]any{
		"module_button":       map[string]any{"control": control, "console": console},
		"module_client_area":  []any{},
		"module_chart":        []any{},
		"module_power_status": len(control) > 0,
		"config_options":      options,
		"cloud_os":            osList,
		"cloud_os_group":      osGroups,
		"system_button":       map[string]any{"upgrade_option": map[string]any{"disabled": true}, "upgrade": map[string]any{"disabled": true}},
	}
}
