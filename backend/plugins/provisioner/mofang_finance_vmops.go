package provisioner

// 老财务上游的机器自助操作：开关机、电源状态、重置密码、VNC 控制台。
//
// 这些都走同一个接口 `POST provision/default {id, func, is_api:1}`（与暂停/恢复同源，
// 见 v10 的 mf_finance_common 模块在 supplier.type=finance 时的分支）：
//
//	func = on / off / reboot / hard_off / hard_reboot   电源
//	func = status                                       → data.status = on|off|not_support
//	func = crack_pass {password}                        重置系统密码
//	func = vnc                                          → data.url = 上游 noVNC 页面地址
//
// 未实现这些接口的插件在平台侧会被判定为"不支持"，用户控制台的按钮就是灰的。

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"sort"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

// provisionFunc 调一次 provision/default。
func (p *mofangFinancePlugin) provisionFunc(ctx context.Context, ext, fn string, extra map[string]any) (*mfapi.Response, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(ext) == "" {
		return nil, fmt.Errorf("mofang_finance: 实例未记录上游主机 id，无法执行 %s", fn)
	}
	body := map[string]any{"id": ext, "func": fn, "is_api": 1}
	for k, v := range extra {
		body[k] = v
	}
	r, err := c.Call(ctx, http.MethodPost, "provision/default", body)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 上游执行 " + fn + " 失败")
	}
	return r, nil
}

// Power 实现 plugin.PowerOperator。
func (p *mofangFinancePlugin) Power(ctx context.Context, ref plugin.ResourceRef, action string) error {
	fn := map[string]string{
		plugin.PowerStart:      "on",
		plugin.PowerStop:       "off",
		plugin.PowerReboot:     "reboot",
		plugin.PowerHardStop:   "hard_off",
		plugin.PowerHardReboot: "hard_reboot",
	}[action]
	if fn == "" {
		return fmt.Errorf("mofang_finance: 不支持的电源动作 %q", action)
	}
	_, err := p.provisionFunc(ctx, ref.ExternalID, fn, nil)
	return err
}

// SupportsHardPower 实现 plugin.HardPowerOperator：老财务区分软硬动作。
func (p *mofangFinancePlugin) SupportsHardPower() bool { return true }

// powerState 上游电源状态：on / off / not_support。取不到时返回空串（调用方按未知处理）。
func (p *mofangFinancePlugin) powerState(ctx context.Context, ext string) string {
	r, err := p.provisionFunc(ctx, ext, "status", nil)
	if err != nil {
		return ""
	}
	switch r.Str("data", "status") {
	case "on":
		return plugin.PowerOn
	case "off":
		return plugin.PowerOff
	}
	return ""
}

// ResetPassword 实现 plugin.PasswordResetter：密码由本插件生成后下发，只回给用户一次。
func (p *mofangFinancePlugin) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	pw, err := randPassword()
	if err != nil {
		return "", err
	}
	return p.SetPassword(ctx, ref, pw)
}

// SetPassword 实现 plugin.PasswordSetter。
func (p *mofangFinancePlugin) SetPassword(ctx context.Context, ref plugin.ResourceRef, password string) (string, error) {
	if _, err := p.provisionFunc(ctx, ref.ExternalID, "crack_pass", map[string]any{"password": password, "force": 1}); err != nil {
		return "", err
	}
	return password, nil
}

// ConsoleTarget 实现 plugin.WebConsoleProvider：由平台代理的 noVNC。
//
// 上游回的是它自己站点的 noVNC 页面地址，形如
//
//	https://<上游>/dcim/novnc?url=<base64(wss://…)>&password=<VNC 口令>&host_token=…
//
// 直接把这个地址交给浏览器等于把上游面板域名暴露给终端客户，所以这里把 url 参数
// 解出来（那就是 wss 裸流），交给平台的控制台代理去拨——客户全程只看到本站域名。
// 解不出来就报错，不退回外链。
func (p *mofangFinancePlugin) ConsoleTarget(ctx context.Context, ref plugin.ResourceRef) (*plugin.ConsoleTarget, error) {
	r, err := p.provisionFunc(ctx, ref.ExternalID, "vnc", nil)
	if err != nil {
		return nil, err
	}
	raw := r.Str("data", "url")
	if raw == "" {
		return nil, errors.New("mofang_finance: 上游未返回 VNC 地址") // 回包里可能有面板地址，不带进报错
	}
	u, err := url.Parse(raw)
	if err != nil {
		return nil, errors.New("mofang_finance: VNC 地址无法解析") // url.Parse 的报错带着整个地址和口令
	}
	q := u.Query()
	target := q.Get("url")
	if target == "" {
		return nil, errors.New("mofang_finance: 上游 VNC 地址里没有 ws 目标")
	}
	if dec, err := base64.StdEncoding.DecodeString(target); err == nil && strings.HasPrefix(string(dec), "ws") {
		target = string(dec)
	}
	if !strings.HasPrefix(target, "ws://") && !strings.HasPrefix(target, "wss://") {
		return nil, fmt.Errorf("mofang_finance: 上游 VNC 目标不是 WebSocket 地址")
	}
	pass := q.Get("password")
	if pass == "" {
		pass = r.Str("data", "pass")
	}
	return &plugin.ConsoleTarget{URL: target, Password: pass, Title: "控制台", TTLSeconds: 60}, nil
}

