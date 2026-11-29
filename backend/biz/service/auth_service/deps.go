package auth_service

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/biz/service/verify_code_service"
	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/mq"
	"Printf/backend_template/pkg/oauth"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	json "github.com/goccy/go-json"
)

type userRepository interface {
	FindByID(ctx context.Context, id int64) *entity.User
	FindByUsername(ctx context.Context, username string) *entity.User
	FindByEmail(ctx context.Context, email string) *entity.User
	FindByPhone(ctx context.Context, phone string) *entity.User
	Create(ctx context.Context, user *entity.User) bool
	UpdateLastLogin(ctx context.Context, id int64, at time.Time, ip string) bool
	ClearLoginLock(ctx context.Context, id int64) bool
}

type userOAuthRepository interface {
	FindByProviderAndUID(ctx context.Context, provider, providerUID string) *entity.UserOauth
	Create(ctx context.Context, userOauth *entity.UserOauth) bool
}

// occupancy 某个唯一键（用户名 / 手机号 / 邮箱）在 users 表里的占用情况。
type occupancy int

const (
	occupantNone    occupancy = iota // 没人用
	occupantActive                   // 被一个正常账号占着
	occupantDeleted                  // 被一个已注销（软删）的账号占着
)

// accountLookup 按唯一键查占用情况，**连软删的行一起看**。
//
// users 上 username / phone / email 的唯一索引都不区分软删（不是 partial index），
// 而 userRepository 的 FindBy* 全带 deleted_at IS NULL：已注销账号的手机号
// FindByPhone 查不到，INSERT 时却照样撞唯一键。建号前后用它把原因说清楚。
type accountLookup interface {
	// Occupant column 只认 username / phone / email。
	Occupant(ctx context.Context, column, value string) occupancy
}

// dbAccountLookup accountLookup 的默认实现，直接查 users。
type dbAccountLookup struct{}

