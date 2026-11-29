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

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// Status GET /v1/admin/license 授权状态
//
// 这一页要能回答：授权是谁的、什么时候到期、现在正不正常、
// 不正常是为什么、以及**怎么修**。最后一条最容易漏——
// 只显示"授权异常"而不说该做什么，管理员只能来找客服。
func Status(ctx context.Context, c *app.RequestContext) {
	m := license.Global()
	if m == nil {
		// 未启用授权。要明确说出来，而不是显示"正常"——
		// 否则管理员分不清"没开这功能"和"开了且一切正常"。
		utils.Ok(ctx, c, code.Success, withEdition(map[string]any{
			"enabled": false,
			"version": version(),
		}))
		return
	}
	st := m.Status()
	utils.Ok(ctx, c, code.Success, withEdition(map[string]any{
		"enabled":    true,
		"version":    version(),
		"machine_id": m.MachineIDValue(),
		"status":     st,
		"degraded":   st.Degraded(),
	}))
}

// withEdition 追加构建信息。社区版授权页据此换说法：不激活也能用，激活只为在线更新与已购插件；
// degraded 在社区版里不代表任何功能受限（state=update_off 只是在线更新关了）。
func withEdition(out map[string]any) map[string]any {
	out["edition"] = edition.Name()
	out["edition_label"] = edition.Label()
	out["version_label"] = edition.VersionLabel(version())
	out["community"] = edition.IsCommunity()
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
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, m.Status())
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
	utils.Ok(ctx, c, code.Success, m.Status())
}

// Refresh POST /v1/admin/license/refresh 立即回连一次
func Refresh(ctx context.Context, c *app.RequestContext) {
	m := license.Global()
	if m == nil {
		utils.Ok(ctx, c, code.Success, map[string]any{"enabled": false})
		return
	}
	if err := m.Refresh(ctx); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, m.Status())
}

func version() string {
	if globals.Cfg != nil && globals.Cfg.Project.Version != "" {
		return globals.Cfg.Project.Version
	}
	return buildinfo.Version
}
