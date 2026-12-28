package provisioner

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Smart 对接 Smart 的机器操作（#127）：客户在本站开关机、重装、重置密码、开控制台，本插件转给上游开放接口。
//
// 能做什么以上游那台机器为准（GET /instances/:id/capabilities）。上游版本太旧、关了访问密钥模块、
// 或者密钥没有「管理资源」范围时，这个接口调不通或者操作会被拒：按什么都不支持处理，只是不显示按钮，
// 买、续、退照常。客户看不到上游地址：控制台由本站中转，报错里的地址由平台统一去掉。

const (
	upstreamCapsTTL     = 5 * time.Minute
	upstreamCapsFailTTL = time.Minute // 取不到、或上游机器这会儿不能操作：短一点，好了能很快显示出来
	upstreamReadTimeout = 8 * time.Second
	// 控制台票据：上游的 60 秒有效、从它签发时算起，本站的要更早过期，免得拿着废票去连
	upstreamConsoleTTL = 50
)

// 重装受理后多久看一次结果、最多等多久（比平台后台重装的上限短；到点还没结果，由对账任务接着问）。
var (
	upstreamReinstallPoll = 5 * time.Second
	upstreamReinstallWait = 13 * time.Minute
)

// opErr 机器操作没成时给客户看的说法：上游明确拒绝的只留它的原话；连不上、网关报错这类，
// 错误文本里有上游域名、接口路径和上游实例号，只进日志。
func (*upstreamPlugin) opErr(ctx context.Context, err error) error {
	var ue *upstreamError
	if errors.As(err, &ue) {
		switch {
		case ue.HTTP == http.StatusForbidden && strings.Contains(ue.Message, "scope"):
			return errors.New("访问密钥没有「管理资源」权限，请联系服务商")
		case ue.HTTP == http.StatusNotFound:
			return errors.New("上游版本过旧，不支持此操作")
		case ue.HTTP == http.StatusTooManyRequests:
			return errors.New("操作太频繁，请稍后再试")
		case ue.HTTP < 500 && ue.Detail != "":
			return errors.New(ue.Detail)
		case ue.HTTP < 500 && ue.Message != "":
			return errors.New(ue.Message)
		}
	}
	hlog.CtxWarnf(ctx, "upstream: 机器操作没成: %v", err)
	return errors.New("暂时连不上服务商的系统，请稍后再试")
}

// InstanceCapabilities 实现 plugin.InstanceCapabilitySource。结果按「接入点 + 上游实例」缓存几分钟。
func (p *upstreamPlugin) InstanceCapabilities(ctx context.Context, ref plugin.ResourceRef) (map[string]bool, error) {
	cfg := p.cfg()
	sum := sha256.Sum256([]byte(cfg["base_url"] + "|" + cfg["api_key"]))
	key := "upstream:caps:" + hex.EncodeToString(sum[:8]) + ":" + ref.ExternalID
	if globals.CacheClient != nil {
		if raw, err := globals.CacheClient.Get(ctx, key); err == nil && raw != "" {
			var m map[string]bool
			if sonic.UnmarshalString(raw, &m) == nil {
				return m, nil
			}
		}
	}
	rctx, cancel := context.WithTimeout(ctx, upstreamReadTimeout)
	defer cancel()
	caps := map[string]bool{}
	data, err := p.call(rctx, http.MethodGet, "/instances/"+ref.ExternalID+"/capabilities", nil)
	if err == nil {
		err = sonic.Unmarshal(data, &caps)
	}
	ttl := upstreamCapsFailTTL
	for _, on := range caps {
		if on {
			ttl = upstreamCapsTTL
			break
		}
	}
	if globals.CacheClient != nil {
		if raw, e := sonic.MarshalString(caps); e == nil {
			_ = globals.CacheClient.Set(ctx, key, raw, ttl)
		}
	}
	return caps, err
}

// Power 实现 plugin.PowerOperator，动作名两边一样。
func (p *upstreamPlugin) Power(ctx context.Context, ref plugin.ResourceRef, action string) error {
	if _, err := p.call(ctx, http.MethodPost, "/instances/"+ref.ExternalID+"/power", map[string]any{"action": action}); err != nil {
		return p.opErr(ctx, err)
	}
	return nil
}