func (dbAccountLookup) Occupant(ctx context.Context, column, value string) occupancy {
	switch column {
	case "username", "phone", "email":
	default:
		return occupantNone
	}
	if value == "" || globals.DB == nil || globals.DB.Pool == nil {
		return occupantNone
	}
	var deleted bool
	// 唯一索引保证最多一行；ORDER BY 只是防御历史脏数据（先认正常账号）
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT deleted_at IS NOT NULL FROM users WHERE `+column+` = $1
		  ORDER BY (deleted_at IS NULL) DESC LIMIT 1`, value).Scan(&deleted)
	if err != nil {
		return occupantNone
	}
	if deleted {
		return occupantDeleted
	}
	return occupantActive
}

// sideEffects 建号 / 登录 / 发码路径上直接读写全局资源（数据库、通知插件）的几步。
//
// 默认就是真实实现，New 里装好；同包测试把它们换成桩——这些函数自己打 globals.DB，
// 脱库跑会空指针。业务代码一律经由这里调用，别在新代码里直接点名那几个包。
type sideEffects struct {
	checkRegister    func(ctx context.Context, ip, email, phone string) int
	bindRegistered   func(ctx context.Context, ip string, userID int64)
	bindReferral     func(ctx context.Context, userID int64, ref string)
	audit            func(ctx context.Context, c *app.RequestContext, ev login_audit_service.Event)
	channelAvailable func(ch verify_code_service.Channel) bool
	sendCode         func(ctx context.Context, req verify_code_service.SendRequest) int
	verifyCode       func(ctx context.Context, scene verify_code_service.Scene, ch verify_code_service.Channel, target, input string) bool
	// setInitialPassword 无密码账号写入第一个密码（只在密码仍为空时生效）
	setInitialPassword func(ctx context.Context, userID int64, hash string) (bool, error)
}

var errNoDB = errors.New("database unavailable")

func defaultSideEffects() sideEffects {
	return sideEffects{
		checkRegister:      riskCheckRegister,
		bindRegistered:     riskBindRegistered,
		bindReferral:       bindRegisterRef,
		audit:              login_audit_service.Record,
		channelAvailable:   verify_code_service.ChannelAvailable,
		sendCode:           verify_code_service.Send,
		verifyCode:         verify_code_service.Verify,
		setInitialPassword: setInitialPasswordDB,
	}
}

// auditFailure 同 login_audit_service.RecordFailure，走可替换的 audit。
func (s *AuthService) auditFailure(ctx context.Context, c *app.RequestContext, username, reason string, loginType int16) {
	s.fx.audit(ctx, c, login_audit_service.Event{
		Username:    username,
		SubjectType: login_audit_service.SubjectUser,
		LoginType:   loginType,
		Result:      login_audit_service.ResultFail,
		FailReason:  reason,
	})
}

type oauthManager interface {
	HasProvider(name string) bool
	GetAuthURL(providerName, state, redirectURI string) (string, error)
	GetUserInfo(ctx context.Context, providerName, code, redirectURI string) (*oauth.OAuthUserInfo, error)
}

type Options struct {
	UserRepo      userRepository
	UserOauthRepo userOAuthRepository
	// AccountLookup 连软删一起查唯一键占用；留空查 users 表。
	AccountLookup accountLookup
	OAuthManager  oauthManager
	OAuthConfig   *config.OAuthConfig
	JWTSecret     string
	MessageQueue  mq.MessageQueue
	EventSource   string
}

func defaultOptions() Options {
	return Options{
		UserRepo:      repo.NewUserAuthAccessWithPool(nil),
		UserOauthRepo: repo.NewUserOauthAuthAccessWithPool(nil),
		AccountLookup: dbAccountLookup{},
		OAuthManager:  oauth.GetManager(),
		EventSource:   "auth-service",
	}
}

func (s *AuthService) signState(payload string) string {
	secret := []byte(s.jwtSecret)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	sig := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	return payload + "." + sig
}

func (s *AuthService) verifyAndDecodeState(state string) (*OAuthState, int) {
	parts := strings.SplitN(state, ".", 2)
	if len(parts) != 2 {
		return nil, code.OAuthInvalidState
	}
	payload, sig := parts[0], parts[1]

	secret := []byte(s.jwtSecret)
	mac := hmac.New(sha256.New, secret)
	mac.Write([]byte(payload))
	expectedSig := base64.URLEncoding.EncodeToString(mac.Sum(nil))
	if !hmac.Equal([]byte(sig), []byte(expectedSig)) {
		return nil, code.OAuthInvalidState
	}

	decoded, err := base64.URLEncoding.DecodeString(payload)
	if err != nil {
		return nil, code.OAuthInvalidState
	}

	var oauthState OAuthState
	if err := json.Unmarshal(decoded, &oauthState); err != nil {
		return nil, code.OAuthInvalidState
	}
	// 老版本 state 没有 e 字段：签名密钥一样，Exp 为 0 直接按过期处理。
	if oauthState.Exp <= 0 || time.Now().Unix() > oauthState.Exp {
		return nil, code.OAuthInvalidState
	}
	if oauthState.Nonce == "" {
		return nil, code.OAuthInvalidState
	}

	return &oauthState, code.Success
}

// claimOAuthNonce 一次性认领 state 里的 nonce：同一段 state 只能换一次登录。
// 缓存不可用时放行（签名 + 过期 + 发起方 Cookie 绑定仍在），计入 fail-open 告警。
func claimOAuthNonce(ctx context.Context, nonce string) bool {
	cs := globals.CacheClient
	if cs == nil {
		alert.FailOpenf(ctx, alert.GuardOAuthState, "缓存未初始化，state 一次性校验未生效")
		return true
	}
	ok, err := cs.SetNX(ctx, "oauth:state:"+nonce, "1", oauthStateTTL)
	if err != nil {
		alert.FailOpenf(ctx, alert.GuardOAuthState, "state nonce 写入失败 err=%v", err)
		return true
	}
	return ok
}

func (s *AuthService) providerConfig(provider string) *config.OAuthProviderConfig {
	if s.oauthConfig == nil {
		return nil
	}

	switch provider {
	case "github":
		return &s.oauthConfig.GitHub
	case "discord":
		return &s.oauthConfig.Discord
	case "qq":
		return &s.oauthConfig.QQ
	case "bilibili":
		return &s.oauthConfig.Bilibili
	default:
		return nil
	}
}

func (s *AuthService) publishEvent(ctx context.Context, subject string, eventType string, payload any) {
	envelope, err := mq.NewEventEnvelope(subject, eventType, s.eventSource, "", payload)
	if err != nil {
		hlog.CtxWarnf(ctx, "publish event build failed: subject=%s err=%v", subject, err)
		return
	}
	if err := mq.PublishEnvelope(ctx, s.messageQueue, envelope); err != nil {
		hlog.CtxWarnf(ctx, "publish event failed: subject=%s err=%v", subject, err)
	}
}
