// Package agreement_service 用户协议 / 隐私政策：登录注册页展示与勾选校验。
//
// 协议文章不单独建表：就是「网站公告」里分类为 agreement 的已发布公告，
// 运营在公告页新建/修订，前端按 ID 拉正文。有几篇就列几篇（用户协议、隐私政策、
// 服务条款各一篇最常见）。
package agreement_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/service/authsetting"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Item 一篇协议。
type Item struct {
	ID    int64  `json:"id"`
	Title string `json:"title"`
	Lang  string `json:"lang"`
}

// List 已发布的协议文章（按 ID 升序，先建的排前面，一般是用户协议）。
func List(ctx context.Context) []Item {
	out := []Item{}
	if globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, title, lang FROM announcements
		 WHERE category = $1 AND status = 1 AND deleted_at IS NULL
		 ORDER BY id ASC`, authsetting.AgreementCategory)
	if err != nil {
		hlog.CtxWarnf(ctx, "agreement: query failed: %v", err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var it Item
		if rows.Scan(&it.ID, &it.Title, &it.Lang) == nil {
			out = append(out, it)
		}
	}
	return out
}

// Required 当前是否要求勾选（开关开着且确实有协议文章）。
func Required(ctx context.Context) bool {
	return authsetting.Load(ctx).AgreementRequired && len(List(ctx)) > 0
}

// Check 校验请求里的 agree 字段。未要求时直接放行。
//
// 服务端也拦一道而不只靠前端勾选框：协议同意是有法律意义的动作，
// 直接调接口绕过勾选框的请求不该被当成"已同意"。
func Check(ctx context.Context, c *app.RequestContext) int {
	if !Required(ctx) {
		return code.Success
	}
	v := strings.ToLower(captcha_service.RequestField(c, "agree", "agreement", "agreed"))
	switch v {
	case "1", "true", "yes", "on":
		return code.Success
	}
	return code.AgreementRequired
}
