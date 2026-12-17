// Package licensing 管理端授权接口。
package licensing

import (
	"context"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/buildinfo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/edition"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// Status GET /v1/admin/license 授权状态（status.service 是回连时授权服务器给的售后服务信息，只用来显示）
//
// 这一页要能回答：授权是谁的、什么时候到期、现在正不正常、
// 不正常是为什么、以及**怎么修**。最后一条最容易漏——
// 只显示"授权异常"而不说该做什么，管理员只能来找客服。
func Status(ctx context.Context, c *app.RequestContext) {
	lang := utils.RequestLang(ctx, c)
	m := license.Global()
	if m == nil {
		// 未启用授权。要明确说出来，而不是显示"正常"——
		// 否则管理员分不清"没开这功能"和"开了且一切正常"。
		utils.Ok(ctx, c, code.Success, withEdition(lang, map[string]any{
			"enabled": false,
			"version": version(),
		}))
		return
	}
	st := statusFor(m, lang)
	utils.Ok(ctx, c, code.Success, withEdition(lang, map[string]any{
		"enabled":    true,
		"version":    version(),
		"machine_id": m.MachineIDValue(),
		"status":     st,
		"degraded":   st.Degraded(),
	}))
}

// withEdition 追加版本信息。授权页的说法只有一套：不激活也能用全部功能，授权只管在线更新和收费插件；
// degraded 不代表任何功能受限（state=unavailable 只是在线更新关了、收费插件停了）。
//
// community 固定 true：2.6.2.0 的老页面（升级后浏览器里没刷新的）靠它决定用哪套说法，
// true 那套正是「不激活也能用」，和现在的实际行为一致。新页面不要再读它。
func withEdition(lang string, out map[string]any) map[string]any {
	out["edition"] = edition.Name()
	out["edition_label"] = edition.Label()
	out["version_label"] = edition.VersionLabel(version())
	out["community"] = true
	out["paid_plugins"] = edition.PaidPlugins()
	// 顶层的 service / claim_url 是和前端约好的位置（status.service 是同一个对象）。
	// service：回连时授权服务器给的售后服务信息，只用来显示；没激活、老授权服务器没给时为 null。
	// claim_url：去领免费授权码的页面，服务端给过才有，没给过是空串（界面就不出按钮），本程序不写死。
	var svc *license.Service
	if m := license.Global(); m != nil {
		svc = statusFor(m, lang).Service
	}
	out["service"] = svc
	out["claim_url"] = license.ClaimURL()
	// 现在因为授权停用的收费插件（库里开着的那些）。后台横幅据此写清「哪几个插件停了」；
	// 为什么停、怎么恢复看 status.message（没启用授权时看 suspended_hint）。
	sus := []plugin.Suspended{}
	if globals.PluginManager != nil {
		sus = globals.PluginManager.SuspendedPlugins()
	}
	out["suspended_plugins"] = sus
	if len(sus) > 0 && license.Global() == nil {
		out["suspended_hint"] = "本部署没有启用授权，收费插件已停用：启用授权并激活后自动恢复，其它功能不受影响"
	}
	return out
}

// Activate POST /v1/admin/license/activate  {"license_id":"..."}
func Activate(ctx context.Context, c *app.RequestContext) {
	m := license.Global()
	if m == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"enabled": false})
		return
	}
	var b struct {
		LicenseID string `json:"license_id"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if err := m.Activate(ctx, b.LicenseID); err != nil {
		// 把服务器给的原因原样透出：「该授权已绑定其它机器」比
		// 「激活失败」有用得多，管理员看一眼就知道该联系谁解绑。
		if replyRejected(ctx, c, err, code.LicenseActivateFail) {
			return
		}
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, statusFor(m, utils.RequestLang(ctx, c)))
}

// Import POST /v1/admin/license/import  {"token":"eyJ..."}
// 离线导入。客户服务器不能出网时用。
func Import(ctx context.Context, c *app.RequestContext) {
	m := license.Global()
	if m == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"enabled": false})
		return
	}
	var b struct {
		Token string `json:"token"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if err := m.ImportToken(b.Token); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, statusFor(m, utils.RequestLang(ctx, c)))
}

// Refresh POST /v1/admin/license/refresh 立即回连一次
func Refresh(ctx context.Context, c *app.RequestContext) {
	m := license.Global()
	if m == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"enabled": false})
		return
	}
	if err := m.Refresh(ctx); err != nil {
		if replyRejected(ctx, c, err, code.LicenseCheckRejected) {
			return
		}
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, statusFor(m, utils.RequestLang(ctx, c)))
}

// replyRejected 授权服务器明确拒绝（吊销、到期、域名 / 机器不符、授权码无效……，license.RejectedError）时
// 按 errCode 回话：「授权验证没通过：授权已被吊销」「激活失败：授权码不存在」，后面是服务器原话。
// 原来一律走 BadRequest，前端弹「请求参数错误：授权已被吊销」——参数没错，是授权本身没通过（第四批 6）。
// 不是拒绝（连不上、没配授权服务器 / 域名、没激活）返回 false，调用方照旧处理。
func replyRejected(ctx context.Context, c *app.RequestContext, err error, errCode int) bool {
	if !license.IsRejected(err) {
		return false
	}
	utils.ErrorDetail(ctx, c, errCode, err.Error())
	return true
}

// statusFor 授权状态，售后服务的档位名按这次请求的语言挑好（英文界面显示英文档位名，接口约定 11.2）。
// 授权服务器回连时两种语言的名字都给了（service.tier_names），存在本地；这里只换 tier_name，tier_names 原样带给前端。
func statusFor(m *license.Manager, lang string) license.Status {
	st := m.Status()
	st.Service = st.Service.ForLang(lang)
	return st
}

func version() string {
	if globals.Cfg != nil && globals.Cfg.Project.Version != "" {
		return globals.Cfg.Project.Version
	}
	return buildinfo.Version
}
