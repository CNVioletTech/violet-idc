package auth_service

import (
	"context"
	"crypto/subtle"
	"fmt"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/auth"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/mq"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// OAuthCallback 处理 OAuth 回调
func (s *AuthService) OAuthCallback(ctx context.Context, c *app.RequestContext, req *auth.OAuthCallbackReq) (*auth.OAuthLoginResp, int) {
	hlog.Infof("[OAuth] OAuthCallback: provider=%s, code_len=%d", req.Provider, len(req.Code))

	if req.Code == "" {
		hlog.Errorf("[OAuth] OAuthCallback: authorization code is empty, query params may have been stripped by reverse proxy")
		return nil, ErrOAuthInvalidCode
	}

	// state 校验不能省：它是这条链路上唯一的 CSRF 防线。
	// 缺了它，攻击者只要把自己的 provider 授权码塞给受害者的浏览器，
	// 就能把受害者账号静默绑到攻击者的第三方身份上（或反过来登进攻击者账号）。
	// state 由 GetOAuthURL 用 jwtSecret 做 HMAC 签名，这里验签+解码，任一步失败都拒绝。
	stateStr := ""
	if req.State != nil {
		stateStr = *req.State
	}
	hlog.Debugf("[OAuth] OAuthCallback: verifying state, state_len=%d", len(stateStr))
	stateData, stateCode := s.verifyAndDecodeState(stateStr)
	if stateCode != code.Success {
		hlog.Warnf("[OAuth] OAuthCallback: state verification failed: provider=%s, code=%d", req.Provider, stateCode)
		return nil, ErrOAuthInvalidState
	}
	hlog.Debugf("[OAuth] OAuthCallback: state verified, redirect_uri=%s", stateData.RedirectURI)
	// 签名 + 过期只证明"这段 state 是我们签的、还没过期"；同一段 state 在有效期内
	// 被拿去反复换登录仍然签得过，这里按 nonce 一次性认领。
	if !claimOAuthNonce(ctx, stateData.Nonce) {
		hlog.Warnf("[OAuth] OAuthCallback: state replayed: provider=%s", req.Provider)
		return nil, ErrOAuthInvalidState
	}
	// 浏览器绑定：state 里的 nonce 必须与发起授权时下发的 Cookie 一致，
	// 否则这条回调不是本浏览器发起的授权（登录 CSRF）。Cookie 用完即清。
	cookieNonce := middleware.AuthCookieToken(c, middleware.OAuthNonceCookie)
	middleware.ClearOAuthNonceCookie(c)
	if cookieNonce == "" || subtle.ConstantTimeCompare([]byte(cookieNonce), []byte(stateData.Nonce)) != 1 {
		hlog.Warnf("[OAuth] OAuthCallback: state 与发起方 Cookie 不匹配: provider=%s cookie_present=%v",
			req.Provider, cookieNonce != "")
		return nil, ErrOAuthInvalidState
	}

	if s.oauthManager == nil || !s.oauthManager.HasProvider(req.Provider) {
		hlog.Warnf("[OAuth] OAuthCallback: provider not found: %s", req.Provider)
		return nil, ErrOAuthProviderNotFound
	}

	// 确定重定向 URI
	redirectURI := ""
	providerConfig := s.providerConfig(req.Provider)
	if providerConfig != nil {
		redirectURI = providerConfig.CallbackURL
	} else {
		return nil, ErrOAuthMissingRedirect
	}

	hlog.Infof("[OAuth] OAuthCallback: fetching user info from provider=%s, redirect_uri=%s", req.Provider, redirectURI)
	oauthUserInfo, err := s.oauthManager.GetUserInfo(ctx, req.Provider, req.Code, redirectURI)
	if err != nil {
		hlog.Errorf("[OAuth] OAuthCallback: failed to get user info: provider=%s, err=%v", req.Provider, err)
		return nil, ErrOAuthGetUserInfo
	}
	hlog.Infof("[OAuth] OAuthCallback: got user info: provider=%s, provider_uid=%s, username=%s, nickname=%s",
		req.Provider, oauthUserInfo.ProviderUID, oauthUserInfo.Username, oauthUserInfo.Nickname)

	existingOAuth := s.userOauthRepo.FindByProviderAndUID(ctx, req.Provider, oauthUserInfo.ProviderUID)

	var user *entity.User
	isNewUser := false

	if existingOAuth != nil {
		hlog.Infof("[OAuth] OAuthCallback: existing binding found: provider=%s, provider_uid=%s, user_id=%d",
			req.Provider, oauthUserInfo.ProviderUID, existingOAuth.UserId)
		user = s.userRepo.FindByID(ctx, existingOAuth.UserId)
		if user == nil {
			hlog.Errorf("[OAuth] OAuthCallback: bound user not found: user_id=%d", existingOAuth.UserId)
			return nil, code.UserNotFound
		}
		// 同 OAuthLogin：这条路径不校验密码，直接凭第三方绑定关系发令牌，
		// 不判 status 的话被禁用的客户绑过微信就能绕开封禁
		if reason, blocked := middleware.BlockedLoginStatus(user.Status); blocked {
			hlog.CtxWarnf(ctx, "[OAuth] OAuthCallback rejected: status=%d, user_id=%d username=%s",
				user.Status, user.Id, user.Username)
			login_audit_service.RecordFailure(ctx, c, login_audit_service.SubjectUser, 0,
				user.Username, reason, login_audit_service.LoginTypeOAuth, 0)
			return nil, code.AccountDisabled
		}
		hlog.Infof("[OAuth] OAuthCallback: existing user login: user_id=%d, username=%s", user.Id, user.Username)
	} else {
		isNewUser = true
		hlog.Infof("[OAuth] OAuthCallback: no existing binding, creating new user: provider=%s, provider_uid=%s",
			req.Provider, oauthUserInfo.ProviderUID)

		username := fmt.Sprintf("%s_%s", req.Provider, oauthUserInfo.ProviderUID)
		nickname := oauthUserInfo.Nickname
		if nickname == "" {
			nickname = oauthUserInfo.Username
		}
		if nickname == "" {
			nickname = username
		}

		// 第三方首次登录建号：无密码、不绑联系方式，也不走开放注册 / 风控 / 推广码
		// （历来如此，拿到第三方身份即视为可信），以后可在个人中心绑定手机号再设密码
		created, ret := s.createUser(ctx, newAccount{Username: username, Nickname: nickname})
		if ret != code.Success {
			hlog.Errorf("[OAuth] OAuthCallback: failed to create user: username=%s, code=%d", username, ret)
			return nil, code.CreateUserFailed
		}
		user = created
		hlog.Infof("[OAuth] OAuthCallback: user created: username=%s, user_id=%d", username, user.Id)

		oauthBinding := &entity.UserOauth{
			UserId:      user.Id,
			Provider:    req.Provider,
			ProviderUid: oauthUserInfo.ProviderUID,
		}

		if !s.userOauthRepo.Create(ctx, oauthBinding) {
			hlog.Errorf("[OAuth] OAuthCallback: failed to create oauth binding: user_id=%d, provider=%s", user.Id, req.Provider)
			return nil, code.OAuthBindingFailed
		}
		hlog.Infof("[OAuth] OAuthCallback: oauth binding created: user_id=%d, provider=%s, provider_uid=%s",
			user.Id, req.Provider, oauthUserInfo.ProviderUID)
		s.publishEvent(ctx, mq.SubjectNotificationSend, "user.oauth.registered", map[string]any{
			"user_id":      user.Id,
			"provider":     req.Provider,
			"provider_uid": oauthUserInfo.ProviderUID,
		})
	}

	accessToken, expire, err := middleware.GenerateToken(user)
	if err != nil {
		hlog.Errorf("[OAuth] OAuthCallback: failed to generate token: user_id=%d, err=%v", user.Id, err)
		return nil, code.TokenGenerateFailed
	}
	// OAuth 登录同样要回填最后登录时间：客户健康分的"长期未登录"信号读的是这个字段，
	// 漏掉这里会让只用第三方登录的客户看起来像从没登录过。
	if !s.userRepo.UpdateLastLogin(ctx, user.Id, time.Now(), c.ClientIP()) {
		hlog.CtxWarnf(ctx, "[OAuth] 回填最后登录时间失败: user_id=%d", user.Id)
	}
	hlog.Infof("[OAuth] OAuthCallback: token generated: user_id=%d, is_new_user=%v, expire=%s",
		user.Id, isNewUser, expire.Format(time.RFC3339))

	resp := &auth.OAuthLoginResp{
		Token:     accessToken,
		Expire:    expire.Format(time.RFC3339),
		IsNewUser: isNewUser,
	}

	s.publishEvent(ctx, mq.SubjectNotificationSend, "user.oauth.callback_login", map[string]any{
		"user_id":  user.Id,
		"provider": req.Provider,
		"is_new":   isNewUser,
	})

	return resp, code.Success
}
