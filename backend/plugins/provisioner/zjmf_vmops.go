package provisioner

// v10 上游的机器自助操作：电源、状态、控制台、重装、改密、监控。
//
// 与老财务（一个 provision/default 打天下）不同，v10 把这些放在**承接模块自己的**
// reserver 路径下，模块名决定前缀（10.7.1 的 plugins/reserver/<模块>/route.php）：
//
//	mf_cloud → console/v1/remf_cloud/{hid}/on|off|reboot|hard_off|hard_reboot|status|vnc|reinstall|reset_password|flow_data|real_data
//	mf_dcim  → console/v1/remf_dcim/{hid}/...（同名动作）
//	通用产品 idcsmart_common 没有机器操作（它只是个计费壳子），这些能力对它直接报不支持。
//
// 模块从商品参数 upstream_module 取（默认 idcsmart_common），接入点配置里也能配。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"time"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/plugins/provisioner/mfapi"
)

// moduleFor 上游商品的承接模块名（mf_cloud / mf_dcim / idcsmart_common）。
//
// 优先级：商品参数 upstream_module → 接入点配置 upstream_module → 按上游商品的
// `GET api/v1/product/{id}/resource` 探测（回 {module, version}）→ 兜底 mf_cloud。
// params 里没有上游商品 id 但给了上游主机 id（ext）时，先读主机详情拿 product_id 再探。
// 探测结果进程内缓存；探测失败不缓存，下次再试。
//
// 以前这里三处各有各的默认值（机器操作按 mf_cloud、变配按 idcsmart_common），
// 一台魔方云主机的变配会打到通用产品的接口上，现在统一从这里出。
func (p *zjmfPlugin) moduleFor(ctx context.Context, params map[string]any, ext string) string {
	m := strings.TrimSpace(anyToStr(params["upstream_module"]))
	if m == "" {
		m = strings.TrimSpace(p.cfg()["upstream_module"])
	}
	if m != "" && m != "auto" {
		return m
	}
	pid := strings.TrimSpace(anyToStr(params["upstream_product_id"]))
	ext = strings.TrimSpace(ext)
	if pid == "" && ext != "" {
		p.mu.Lock()
		cached := p.modByHost[ext]
		p.mu.Unlock()
		if cached != "" {
			return cached
		}
		if c, err := p.api(); err == nil {
			if h, err := p.hostDetail(ctx, c, ext); err == nil {
				pid = strings.TrimSpace(anyToStr(h["product_id"]))
			}
		}
	}
	if pid == "" {
		return "mf_cloud"
	}
	p.mu.Lock()
	cached := p.modByProduct[pid]
	p.mu.Unlock()
	if cached == "" {
		c, err := p.api()
		if err != nil {
			return "mf_cloud"
		}
		r, err := c.CallNoAuth(ctx, http.MethodGet, "api/v1/product/"+pid+"/resource", nil)
		if err != nil || !r.OK() {
			return "mf_cloud"
		}
		cached = strings.TrimSpace(r.Str("data", "module"))
		if cached == "" {
			return "mf_cloud"
		}
		p.mu.Lock()
		if p.modByProduct == nil {
			p.modByProduct = map[string]string{}
		}
		p.modByProduct[pid] = cached
		p.mu.Unlock()
	}
	if ext != "" {
		p.mu.Lock()
		if p.modByHost == nil {
			p.modByHost = map[string]string{}
		}
		p.modByHost[ext] = cached
		p.mu.Unlock()
	}
	return cached
}

// isVMModule 只有云主机/物理机模块才有机器操作、机器详情与「跟随上游」算价。
func isVMModule(mod string) bool { return mod == "mf_cloud" || mod == "mf_dcim" }

// vmPath 拼出 console/v1/re<模块>/{hid}/<动作>。
func (p *zjmfPlugin) vmPath(ctx context.Context, ext, action string, params map[string]any) (string, error) {
	mod := p.moduleFor(ctx, params, ext)
	switch mod {
	case "mf_cloud", "mf_dcim":
	default:
		return "", fmt.Errorf("zjmf: 上游模块 %q 不支持机器操作（可在商品参数 upstream_module 指定 mf_cloud/mf_dcim）", mod)
	}
	if strings.TrimSpace(ext) == "" {
		return "", errors.New("zjmf: 实例未记录上游主机 id")
	}
	return "console/v1/re" + mod + "/" + ext + "/" + action, nil
}

