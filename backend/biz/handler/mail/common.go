// Package mail 企业邮箱接口（访客 / 客户端 / 管理端）。路由在 internal/app/mail_module.go，
// 接口文档 docs/mail-api.md。Handler 只做「取参数 → 调 mail_service → 回包」。
package mail

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/mail_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// reply 统一回包：成功 code=10000；失败按 Err 带上原因或数据。
func reply(ctx context.Context, c *app.RequestContext, data any, e *mail_service.Err) {
	if e != nil {
		replyErr(ctx, c, e)
		return
	}
	utils.Ok(ctx, c, code.Success, data)
}

func replyErr(ctx context.Context, c *app.RequestContext, e *mail_service.Err) {
	switch {
	case e.Data != nil:
		utils.ErrorWithData(ctx, c, e.Code, e.Data)
	case e.Detail != "":
		utils.ErrorDetail(ctx, c, e.Code, e.Detail)
	default:
		utils.Error(ctx, c, e.Code)
	}
}

func page(ctx context.Context, c *app.RequestContext, count int64, list any) {
	utils.SuccessPage(ctx, c, code.Success, count, list)
}

// tenant 当前租户；没有时直接回错并返回 false。
func tenant(ctx context.Context, c *app.RequestContext) (int64, bool) {
	tid, ok := middleware.MustTenantID(c)
	if !ok || tid <= 0 {
		utils.Error(ctx, c, code.CartUserIdentityMissing)
		return 0, false
	}
	return tid, true
}

func userActor(ctx context.Context, c *app.RequestContext) mail_service.Actor {
	uid, _ := middleware.GetUserIDFromClaims(ctx, c)
	return mail_service.UserActor(uid)
}

func bind(ctx context.Context, c *app.RequestContext, out any) bool {
	body := c.Request.Body()
	if len(body) == 0 {
		return true
	}
	if err := sonic.Unmarshal(body, out); err != nil {
		utils.BadRequest(ctx, c, err)
		return false
	}
	return true
}

func idParam(c *app.RequestContext, name string) int64 {
	id, _ := strconv.ParseInt(c.Param(name), 10, 64)
	return id
}

func qInt(c *app.RequestContext, name string) int {
	n, _ := strconv.Atoi(strings.TrimSpace(c.Query(name)))
	return n
}

func qInt64(c *app.RequestContext, name string) int64 {
	n, _ := strconv.ParseInt(strings.TrimSpace(c.Query(name)), 10, 64)
	return n
}

func qBool(c *app.RequestContext, name string) *bool {
	switch strings.ToLower(strings.TrimSpace(c.Query(name))) {
	case "1", "true", "yes":
		v := true
		return &v
	case "0", "false", "no":
		v := false
		return &v
	}
	return nil
}

func q(c *app.RequestContext, name string) string { return strings.TrimSpace(c.Query(name)) }
