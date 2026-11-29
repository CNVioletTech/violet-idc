// Package wasmplugin 后台「WASM 插件」接口：上传安装 / 从市场安装 / 启停 / 检查更新 / 升级 / 删除。
package wasmplugin

import (
	"context"
	"fmt"
	"io"
	"strconv"
	"strings"

	"Printf/backend_template/biz/service/wasmplugin_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func fail(ctx context.Context, c *app.RequestContext, err error, fallback int) {
	rc, detail := wasmplugin_service.CodeOf(err, fallback)
	utils.ErrorDetail(ctx, c, rc, detail)
}

func idOf(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

// List GET /v1/admin/wasm-plugins
func List(ctx context.Context, c *app.RequestContext) {
	items, err := wasmplugin_service.List(ctx)
	if err != nil {
		fail(ctx, c, err, code.WasmPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": items, "count": len(items),
		"local_dev": wasmplugin_service.LocalDev(), "max_bytes": wasmplugin_service.MaxWasmBytes})
}

func readUpload(c *app.RequestContext) ([]byte, error) {
	fh, err := c.FormFile("file")
	if err != nil {
		return nil, err
	}
	if fh.Size > wasmplugin_service.MaxWasmBytes {
		return nil, &wasmplugin_service.Error{Code: code.WasmPluginTooLarge,
			Err: fmt.Errorf("插件文件 %d 字节超过上限 %d", fh.Size, wasmplugin_service.MaxWasmBytes)}
	}
	f, err := fh.Open()
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return io.ReadAll(io.LimitReader(f, wasmplugin_service.MaxWasmBytes+1))
}

// Inspect POST /v1/admin/wasm-plugins/inspect (multipart file) → 清单预览，不落库
func Inspect(ctx context.Context, c *app.RequestContext) {
	wasm, err := readUpload(c)
	if err != nil {
		fail(ctx, c, err, code.WasmPluginInvalid)
		return
	}
	mf, err := wasmplugin_service.Preview(ctx, wasm)
	if err != nil {
		fail(ctx, c, err, code.WasmPluginInvalid)
		return
	}
	utils.Ok(ctx, c, code.Success, mf)
}

// Upload POST /v1/admin/wasm-plugins (multipart: file, signature)
func Upload(ctx context.Context, c *app.RequestContext) {
	wasm, err := readUpload(c)
	if err != nil {
		fail(ctx, c, err, code.WasmPluginInvalid)
		return
	}
	row, err := wasmplugin_service.Install(ctx, wasm, strings.TrimSpace(string(c.FormValue("signature"))), "upload")
	if err != nil {
		fail(ctx, c, err, code.WasmPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, row)
}

// InstallFromMarket POST /v1/admin/wasm-plugins/install {slug}
func InstallFromMarket(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Slug string `json:"slug"`
	}
	if err := c.BindJSON(&b); err != nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	row, err := wasmplugin_service.InstallFromMarket(ctx, b.Slug)
	if err != nil {
		fail(ctx, c, err, code.WasmPluginMarketFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, row)
}

// Remove DELETE /v1/admin/wasm-plugins/:id
func Remove(ctx context.Context, c *app.RequestContext) {
	if err := wasmplugin_service.Remove(ctx, idOf(c)); err != nil {
		fail(ctx, c, err, code.WasmPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// Enable POST /v1/admin/wasm-plugins/:id/enable
func Enable(ctx context.Context, c *app.RequestContext) { setEnabled(ctx, c, true) }

// Disable POST /v1/admin/wasm-plugins/:id/disable
func Disable(ctx context.Context, c *app.RequestContext) { setEnabled(ctx, c, false) }

func setEnabled(ctx context.Context, c *app.RequestContext, on bool) {
	if err := wasmplugin_service.SetEnabled(ctx, idOf(c), on); err != nil {
		fail(ctx, c, err, code.WasmPluginSaveFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// CheckUpdates POST /v1/admin/wasm-plugins/check-updates → {slug: latest_version}
func CheckUpdates(ctx context.Context, c *app.RequestContext) {
	m, err := wasmplugin_service.CheckUpdates(ctx)
	if err != nil {
		fail(ctx, c, err, code.WasmPluginMarketFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, m)
}

// Upgrade POST /v1/admin/wasm-plugins/:id/upgrade 从市场装最新版
func Upgrade(ctx context.Context, c *app.RequestContext) {
	row, err := wasmplugin_service.Upgrade(ctx, idOf(c))
	if err != nil {
		fail(ctx, c, err, code.WasmPluginMarketFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, row)
}