// SupportsHardPower 实现 plugin.HardPowerOperator；这台机器到底行不行看 InstanceCapabilities。
func (*upstreamPlugin) SupportsHardPower() bool { return true }

// ResetPassword 实现 plugin.PasswordResetter：由上游生成。
func (p *upstreamPlugin) ResetPassword(ctx context.Context, ref plugin.ResourceRef) (string, error) {
	return p.resetPassword(ctx, ref, "")
}

// SetPassword 实现 plugin.PasswordSetter。以上游回的为准：上游的渠道可能不让指定。
func (p *upstreamPlugin) SetPassword(ctx context.Context, ref plugin.ResourceRef, password string) (string, error) {
	return p.resetPassword(ctx, ref, password)
}

func (p *upstreamPlugin) resetPassword(ctx context.Context, ref plugin.ResourceRef, want string) (string, error) {
	body := map[string]any{"confirm": "RESET"}
	if want != "" {
		body["password"] = want
	}
	data, err := p.call(ctx, http.MethodPost, "/instances/"+ref.ExternalID+"/reset-password", body)
	if err != nil {
		return "", p.opErr(ctx, err)
	}
	var r struct {
		Password string `json:"password"`
	}
	_ = sonic.Unmarshal(data, &r)
	if r.Password == "" {
		return "", errors.New("上游没有返回新密码")
	}
	return r.Password, nil
}

// ListOSImages 实现 plugin.OSReinstaller。上游按机器给系统列表，没有机器就列不出来，平台会改用 ListOSImagesFor。
func (*upstreamPlugin) ListOSImages(context.Context) ([]plugin.OSImage, error) {
	return nil, errors.New("上游按机器提供系统列表")
}

// ListOSImagesFor 实现 plugin.InstanceOSImageLister。
func (p *upstreamPlugin) ListOSImagesFor(ctx context.Context, ref plugin.ResourceRef) ([]plugin.OSImage, error) {
	data, err := p.call(ctx, http.MethodGet, "/instances/"+ref.ExternalID+"/os-images", nil)
	if err != nil {
		return nil, p.opErr(ctx, err)
	}
	var r struct {
		List []plugin.OSImage `json:"list"`
	}
	if err := sonic.Unmarshal(data, &r); err != nil {
		return nil, fmt.Errorf("upstream: 系统列表解析失败: %w", err)
	}
	return r.List, nil
}

// Reinstall 实现 plugin.OSReinstaller：让上游先受理，再隔几秒看一次结果，等到装好才返回。
// 不让上游同步做：重装常常比它前面反向代理的超时还久，断开了就不知道成没成。
func (p *upstreamPlugin) Reinstall(ctx context.Context, ref plugin.ResourceRef, imageID string, _ plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	data, err := p.call(ctx, http.MethodPost, "/instances/"+ref.ExternalID+"/reinstall",
		map[string]any{"image_id": imageID, "confirm": "REINSTALL", "async": true})
	if err != nil {
		if err = p.checkRefusedReinstall(ctx, ref.ExternalID, err); err != nil {
			return nil, err
		}
	} else {
		var r struct {
			Accepted bool           `json:"accepted"`
			Access   map[string]any `json:"access"`
		}
		_ = sonic.Unmarshal(data, &r)
		if !r.Accepted { // 不认 async 的上游：回来就是装好了
			return &plugin.ProvisionResult{ExternalID: ref.ExternalID, AccessInfo: cleanUpstreamAccess(r.Access), Status: "active"}, nil
		}
	}
	wctx, cancel := context.WithTimeout(ctx, upstreamReinstallWait)
	defer cancel()
	tick := time.NewTicker(upstreamReinstallPoll)
	defer tick.Stop()
	for {
		select {
		case <-wctx.Done():
			return nil, fmt.Errorf("%w，会继续跟进", plugin.ErrReinstallUnsettled)
		case <-tick.C:
		}
		if res, err := p.ReinstallOutcome(wctx, ref); !errors.Is(err, plugin.ErrReinstallUnsettled) {
			return res, err
		}
	}
}

