// Package extplugin 后台「外部插件」接口：登记 / 预览清单 / 启停 / 刷新 / 探活 / 删除。
package extplugin

import (
	"context"
	"strconv"

	"Printf/backend_template/biz/service/extplugin_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

type addReq struct {
	BaseURL string `json:"base_url"`
	Secret  string `json:"secret"`
}

func fail(ctx context.Context, c *app.RequestContext, err error, fallback int) {
	rc, detail := extplugin_service.CodeOf(err, fallback)
	utils.ErrorDetail(ctx, c, rc, detail)
}

func idOf(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

// List GET /v1/admin/external-plugins
func List(ctx context.Context, c *app.RequestContext) {
	items, err := extplugin_service.List(ctx)
	if err != nil {
		fail(ctx, c, err, code.ExtPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": items, "count": len(items),
		"allow_insecure": extplugin_service.AllowInsecure()})
}

// Probe POST /v1/admin/external-plugins/probe {base_url, secret} → 清单预览，不落库
func Probe(ctx context.Context, c *app.RequestContext) {
	var b addReq
	if err := c.BindJSON(&b); err != nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	mf, err := extplugin_service.Probe(ctx, b.BaseURL, b.Secret)
	if err != nil {
		fail(ctx, c, err, code.ExtPluginUnreachable)
		return
	}
	utils.Ok(ctx, c, code.Success, mf)
}

// Add POST /v1/admin/external-plugins {base_url, secret}
func Add(ctx context.Context, c *app.RequestContext) {
	var b addReq
	if err := c.BindJSON(&b); err != nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	row, err := extplugin_service.Add(ctx, b.BaseURL, b.Secret)
	if err != nil {
		fail(ctx, c, err, code.ExtPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, row)
}

// Remove DELETE /v1/admin/external-plugins/:id
func Remove(ctx context.Context, c *app.RequestContext) {
	if err := extplugin_service.Remove(ctx, idOf(c)); err != nil {
		fail(ctx, c, err, code.ExtPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// Enable POST /v1/admin/external-plugins/:id/enable
func Enable(ctx context.Context, c *app.RequestContext) { setEnabled(ctx, c, true) }

// Disable POST /v1/admin/external-plugins/:id/disable
func Disable(ctx context.Context, c *app.RequestContext) { setEnabled(ctx, c, false) }

func setEnabled(ctx context.Context, c *app.RequestContext, on bool) {
	if err := extplugin_service.SetEnabled(ctx, idOf(c), on); err != nil {
		fail(ctx, c, err, code.ExtPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// Refresh POST /v1/admin/external-plugins/:id/refresh 重新拉清单（版本、配置项跟远端走）
func Refresh(ctx context.Context, c *app.RequestContext) {
	mf, err := extplugin_service.Refresh(ctx, idOf(c))
	if err != nil {
		fail(ctx, c, err, code.ExtPluginUnreachable)
		return
	}
	utils.Ok(ctx, c, code.Success, mf)
}

// Health POST /v1/admin/external-plugins/:id/health 探活一次
func Health(ctx context.Context, c *app.RequestContext) {
	state, err := extplugin_service.Health(ctx, idOf(c))
	detail := ""
	if err != nil {
		detail = err.Error()
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"health": state, "error": detail})
}

// CheckUpdates POST /v1/admin/external-plugins/check-updates → {slug: latest_version}
func CheckUpdates(ctx context.Context, c *app.RequestContext) {
	m, err := extplugin_service.CheckUpdates(ctx)
	if err != nil {
		fail(ctx, c, err, code.ExtPluginUnreachable)
		return
	}
	utils.Ok(ctx, c, code.Success, m)
}