func (p *zjmfPlugin) vmCall(ctx context.Context, method, ext, action string, body map[string]any) (*mfapi.Response, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	path, err := p.vmPath(ctx, ext, action, nil)
	if err != nil {
		return nil, err
	}
	r, err := c.Call(ctx, method, path, body)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("zjmf: 上游执行 " + action + " 失败")
	}
	return r, nil
}

// Power 实现 plugin.PowerOperator。
func (p *zjmfPlugin) Power(ctx context.Context, ref plugin.ResourceRef, action string) error {
	act := map[string]string{
		plugin.PowerStart:      "on",
		plugin.PowerStop:       "off",
		plugin.PowerReboot:     "reboot",
		plugin.PowerHardStop:   "hard_off",
		plugin.PowerHardReboot: "hard_reboot",
	}[action]
	if act == "" {
		return fmt.Errorf("zjmf: 不支持的电源动作 %q", action)
	}
	_, err := p.vmCall(ctx, http.MethodPost, ref.ExternalID, act, nil)
	return err
}

// SupportsHardPower 实现 plugin.HardPowerOperator。
func (p *zjmfPlugin) SupportsHardPower() bool { return true }

// powerState 上游电源态：`GET .../status` → data.status（on/off/…）。取不到返回空串。
func (p *zjmfPlugin) powerState(ctx context.Context, ext string) string {
	r, err := p.vmCall(ctx, http.MethodGet, ext, "status", nil)
	if err != nil {
		return ""
	}
	switch strings.ToLower(r.Str("data", "status")) {
	case "on", "running":
		return plugin.PowerOn
	case "off", "stopped", "shutoff":
		return plugin.PowerOff
	case "rescue":
		return plugin.PowerRescue
	case "operating", "task", "pending":
		return plugin.PowerOperating
	}
	return ""
}

// ResetPassword 实现 plugin.PasswordResetter：上游自己生成密码时也会回给我们。
func (p *zjmfPlugin) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	pw, err := randPassword()
	if err != nil {
		return "", err
	}
	return p.SetPassword(ctx, ref, pw)
}

// SetPassword 实现 plugin.PasswordSetter。
func (p *zjmfPlugin) SetPassword(ctx context.Context, ref plugin.ResourceRef, password string) (string, error) {
	r, err := p.vmCall(ctx, http.MethodPost, ref.ExternalID, "reset_password", map[string]any{"password": password})
	if err != nil {
		return "", err
	}
	if up := r.Str("data", "password"); up != "" {
		return up, nil // 上游没用我们给的密码，按它给的为准
	}
	return password, nil
}

// ConsoleTarget 实现 plugin.WebConsoleProvider：`POST .../vnc?more=1` → data.vnc_url(wss) + vnc_pass。
//
// 与魔方云插件同一取舍：只认 wss 裸流交给平台的控制台代理，不把上游面板地址交给终端客户。
func (p *zjmfPlugin) ConsoleTarget(ctx context.Context, ref plugin.ResourceRef) (*plugin.ConsoleTarget, error) {
	r, err := p.vmCall(ctx, http.MethodPost, ref.ExternalID, "vnc?more=1", nil)
	if err != nil {
		return nil, err
	}
	url := firstNonEmptyStr(r.Str("data", "vnc_url"), r.Str("data", "url"), r.Str("data", "ws_url"))
	if !strings.HasPrefix(url, "ws://") && !strings.HasPrefix(url, "wss://") {
		return nil, errors.New("zjmf: 上游未返回 WebSocket 控制台地址") // 回包里可能有面板地址和 VNC 口令，不带进报错
	}
	return &plugin.ConsoleTarget{
		URL:      url,
		Password: firstNonEmptyStr(r.Str("data", "vnc_pass"), r.Str("data", "password"), r.Str("data", "pass")),
		Title:    "控制台", TTLSeconds: 60,
	}, nil
}