// checkRefusedReinstall 提交重装没得到肯定的答复时，看一眼那台机器再下结论：nil = 其实已经在装，接着等。
//
// 不看就当失败的话，本站会把机器锁在「重装失败」等人工，而上游可能正在装、也可能根本没动手。
// 没有明确答复的（超时、断线、网关报错）多看两次：上游受理前要先核对系统列表，状态不会马上变。
func (p *upstreamPlugin) checkRefusedReinstall(ctx context.Context, ext string, cause error) error {
	var ue *upstreamError
	looks := 3
	if errors.As(cause, &ue) && ue.HTTP < 500 {
		looks = 1
	}
	for n := 1; ; n++ {
		inst, err := p.instanceOf(ctx, ext)
		if err != nil {
			hlog.CtxWarnf(ctx, "upstream: 提交重装没成（%v），再读实例 %s 也没成: %v", cause, ext, err)
			return fmt.Errorf("%w，会继续跟进", plugin.ErrReinstallUnsettled)
		}
		extra, _ := inst["extra"].(map[string]any)
		since, _ := extra["reinstalling_at"].(string)
		switch st := int(anyToFloat(inst["status"])); {
		case st == 0 && since != "":
			return nil
		case st != 1:
			return p.opErr(ctx, cause)
		case n >= looks:
			return fmt.Errorf("%w：%w", plugin.ErrReinstallNotStarted, p.opErr(ctx, cause))
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("%w，会继续跟进", plugin.ErrReinstallUnsettled)
		case <-time.After(upstreamReinstallPoll):
		}
	}
}

// ReinstallOutcome 实现 plugin.ReinstallSettler：看上游那台机器重装完没有。
func (p *upstreamPlugin) ReinstallOutcome(ctx context.Context, ref plugin.ResourceRef) (*plugin.ProvisionResult, error) {
	inst, err := p.instanceOf(ctx, ref.ExternalID)
	if err != nil {
		hlog.CtxWarnf(ctx, "upstream: 看重装结果时读实例 %s 没成，稍后再看: %v", ref.ExternalID, err)
		return nil, plugin.ErrReinstallUnsettled
	}
	switch int(anyToFloat(inst["status"])) {
	case 0:
		extra, _ := inst["extra"].(map[string]any)
		if failed, _ := extra["reinstall_failed"].(bool); failed {
			return nil, errors.New("重装系统失败，请联系服务商处理")
		}
		return nil, plugin.ErrReinstallUnsettled
	case 1:
		access, _, _ := p.accessOf(ctx, ref.ExternalID, inst)
		return &plugin.ProvisionResult{ExternalID: ref.ExternalID, AccessInfo: access, Status: "active"}, nil
	}
	return nil, errors.New("重装期间服务器被上游暂停，请联系服务商核对")
}

var upstreamTicketRe = regexp.MustCompile(`^[0-9a-f]{16,128}$`)

// ConsoleTarget 实现 plugin.WebConsoleProvider。上游回的是它自己的控制台网页，网址里带一次性票据；
// 只取票据，按接入点里配置的上游地址去连，浏览器连的始终是本站。
func (p *upstreamPlugin) ConsoleTarget(ctx context.Context, ref plugin.ResourceRef) (*plugin.ConsoleTarget, error) {
	data, err := p.call(ctx, http.MethodPost, "/instances/"+ref.ExternalID+"/console", nil)
	if err != nil {
		return nil, p.opErr(ctx, err)
	}
	var r struct {
		URL string `json:"console_url"`
	}
	_ = sonic.Unmarshal(data, &r)
	u, err := url.Parse(r.URL)
	if err != nil || r.URL == "" {
		return nil, errors.New("上游没有返回控制台地址")
	}
	if u.Host != "" { // 上游那台机器的渠道自己给的网页，没法中转
		if u.Scheme != "https" && u.Scheme != "http" {
			return nil, errors.New("上游返回的控制台地址不能用")
		}
		return &plugin.ConsoleTarget{PageURL: r.URL}, nil
	}
	token := u.Query().Get("token")
	if !upstreamTicketRe.MatchString(token) {
		return nil, errors.New("上游返回的控制台地址里没有票据")
	}
	ws, err := url.Parse(strings.TrimRight(p.cfg()["base_url"], "/") + "/api/v1/console/ws/" + token)
	if err != nil {
		return nil, errors.New("接入点里的上游地址不对")
	}
	ws.Scheme = map[string]string{"http": "ws", "https": "wss"}[ws.Scheme]
	return &plugin.ConsoleTarget{
		URL:          ws.String(),
		Subprotocols: []string{"binary"},
		Password:     u.Query().Get("password"),
		TTLSeconds:   upstreamConsoleTTL,
	}, nil
}

