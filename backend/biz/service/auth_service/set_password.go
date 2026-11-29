package auth_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/captcha_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 无密码账号（验证码登录自动注册、第三方首次登录建的号）在个人中心补设登录密码。
//
// 为什么不复用「修改密码」：那条路要校验旧密码，这类账号根本没有旧密码；
// 也不复用「找回密码」：找回会让改密前签发的令牌全部失效，把正在操作的这个会话也踢掉，
// 而这里是本人在已登录状态下第一次设密码，没有"账号可能被盗"的前提。
// 安全上靠两点兜住：只在密码确实为空时可用；必须收得到已绑定手机号 / 邮箱上的验证码——
// 令牌被偷走的人拿不到这个码，没法替本人把密码"设"上。

// SetPasswordCodeReq 设置密码前发码。
type SetPasswordCodeReq struct {
	// Channel email / sms；留空时优先短信（绑了手机号且短信渠道可用），否则邮件。
	Channel string `json:"channel"`
}

// InitPasswordReq 设置登录密码。
type InitPasswordReq struct {
	Channel     string `json:"channel"`
	Code        string `json:"code"`
	NewPassword string `json:"new_password"`
}

// SendSetPasswordCode 给当前账号已绑定的手机号 / 邮箱发「设置密码」验证码。
// 第二个返回值是实际使用的渠道（email / sms），前端据此提示"已发送到手机 / 邮箱"。
func (s *AuthService) SendSetPasswordCode(ctx context.Context, c *app.RequestContext, userID int64, req *SetPasswordCodeReq) (int, string) {
	user, ret := s.passwordlessUser(ctx, userID)
	if ret != code.Success {
		return ret, ""
	}
	ch, target, ret := s.boundTarget(user, req.Channel, true)
	if ret != code.Success {
		return ret, ""
	}
	if ret := captcha_service.Check(ctx, c, captcha_service.SceneSendCode); ret != code.Success {
		return ret, ""
	}
	ret = s.fx.sendCode(ctx, verify_code_service.SendRequest{
		Channel: ch, Target: target, Scene: verify_code_service.SceneSetPassword,
		ClientIP: c.ClientIP(), RecipientName: DisplayName(user),
	})
	return ret, string(ch)
}

// InitPassword 核验「设置密码」验证码后写入密码。**不吊销当前会话**（理由见文件头）。
func (s *AuthService) InitPassword(ctx context.Context, userID int64, req *InitPasswordReq) int {
	user, ret := s.passwordlessUser(ctx, userID)
	if ret != code.Success {
		return ret
	}
	if err := password.ValidateStrength(req.NewPassword); err != nil {
		return code.PasswordTooWeak
	}
	// 核验不要求渠道插件仍然启用：码已经发出去了，插件这会儿被停掉不该让人白等
	ch, target, ret := s.boundTarget(user, req.Channel, false)
	if ret != code.Success {
		return ret
	}
	if !s.fx.verifyCode(ctx, verify_code_service.SceneSetPassword, ch, target, strings.TrimSpace(req.Code)) {
		return code.VerifyCodeInvalid
	}
	hashed, err := password.HashPassword(req.NewPassword)
	if err != nil {
		return ErrHashPasswordFailed
	}
	ok, err := s.fx.setInitialPassword(ctx, user.Id, hashed)
	if err != nil {
		hlog.CtxErrorf(ctx, "set password: update users failed userId=%d: %v", user.Id, err)
		return code.UpdateFailed
	}
	if !ok {
		// 核验和写入之间被另一个请求抢先设上了
		return code.PasswordAlreadySet
	}
	hlog.CtxInfof(ctx, "set password: user %d set initial password via %s", user.Id, ch)
	return code.PasswordSetSuccess
}

// passwordlessUser 当前账号，且必须还没有密码。
func (s *AuthService) passwordlessUser(ctx context.Context, userID int64) (*entity.User, int) {
	user := s.userRepo.FindByID(ctx, userID)
	if user == nil {
		return nil, code.UserNotFound
	}
	if user.Password != "" {
		return nil, code.PasswordAlreadySet
	}
	return user, code.Success
}

// boundTarget 在账号已绑定的联系方式里挑发码目标。
// needChannel 为真时还要求对应的通知插件已启用（发码时）。
func (s *AuthService) boundTarget(user *entity.User, channel string, needChannel bool) (verify_code_service.Channel, string, int) {
	phone := strings.TrimSpace(string(user.Phone))
	email := strings.TrimSpace(string(user.Email))
	if phone == "" && email == "" {
		return "", "", code.ContactRequiredForPassword
	}
	usable := func(ch verify_code_service.Channel, target string) bool {
		return target != "" && (!needChannel || s.fx.channelAvailable(ch))
	}
	if ch, ok := verify_code_service.ParseChannel(channel); ok {
		target := email
		if ch == verify_code_service.ChannelSMS {
			target = phone
		}
		if target == "" {
			return "", "", code.ContactRequiredForPassword
		}
		if !usable(ch, target) {
			return "", "", code.VerifyCodeChannelUnavailable
		}
		return ch, target, code.Success
	}
	if usable(verify_code_service.ChannelSMS, phone) {
		return verify_code_service.ChannelSMS, phone, code.Success
	}
	if usable(verify_code_service.ChannelEmail, email) {
		return verify_code_service.ChannelEmail, email, code.Success
	}
	return "", "", code.VerifyCodeChannelUnavailable
}

// setInitialPasswordDB 只在密码仍为空时写入（并发两次提交只成功一次）；
// 顺手清掉失败计数与临时锁。返回是否真的写进去了。
func setInitialPasswordDB(ctx context.Context, userID int64, hash string) (bool, error) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return false, errNoDB
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE users SET password = $1, login_fail_count = 0, locked_until = NULL, updated_at = NOW()
		 WHERE id = $2 AND deleted_at IS NULL AND COALESCE(password, '') = ''`, hash, userID)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}