// ---------- 监控曲线 ----------

// MetricsHistory 实现 plugin.MetricsHistorySource。
//
// 上游一次只给一类图：`GET provision/chart/{hid}?type=cpu|memory|disk|flow`，
// 返回 `{unit, label[], list[序列][{time,value}]}`：
//
//	cpu    1 条：CPU 使用率 %
//	memory 2 条：总量 GB、已用 GB
//	disk   2 条：读、写 MB/s
//	flow   2 条：进、出 Kbps
//
// 平台的 MetricPoint 口径是**字节**（内存）与**字节每秒**（磁盘/网络），与 PVE、魔方云一致，
// 所以这里要换算：GB×1024³、MB/s×1024²、Kbps×125。
//
// 平台的 MetricPoint 是一个时间点一行（cpu/mem/disk/net 都在里面），所以四类都拉一次
// 再按时间戳合并。上游只保留最近半小时左右的分钟级数据，timeframe 只用于决定拉多久的窗口。
func (p *mofangFinancePlugin) MetricsHistory(ctx context.Context, ref plugin.ResourceRef, timeframe string) ([]plugin.MetricPoint, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	if strings.TrimSpace(ref.ExternalID) == "" {
		return nil, fmt.Errorf("mofang_finance: 实例未记录上游主机 id，无法取监控")
	}
	loc, err := upstreamLocation(p.cfg()[upstreamTZKey])
	if err != nil {
		loc = cstZone // 监控图不影响计费，时区配错时按默认东八区画，不报错
	}
	window := map[string]time.Duration{
		plugin.TimeframeHour:  time.Hour,
		plugin.TimeframeDay:   24 * time.Hour,
		plugin.TimeframeWeek:  7 * 24 * time.Hour,
		plugin.TimeframeMonth: 30 * 24 * time.Hour,
		plugin.TimeframeYear:  365 * 24 * time.Hour,
	}[timeframe]
	if window == 0 {
		window = time.Hour
	}
	end := time.Now()
	start := end.Add(-window)
	byTime := map[int64]*plugin.MetricPoint{}
	at := func(ts int64) *plugin.MetricPoint {
		if pt, ok := byTime[ts]; ok {
			return pt
		}
		pt := &plugin.MetricPoint{Time: ts}
		byTime[ts] = pt
		return pt
	}
	for _, kind := range []string{"cpu", "memory", "disk", "flow"} {
		r, err := c.Call(ctx, http.MethodGet, "provision/chart/"+ref.ExternalID, map[string]any{
			"type": kind, "is_api": 1,
			"start": strconv.FormatInt(start.Unix(), 10) + "000",
			"end":   strconv.FormatInt(end.Unix(), 10) + "000",
		})
		if err != nil || !r.OK() {
			continue // 某一类图取不到就跳过，不影响其它曲线
		}
		for i, seriesAny := range r.List("data", "list") {
			series, _ := seriesAny.([]any)
			for _, itemAny := range series {
				item, _ := itemAny.(map[string]any)
				if item == nil {
					continue
				}
				ts := mfChartTime(anyToStr(item["time"]), loc)
				if ts == 0 {
					continue
				}
				v := anyToFloat(item["value"])
				pt := at(ts)
				// 单位换算成平台口径：内存=字节、磁盘/网络=字节每秒（与 PVE、魔方云一致）
				switch {
				case kind == "cpu":
					pt.CPU = v // 已经是百分比
				case kind == "memory" && i == 0:
					pt.MemTotal = int64(v * 1024 * 1024 * 1024) // GB → 字节
				case kind == "memory" && i == 1:
					pt.MemUsed = int64(v * 1024 * 1024 * 1024)
				case kind == "disk" && i == 0:
					pt.DiskRead = v * 1024 * 1024 // MB/s → 字节/秒
				case kind == "disk" && i == 1:
					pt.DiskWrite = v * 1024 * 1024
				case kind == "flow" && i == 0:
					pt.NetIn = v * 125 // Kbps → 字节/秒（1 Kbit = 125 字节）
				case kind == "flow" && i == 1:
					pt.NetOut = v * 125
				}
			}
		}
	}
	out := make([]plugin.MetricPoint, 0, len(byTime))
	for _, pt := range byTime {
		out = append(out, *pt)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	return out, nil
}

// mfChartTime 上游给的是上游服务器时区的 "2006-01-02 15:04:05"，按接入点配置的上游时区解析（默认东八区；
// 以前按本站进程的时区解析，本站跑在 UTC 容器里时图上的时间会错 8 小时，复查第四轮 N-2）。
func mfChartTime(s string, loc *time.Location) int64 {
	t, err := time.ParseInLocation("2006-01-02 15:04:05", strings.TrimSpace(s), loc)
	if err != nil {
		return 0
	}
	return t.Unix()
}

// ---------- 重装系统 ----------

// ListOSImages 实现 plugin.OSReinstaller：没有实例上下文时给不出镜像
// （老财务的镜像是按主机所在节点给的），平台会优先用下面的 ListOSImagesFor。
func (p *mofangFinancePlugin) ListOSImages(ctx context.Context) ([]plugin.OSImage, error) {
	return nil, errors.New("mofang_finance: 重装镜像按实例所在节点提供，请在实例上下文中获取")
}

// ListOSImagesFor 实现 plugin.InstanceOSImageLister：镜像来自 host/header 的
// cloud_os（{id,name,group}）+ cloud_os_group（{id,name}）。
func (p *mofangFinancePlugin) ListOSImagesFor(ctx context.Context, ref plugin.ResourceRef) ([]plugin.OSImage, error) {
	images, _, err := p.osCatalog(ctx, ref.ExternalID)
	return images, err
}

// osCatalog 拉主机可用的镜像，并给出「镜像 id → 分组 id」的对照（重装要一起传）。
func (p *mofangFinancePlugin) osCatalog(ctx context.Context, ext string) ([]plugin.OSImage, map[string]string, error) {
	c, err := p.api()
	if err != nil {
		return nil, nil, err
	}
	r, err := c.Call(ctx, http.MethodGet, "host/header", map[string]any{"host_id": ext})
	if err != nil {
		return nil, nil, err
	}
	if !r.OK() {
		return nil, nil, r.Error("mofang_finance: 读取上游主机信息失败")
	}
	groupName := map[string]string{}
	for _, g := range r.List("data", "cloud_os_group") {
		if m, ok := g.(map[string]any); ok {
			groupName[anyToStr(m["id"])] = anyToStr(m["name"])
		}
	}
	var out []plugin.OSImage
	group := map[string]string{}
	for _, it := range r.List("data", "cloud_os") {
		m, ok := it.(map[string]any)
		if !ok {
			continue
		}
		id := strings.ToLower(anyToStr(m["id"])) // 上游重装接口收的是小写 id
		if id == "" {
			continue
		}
		g := anyToStr(m["group"])
		group[id] = strings.ToLower(g)
		out = append(out, plugin.OSImage{ID: id, Name: anyToStr(m["name"]), OS: orDefault(groupName[g], g)})
	}
	return out, group, nil
}

// Reinstall 实现 plugin.OSReinstaller：`provision/default {func:reinstall, os, os_group}`。
//
// 重装是异步的，上游回 200 即受理；平台按开通中处理，主机信息由后续轮询/回推刷新。
// 老财务不在重装响应里回新密码（密码规则由上游商品决定），需要的话用「重置密码」。
func (p *mofangFinancePlugin) Reinstall(ctx context.Context, ref plugin.ResourceRef, imageID string, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	imageID = strings.ToLower(strings.TrimSpace(imageID))
	if imageID == "" {
		return nil, errors.New("mofang_finance: 重装未指定镜像")
	}
	_, group, err := p.osCatalog(ctx, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	g, ok := group[imageID]
	if !ok {
		return nil, fmt.Errorf("mofang_finance: 镜像 %q 不在该主机可用列表里", imageID)
	}
	if _, err := p.provisionFunc(ctx, ref.ExternalID, "reinstall", map[string]any{"os": imageID, "os_group": g}); err != nil {
		return nil, err
	}
	return &plugin.ProvisionResult{ExternalID: ref.ExternalID, Status: "provisioning", AccessInfo: map[string]any{}}, nil
}
