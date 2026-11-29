package middleware

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	gojwt "github.com/golang-jwt/jwt/v4"
)

// 刷新令牌这条路径的前置校验（refreshAllowed）必须对**已过期**的令牌照样生效。
//
// 刷新的定义就是"拿一张过期但还在 MaxRefresh 窗口内的令牌换新的"，
// 所以这里所有真实场景下 ParseToken 都会返回 ValidationErrorExpired。
// 一旦把"解析出错 = 放行给库处理"当作兜底，三道闸（黑名单 / 账号状态 / 改密时间戳）
// 就只对还没过期的令牌生效 —— 等价于登出、封号、改密全都能靠"等令牌自然过期
// 再来刷新"绕过去。下面每条用例都用过期令牌，就是钉住这个语义。

func setupRefreshGuardEnv(t *testing.T) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	if err := InitJWTMiddleware(); err != nil {
		t.Fatalf("init jwt middleware: %v", err)
	}
}

// signRefreshTestToken 手工签一张令牌，exp/orig_iat 由调用方指定。
// 用库的 TokenGenerator 造不出"已过期"的令牌，只能自己签。
func signRefreshTestToken(t *testing.T, userID int64, jti string, origIat, exp time.Time) string {
	t.Helper()
	tok := gojwt.NewWithClaims(gojwt.SigningMethodHS256, gojwt.MapClaims{
		IdentityKeyUserID:    float64(userID),
		IdentityKeyUsername:  "refresh_guard_test",
		IdentityKeyTokenType: TokenTypeUser,
		IdentityKeyJTI:       jti,
		"orig_iat":           origIat.Unix(),
		"exp":                exp.Unix(),
	})
	s, err := tok.SignedString([]byte(globals.Cfg.Security.JWT.Secret))
	if err != nil {
		t.Fatalf("sign token: %v", err)
	}
	return s
}

func refreshCtxWithToken(token string) *app.RequestContext {
	c := app.NewContext(0)
	c.Request.Header.Set("Authorization", "Bearer "+token)
	return c
}

// newRefreshTestUser 建一个用完即删的启用状态账号。
func newRefreshTestUser(t *testing.T, ctx context.Context) int64 {
	t.Helper()
	username := fmt.Sprintf("refresh_guard_test_%d", time.Now().UnixNano())
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		username).Scan(&id); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", id)
	})
	return id
}

// TestRefreshAllowed_ExpiredTokenPassesWhenClean 过期但账号干净时必须放行，
// 否则刷新功能整体不可用（这是最容易被"直接 return false"改坏的一侧）。
func TestRefreshAllowed_ExpiredTokenPassesWhenClean(t *testing.T) {
	setupRefreshGuardEnv(t)
	ctx := context.Background()
	userID := newRefreshTestUser(t, ctx)

	token := signRefreshTestToken(t, userID, NewJTI(),
		time.Now().Add(-30*time.Minute), time.Now().Add(-time.Minute))

	if !refreshAllowed(ctx, refreshCtxWithToken(token)) {
		t.Fatal("过期但账号正常的令牌必须允许刷新，否则刷新路径整体失效")
	}
}

// TestRefreshAllowed_ExpiredTokenRevokedJTIRejected 登出（jti 进黑名单）之后，
// 等访问令牌过期再来刷新，同样必须被拒。
func TestRefreshAllowed_ExpiredTokenRevokedJTIRejected(t *testing.T) {
	setupRefreshGuardEnv(t)
	ctx := context.Background()
	userID := newRefreshTestUser(t, ctx)

	jti := NewJTI()
	token := signRefreshTestToken(t, userID, jti,
		time.Now().Add(-30*time.Minute), time.Now().Add(-time.Minute))

	RevokeJTI(ctx, jti, time.Now().Add(-time.Minute))
	if globals.CacheClient == nil {
		t.Skip("skip: 缓存未初始化，黑名单不可测")
	}
	if !IsJTIRevoked(ctx, jti) {
		t.Fatal("前置条件不成立：jti 未写入黑名单")
	}

	if refreshAllowed(ctx, refreshCtxWithToken(token)) {
		t.Fatal("已登出（jti 在黑名单）的过期令牌不得刷新")
	}
}

// TestRefreshAllowed_ExpiredTokenBannedUserRejected 账号被禁用/锁定之后，
// 手上那张过期令牌不得再换出新的。
func TestRefreshAllowed_ExpiredTokenBannedUserRejected(t *testing.T) {
	setupRefreshGuardEnv(t)
	ctx := context.Background()
	userID := newRefreshTestUser(t, ctx)

	token := signRefreshTestToken(t, userID, NewJTI(),
		time.Now().Add(-30*time.Minute), time.Now().Add(-time.Minute))

	if _, err := globals.DB.Pool.Exec(ctx,
		"UPDATE users SET status = 3 WHERE id = $1", userID); err != nil {
		t.Fatalf("ban user: %v", err)
	}
	if refreshAllowed(ctx, refreshCtxWithToken(token)) {
		t.Fatal("被禁用账号的过期令牌不得刷新")
	}
}

// TestRefreshAllowed_ExpiredTokenAfterPasswordChangeRejected 改密之后，
// 另一台设备上那张（已过期的）旧令牌不得靠刷新续命。
func TestRefreshAllowed_ExpiredTokenAfterPasswordChangeRejected(t *testing.T) {
	setupRefreshGuardEnv(t)
	if globals.CacheClient == nil {
		t.Skip("skip: 缓存未初始化，改密时间戳不可测")
	}
	ctx := context.Background()
	userID := newRefreshTestUser(t, ctx)

	// orig_iat 早于改密时刻
	token := signRefreshTestToken(t, userID, NewJTI(),
		time.Now().Add(-2*time.Hour), time.Now().Add(-time.Minute))
	MarkPasswordChanged(ctx, SubjectUser, userID)

	if refreshAllowed(ctx, refreshCtxWithToken(token)) {
		t.Fatal("签发于改密之前的过期令牌不得刷新")
	}
}

// TestRefreshAllowed_NonExpiryErrorsRejected 只有"纯过期"这一种错误可以继续跑三道闸。
// 签名不对、格式不对、根本没带令牌，一律直接拒 —— 这些令牌本来也刷不出东西，
// 放行只是把判断权交给库，而库那一侧不查黑名单。
func TestRefreshAllowed_NonExpiryErrorsRejected(t *testing.T) {
	setupRefreshGuardEnv(t)
	ctx := context.Background()
	userID := newRefreshTestUser(t, ctx)

	valid := signRefreshTestToken(t, userID, NewJTI(),
		time.Now().Add(-30*time.Minute), time.Now().Add(-time.Minute))

	cases := map[string]*app.RequestContext{
		"没带 Authorization 头": app.NewContext(0),
		"签名被篡改":              refreshCtxWithToken(valid[:len(valid)-4] + "AAAA"),
		"不是 JWT":             refreshCtxWithToken("not-a-jwt"),
	}
	for name, c := range cases {
		if refreshAllowed(ctx, c) {
			t.Errorf("%s：必须直接拒绝", name)
		}
	}
}
