package auth_service

import (
	"context"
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

var (
	ErrOAuthProviderNotFound = code.OAuthProviderNotFound
	ErrOAuthGetUserInfo      = code.OAuthGetUserInfoFailed
	ErrOAuthBindingFailed    = code.OAuthBindingFailed
	ErrOAuthInvalidCode      = code.OAuthInvalidCode
)

func (s *AuthService) OAuthLogin(ctx context.Context, c *app.RequestContext, req *auth.OAuthLoginReq) (*auth.OAuthLoginResp, int) {
	hlog.Infof("[OAuth] OAuthLogin: provider=%s, code_len=%d", req.Provider, len(req.Code))

	if s.oauthManager == nil || !s.oauthManager.HasProvider(req.Provider) {
		hlog.Warnf("[OAuth] OAuthLogin: provider not found: %s", req.Provider)
		return nil, ErrOAuthProviderNotFound
	}

	redirectURI := ""
	if req.RedirectUri != nil {
		redirectURI = *req.RedirectUri
	}
	hlog.Debugf("[OAuth] OAuthLogin: redirect_uri=%s", redirectURI)

	hlog.Infof("[OAuth] OAuthLogin: fetching user info from provider=%s", req.Provider)
	oauthUserInfo, err := s.oauthManager.GetUserInfo(ctx, req.Provider, req.Code, redirectURI)
	if err != nil {
		hlog.Errorf("[OAuth] OAuthLogin: failed to get user info: provider=%s, err=%v", req.Provider, err)
		return nil, ErrOAuthGetUserInfo
	}
	hlog.Infof("[OAuth] OAuthLogin: got user info: provider=%s, provider_uid=%s, username=%s, nickname=%s",
		req.Provider, oauthUserInfo.ProviderUID, oauthUserInfo.Username, oauthUserInfo.Nickname)

	existingOAuth := s.userOauthRepo.FindByProviderAndUID(ctx, req.Provider, oauthUserInfo.ProviderUID)

	var user *entity.User
	isNewUser := false

	if existingOAuth != nil {
		hlog.Infof("[OAuth] OAuthLogin: existing binding found: provider=%s, provider_uid=%s, user_id=%d",
			req.Provider, oauthUserInfo.ProviderUID, existingOAuth.UserId)
		user = s.userRepo.FindByID(ctx, existingOAuth.UserId)
		if user == nil {
			hlog.Errorf("[OAuth] OAuthLogin: bound user not found: user_id=%d", existingOAuth.UserId)
			return nil, code.UserNotFound
		}
		// 被禁用/锁定的账号在这里也必须挡住。
		// 这条路径不校验密码，直接凭第三方绑定关系发令牌 —— 少了这一判，
		// 管理员在后台把客户置成"已禁用"后，对方只要绑过微信就能照常登进来，禁用形同虚设。
		if reason, blocked := middleware.BlockedLoginStatus(user.Status); blocked {
			hlog.CtxWarnf(ctx, "[OAuth] OAuthLogin rejected: status=%d, user_id=%d username=%s",
				user.Status, user.Id, user.Username)
			login_audit_service.RecordFailure(ctx, c, login_audit_service.SubjectUser, 0,
				user.Username, reason, login_audit_service.LoginTypeOAuth, 0)
			// 这里给独立错误码不构成账号枚举：能走到这一步说明请求方已经通过第三方
			// 证明了自己就是该账号的持有人，密码登录那边的顾虑在此不适用，
			// 反而含糊其辞会让被封的客户反复找客服"为什么微信登不上"
			return nil, code.AccountDisabled
		}
		hlog.Infof("[OAuth] OAuthLogin: existing user login: user_id=%d, username=%s", user.Id, user.Username)
	} else {
		isNewUser = true
		hlog.Infof("[OAuth] OAuthLogin: no existing binding, creating new user: provider=%s, provider_uid=%s",
			req.Provider, oauthUserInfo.ProviderUID)

		username := fmt.Sprintf("%s_%s", req.Provider, oauthUserInfo.ProviderUID)
		nickname := oauthUserInfo.Nickname
		if nickname == "" {
			nickname = oauthUserInfo.Username
		}
		if nickname == "" {
			nickname = username
		}

		hlog.Debugf("[OAuth] OAuthLogin: checking nickname moderation: nickname=%s", nickname)
		// if err := moderation.GetClient().CheckText(ctx, moderation.EventNickname, nickname); err != nil {
		// 	hlog.Warnf("[OAuth] OAuthLogin: nickname moderation failed: nickname=%s, err=%v", nickname, err)
		// 	return nil, err
		// }

		// 第三方首次登录建号：无密码、不绑联系方式，也不走开放注册 / 风控 / 推广码
		// （历来如此，拿到第三方身份即视为可信），以后可在个人中心绑定手机号再设密码
		created, ret := s.createUser(ctx, newAccount{Username: username, Nickname: nickname})
		if ret != code.Success {
			hlog.Errorf("[OAuth] OAuthLogin: failed to create user: username=%s, code=%d", username, ret)
			return nil, code.CreateUserFailed
		}
		user = created
		hlog.Infof("[OAuth] OAuthLogin: user created: username=%s, user_id=%d", username, user.Id)

		oauthBinding := &entity.UserOauth{
			UserId:      user.Id,
			Provider:    req.Provider,
			ProviderUid: oauthUserInfo.ProviderUID,
		}

		if !s.userOauthRepo.Create(ctx, oauthBinding) {
			hlog.Errorf("[OAuth] OAuthLogin: failed to create oauth binding: user_id=%d, provider=%s", user.Id, req.Provider)
			return nil, code.OAuthBindingFailed
		}
		hlog.Infof("[OAuth] OAuthLogin: oauth binding created: user_id=%d, provider=%s, provider_uid=%s",
			user.Id, req.Provider, oauthUserInfo.ProviderUID)
		s.publishEvent(ctx, mq.SubjectNotificationSend, "user.oauth.registered", map[string]any{
			"user_id":      user.Id,
			"provider":     req.Provider,
			"provider_uid": oauthUserInfo.ProviderUID,
		})
	}

	accessToken, expire, err := middleware.GenerateToken(user)
	if err != nil {
		hlog.Errorf("[OAuth] OAuthLogin: failed to generate token: user_id=%d, err=%v", user.Id, err)
		return nil, code.TokenGenerateFailed
	}
	// OAuth 登录同样要回填最后登录时间：客户健康分的"长期未登录"信号读的是这个字段，
	// 漏掉这里会让只用第三方登录的客户看起来像从没登录过。
	if !s.userRepo.UpdateLastLogin(ctx, user.Id, time.Now(), c.ClientIP()) {
		hlog.CtxWarnf(ctx, "[OAuth] 回填最后登录时间失败: user_id=%d", user.Id)
	}
	hlog.Infof("[OAuth] OAuthLogin: token generated: user_id=%d, is_new_user=%v, expire=%s",
		user.Id, isNewUser, expire.Format(time.RFC3339))

	resp := &auth.OAuthLoginResp{
		Token:     accessToken,
		Expire:    expire.Format(time.RFC3339),
		IsNewUser: isNewUser,
	}

	s.publishEvent(ctx, mq.SubjectNotificationSend, "user.oauth.login", map[string]any{
		"user_id":  user.Id,
		"provider": req.Provider,
		"is_new":   isNewUser,
	})

	return resp, code.Success
}
