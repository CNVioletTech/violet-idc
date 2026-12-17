package domain

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/domain_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 访客也能用（JWTAuthOptional） ====================

// Availability GET /api/v1/domain/availability 域名产品线现在是否可用
func Availability(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, domain_service.Availability(ctx))
}

// Suffixes GET /api/v1/domain/suffixes 在售后缀与价格（?include_test=1 非生产环境带上测试后缀）
func Suffixes(ctx context.Context, c *app.RequestContext) {
	inc := qBool(c, "include_test")
	list := domain_service.PublicSuffixes(ctx, inc != nil && *inc)
	utils.Ok(ctx, c, code.Success, map[string]any{"list": list})
}

// Check POST /api/v1/domain/check 查询（单个 / 批量）。需要人机验证时回 72005，data.captcha 是验证码参数。
func Check(ctx context.Context, c *app.RequestContext) {
	var req domain_service.CheckReq
	if !bind(ctx, c, &req) {
		return
	}
	actor := domain_service.CheckActor{TenantID: middleware.TenantIDFromRequest(c), IP: c.ClientIP()}
	resp, e := domain_service.Check(ctx, actor, &req, func() bool {
		return captcha_service.Verify(ctx, c) == code.Success
	})
	if e != nil {
		if e.Code == code.DomainCaptchaRequired {
			utils.ErrorWithData(ctx, c, e.Code, map[string]any{"captcha": captcha_service.ClientConfig(ctx)})
			return
		}
		replyErr(ctx, c, e)
		return
	}
	utils.Ok(ctx, c, code.Success, resp)
}
