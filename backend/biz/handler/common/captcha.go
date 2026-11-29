package common

import (
	"context"

	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

// VerifyCaptchaReq 验证码验证请求（旧接口 POST /api/v1/captcha/verify）。
type VerifyCaptchaReq struct {
	ID     string `json:"id"`
	Answer string `json:"answer"`
	Token  string `json:"token"`
}

// VerifyCaptcha 单独核验一次验证码（一次性，验过即作废）。
// 出题在 biz/handler/auth.Captcha；这里交给同一个验证码插件判题。
func VerifyCaptcha(ctx context.Context, c *app.RequestContext) {
	var req VerifyCaptchaReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	p := captcha_service.Provider(ctx)
	if p == nil || (req.ID == "" && req.Token == "") {
		utils.Error(ctx, c, code.CaptchaVerifyFailed)
		return
	}
	if err := p.Verify(ctx, plugin.CaptchaInput{ID: req.ID, Answer: req.Answer, Token: req.Token, ClientIP: c.ClientIP()}); err != nil {
		utils.Error(ctx, c, code.CaptchaVerifyFailed)
		return
	}
	utils.Ok(ctx, c, code.CaptchaVerifySuccess, nil)
}
