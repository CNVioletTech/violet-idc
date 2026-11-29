package auth_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// ResetPasswordReq 通过已绑定邮箱 / 手机号重置密码（找回密码）。
type ResetPasswordReq struct {
	Channel     string `json:"channel"`
	Target      string `json:"target"`
	Code        string `json:"code"`
	NewPassword string `json:"new_password"`
}

// ResetPassword 校验 reset 场景的验证码后改密，并让改密前签发的全部令牌失效。
//
// 「目标没绑定账号」与「验证码错误」统一回 VerifyCodeInvalid，理由同 CodeLogin：
// 找回密码接口不能变成邮箱枚举器。
func (s *AuthService) ResetPassword(ctx context.Context, c *app.RequestContext, req *ResetPasswordReq) int {
	ch, target, ret := ResolveChannelTarget(req.Channel, req.Target)
	if ret != code.Success {
		return ret
	}
	if err := password.ValidateStrength(req.NewPassword); err != nil {
		return code.PasswordTooWeak
	}
	var user *entity.User
	if ch == verify_code_service.ChannelEmail {
		user = s.userRepo.FindByEmail(ctx, target)
	} else {
		user = s.userRepo.FindByPhone(ctx, target)
	}
	if user == nil {
		s.fx.verifyCode(ctx, verify_code_service.SceneReset, ch, target, req.Code)
		return code.VerifyCodeInvalid
	}
	if !s.fx.verifyCode(ctx, verify_code_service.SceneReset, ch, target, strings.TrimSpace(req.Code)) {
		return code.VerifyCodeInvalid
	}
	hashed, err := password.HashPassword(req.NewPassword)
	if err != nil {
		return ErrHashPasswordFailed
	}
	// 只改密码这一列，顺手清掉失败计数/临时锁（被锁的人正是最需要找回密码的）；
	// 迁移来的旧哈希（extra.legacy_password）也一并抹掉，以后只认 bcrypt。
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE users SET password = $1, login_fail_count = 0, locked_until = NULL,
		       extra = CASE WHEN extra IS NULL THEN NULL ELSE extra - 'legacy_password' - 'legacy_password_type' END,
		       updated_at = NOW()
		 WHERE id = $2 AND deleted_at IS NULL`, hashed, user.Id); err != nil {
		hlog.CtxErrorf(ctx, "reset password: update users failed userId=%d: %v", user.Id, err)
		return code.UpdateFailed
	}
	// 改密前签发的所有令牌一次性失效——找回密码多半意味着账号可能已经被人用着
	middleware.MarkPasswordChanged(ctx, middleware.SubjectUser, user.Id)
	login_audit_service.Record(ctx, c, login_audit_service.Event{
		Username:    user.Username,
		SubjectType: login_audit_service.SubjectUser,
		LoginType:   login_audit_service.LoginTypeCode,
		Result:      login_audit_service.ResultSuccess,
		Comments:    "通过" + verify_code_service.SceneLabel(verify_code_service.SceneReset) + "重置密码",
	})
	return code.PasswordResetSuccess
}