// MetricsHistory 实现 plugin.MetricsHistorySource：`GET .../flow_data?start_time=<ms>&end_time=<ms>`
// 只有网络进出（与魔方云直连插件同一接口），CPU/内存的历史序列上游不提供。
func (p *zjmfPlugin) MetricsHistory(ctx context.Context, ref plugin.ResourceRef, timeframe string) ([]plugin.MetricPoint, error) {
	span := map[string]time.Duration{
		plugin.TimeframeHour:  time.Hour,
		plugin.TimeframeDay:   24 * time.Hour,
		plugin.TimeframeWeek:  7 * 24 * time.Hour,
		plugin.TimeframeMonth: 30 * 24 * time.Hour,
		plugin.TimeframeYear:  365 * 24 * time.Hour,
	}[timeframe]
	if span == 0 {
		span = time.Hour
	}
	end := time.Now()
	window := map[string]any{"start_time": end.Add(-span).Unix(), "end_time": end.Unix()}

	// 真实 v10（魔方财务 10.x，2026-09 实测某上游）两组接口：
	//   chart?type=cpu|memory|disk_io|bw  按分钟采样，time 为秒，返回 data.list：
	//     cpu     {time, value}                       value = 使用率 %
	//     memory  {time, total, used}                 装了监控代理才有值
	//     disk_io {time, read_bytes, write_bytes, read_iops, write_iops}  字节/秒、次/秒
	//     bw      {time, in_bw, out_bw}               **bit/s**（与 flow_data 小时总量对得上）
	//   flow_data                            按小时/天的流量总量，见下面
	// 参数一律是秒；传毫秒会被当成未来时间返回空。
	byTime := map[int64]*plugin.MetricPoint{}
	at := func(ts int64) *plugin.MetricPoint {
		pt := byTime[ts]
		if pt == nil {
			pt = &plugin.MetricPoint{Time: ts}
			byTime[ts] = pt
		}
		return pt
	}
	var firstErr error
	for _, kind := range []string{"cpu", "memory", "disk_io", "bw"} {
		params := map[string]any{"type": kind}
		for k, v := range window {
			params[k] = v
		}
		r, err := p.vmCall(ctx, http.MethodGet, ref.ExternalID, "chart", params)
		if err != nil {
			// 某一类图拿不到不该拖累其它几张：老版本没有 chart 接口时还有 flow_data 可看
			if firstErr == nil {
				firstErr = err
			}
			continue
		}
		for _, it := range r.List("data", "list") {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			ts := parseMofangTime(anyToStr(m["time"]))
			if ts == 0 {
				continue
			}
			pt := at(ts)
			switch kind {
			case "cpu":
				pt.CPU = anyToFloat(m["value"])
			case "memory":
				total, used := anyToFloat(m["total"]), anyToFloat(m["used"])
				// 文档没写单位；实测装了代理的机器给 MB，太大的数就当已经是字节
				if total > 0 && total < 1e7 {
					total, used = total*1024*1024, used*1024*1024
				}
				pt.MemTotal, pt.MemUsed = int64(total), int64(used)
			case "disk_io":
				pt.DiskRead = anyToFloat(m["read_bytes"])
				pt.DiskWrite = anyToFloat(m["write_bytes"])
				pt.DiskReadIOPS = anyToFloat(m["read_iops"])
				pt.DiskWriteIOPS = anyToFloat(m["write_iops"])
			case "bw":
				pt.NetIn = anyToFloat(m["in_bw"]) / 8 // bit/s → 字节/秒
				pt.NetOut = anyToFloat(m["out_bw"]) / 8
			}
		}
	}

	// flow_data：返回 data.list（不是 data.data），条目 {time, in, out}，time 是字符串：
	// 跨度短按小时 "2026-09-03 14:00:00"，长则按天 "2026-09-01"；data.unit 标明单位（实测 "B"）。
	if r, err := p.vmCall(ctx, http.MethodGet, ref.ExternalID, "flow_data", window); err == nil {
		list := r.List("data", "list")
		if len(list) == 0 {
			list = r.List("data", "data") // 兼容别的版本
		}
		factor := flowUnitFactor(r.Str("data", "unit"))
		for _, it := range list {
			m, ok := it.(map[string]any)
			if !ok {
				continue
			}
			ts := parseMofangTime(anyToStr(m["time"]))
			if ts == 0 {
				continue
			}
			pt := at(ts)
			pt.HasTraffic = true
			pt.NetInBytes = int64(anyToFloat(m["in"]) * factor)
			pt.NetOutBytes = int64(anyToFloat(m["out"]) * factor)
		}
	} else if firstErr == nil {
		firstErr = err
	}

	if len(byTime) == 0 && firstErr != nil {
		return nil, firstErr
	}
	out := make([]plugin.MetricPoint, 0, len(byTime))
	for _, pt := range byTime {
		out = append(out, *pt)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Time < out[j].Time })
	return out, nil
}