// remoteStatus 机器的电源状态和用量（GET /instances/:id/remote-status，2.5.0.3 起有）；问不到返回空串。
func (p *upstreamPlugin) remoteStatus(ctx context.Context, ext string) (string, map[string]any) {
	ctx, cancel := context.WithTimeout(ctx, upstreamReadTimeout)
	defer cancel()
	data, err := p.call(ctx, http.MethodGet, "/instances/"+ext+"/remote-status", nil)
	if err != nil {
		hlog.CtxInfof(ctx, "upstream: 读实例 %s 的电源状态没成: %v", ext, err)
		return "", nil
	}
	var r struct {
		Status  string         `json:"status"`
		Metrics map[string]any `json:"metrics"`
	}
	if sonic.Unmarshal(data, &r) != nil || r.Status == "unknown" {
		return "", nil
	}
	if r.Metrics == nil {
		r.Metrics = map[string]any{}
	}
	return r.Status, r.Metrics
}

// Describe 实现 plugin.InstanceDescriber：取回 IP、登录信息、系统、电源态，顺带上游到期。
func (p *upstreamPlugin) Describe(ctx context.Context, ref plugin.ResourceRef) (*plugin.InstanceInfo, error) {
	inst, err := p.instanceOf(ctx, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	access, power, current := p.accessOf(ctx, ref.ExternalID, inst)
	if !current {
		// 拿不到现值（上游版本旧、或这会儿读不到）就不更新：实例详情里那份是开通时的，
		// 每次同步都写会盖掉后来改过的密码和管理员手填的资料
		access = nil
	}
	info := &plugin.InstanceInfo{PowerStatus: plugin.PowerUnknown, Access: access, UpstreamExpiry: p.instExpiry(inst, false)}
	switch int(anyToFloat(inst["status"])) {
	case 1:
		info.PowerStatus = plugin.PowerOn
		if power != "" && power != plugin.PowerUnknown {
			info.PowerStatus = power
		}
	case 2:
		info.PowerStatus = plugin.PowerOff
	}
	return info, nil
}

// accessOf 上游机器的接入信息和电源态：先取实例详情里开通时留下的那份，再用 /host 的现值盖上去
// （老版本上游没有 /host：电源态回空串，current = false）。
func (p *upstreamPlugin) accessOf(ctx context.Context, ext string, inst map[string]any) (access map[string]any, power string, current bool) {
	extra, _ := inst["extra"].(map[string]any)
	old, _ := extra["access"].(map[string]any)
	out := cleanUpstreamAccess(old)
	rctx, cancel := context.WithTimeout(ctx, upstreamReadTimeout+4*time.Second) // 上游可能要先去它的渠道拉一次
	defer cancel()
	data, err := p.call(rctx, http.MethodGet, "/instances/"+ext+"/host", nil)
	if err != nil {
		hlog.CtxInfof(ctx, "upstream: 读实例 %s 的主机资料没成: %v", ext, err)
		return out, "", false
	}
	var h map[string]any
	if sonic.Unmarshal(data, &h) != nil {
		return out, "", false
	}
	if ips, ok := h["extra_ips"]; ok {
		h[plugin.AccessIPs] = ips
	}
	for k, v := range cleanUpstreamAccess(h) {
		out[k] = v
	}
	power, _ = h["power_status"].(string)
	return out, power, true
}

// cleanUpstreamAccess 只留给客户看的规范键，空值不要；面板地址是上游的，不带下来。
func cleanUpstreamAccess(in map[string]any) map[string]any {
	out := map[string]any{}
	norm := plugin.NormalizeAccess(in)
	for _, k := range []string{plugin.AccessMainIP, plugin.AccessIPs, plugin.AccessIPv6, plugin.AccessHostname, plugin.AccessUsername,
		plugin.AccessPassword, plugin.AccessPort, plugin.AccessOSName, plugin.AccessOSIcon} {
		switch v := norm[k].(type) {
		case nil:
		case string:
			if v != "" {
				out[k] = v
			}
		case float64:
			if v > 0 {
				out[k] = v
			}
		case []any:
			if len(v) > 0 {
				out[k] = v
			}
		default:
			out[k] = v
		}
	}
	return out
}
