// Package adminentry 管理后台入口码的管理接口。
package adminentry

import (
	"context"

	"Printf/backend_template/biz/service/admin_entry"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// Get GET /v1/admin/entry-code 当前入口码（需已登录管理员）
func Get(ctx context.Context, c *app.RequestContext) {
	v := admin_entry.Current(ctx)
	utils.Ok(ctx, c, code.Success, map[string]any{"code": v, "path": "/console/e/" + v})
}

// Set PUT /v1/admin/entry-code  {"code":"abc123"}  留空则随机生成
func Set(ctx context.Context, c *app.RequestContext) {
	var b struct {
		Code string `json:"code"`
	}
	_ = sonic.Unmarshal(c.Request.Body(), &b)
	if b.Code == "" {
		v, err := admin_entry.Generate()
		if err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
		b.Code = v
	}
	if err := admin_entry.Set(ctx, b.Code); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"code": b.Code, "path": "/console/e/" + b.Code})
}