// flowUnitFactor 上游流量单位 → 字节的倍数。空/未知按字节算（魔方财务实测就是 "B"）。
func flowUnitFactor(unit string) float64 {
	switch strings.ToUpper(strings.TrimSpace(unit)) {
	case "KB", "K":
		return 1024
	case "MB", "M":
		return 1024 * 1024
	case "GB", "G":
		return 1024 * 1024 * 1024
	case "BIT", "B/S", "BPS":
		return 1.0 / 8
	default:
		return 1
	}
}

// ListOSImages 实现 plugin.OSReinstaller：镜像按商品给（没有实例上下文时用商品参数里的上游商品 id）。
func (p *zjmfPlugin) ListOSImages(ctx context.Context) ([]plugin.OSImage, error) {
	return nil, errors.New("zjmf: 重装镜像按实例所在商品/节点提供，请在实例上下文中获取")
}

// ListOSImagesFor 实现 plugin.InstanceOSImageLister。
//
// 镜像列表是**商品级**接口（`console/v1/product/{pid}/re<模块>/image`，按机房/线路过滤），
// 主机级的 `/{hid}/image` 根本不存在——请求它上游返回的是后台页面 HTML（实测报
// 「响应不是 JSON 对象」）。所以先用主机详情拿到商品 id 与机房/线路，再查商品级接口。
func (p *zjmfPlugin) ListOSImagesFor(ctx context.Context, ref plugin.ResourceRef) ([]plugin.OSImage, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	// 商品 id 在通用主机详情里；机房/线路在模块详情里
	hostResp, err := c.Call(ctx, http.MethodGet, "console/v1/host/"+ref.ExternalID, nil)
	if err != nil {
		return nil, err
	}
	if !hostResp.OK() {
		return nil, hostResp.Error("zjmf: 读取上游主机失败")
	}
	pid := anyToStr(hostResp.Get("data", "host", "product_id"))
	if pid == "" {
		return nil, errors.New("zjmf: 上游主机没有商品 id，无法取可重装镜像")
	}
	mod := p.moduleFor(ctx, map[string]any{"upstream_product_id": pid}, ref.ExternalID)
	if !isVMModule(mod) {
		return nil, fmt.Errorf("zjmf: 上游模块 %q 没有可重装的镜像列表", mod)
	}
	query := map[string]any{"is_downstream": 1}
	if detail, err := c.Call(ctx, http.MethodGet, "console/v1/re"+mod+"/"+ref.ExternalID, nil); err == nil && detail.OK() {
		if dc := detail.Map("data", "data_center"); dc != nil {
			query["data_center_id"] = anyToStr(dc["id"])
		}
		if ln := detail.Map("data", "line"); ln != nil {
			query["line_id"] = anyToStr(ln["id"])
		}
	}
	r, err := c.Call(ctx, http.MethodGet, "console/v1/product/"+pid+"/re"+mod+"/image", query)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("zjmf: 读取可重装镜像失败")
	}
	var out []plugin.OSImage
	for _, g := range r.List("data", "list") {
		gm, ok := g.(map[string]any)
		if !ok {
			continue
		}
		group := anyToStr(gm["name"])
		imgs, _ := gm["image"].([]any)
		for _, i := range imgs {
			im, ok := i.(map[string]any)
			if !ok {
				continue
			}
			id := anyToStr(im["id"])
			if id == "" {
				continue
			}
			out = append(out, plugin.OSImage{ID: id, Name: anyToStr(im["name"]), OS: group})
		}
	}
	return out, nil
}

// Reinstall 实现 plugin.OSReinstaller：`POST .../reinstall {image_id, password}`。
func (p *zjmfPlugin) Reinstall(ctx context.Context, ref plugin.ResourceRef, imageID string, req plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	if strings.TrimSpace(imageID) == "" {
		return nil, errors.New("zjmf: 重装未指定镜像")
	}
	pw, err := randPassword()
	if err != nil {
		return nil, err
	}
	if _, err := p.vmCall(ctx, http.MethodPost, ref.ExternalID, "reinstall", map[string]any{
		"image_id": imageID, "password": pw,
	}); err != nil {
		return nil, err
	}
	return &plugin.ProvisionResult{
		ExternalID: ref.ExternalID, Status: "provisioning",
		AccessInfo: map[string]any{plugin.AccessPassword: pw},
	}, nil
}

func firstNonEmptyStr(vs ...string) string {
	for _, v := range vs {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}
