package middleware

import (
	"context"
	"fmt"
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/cache"

	"github.com/cloudwego/hertz/pkg/app"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	"github.com/hertz-contrib/jwt"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// 冒烟 6.2-2 的 1 秒窗口：吊销时刻和签发时刻原先都只到秒、按 <= 比较，
// 改密后同一秒内重新登录拿到的新令牌被判成旧令牌。现在两边都到微秒。
func TestRevokeTimestampMicrosecond(t *testing.T) {
	prev := globals.CacheClient
	t.Cleanup(func() { globals.CacheClient = prev })
	globals.CacheClient = cache.NewMemory("revoke-us-test:", time.Minute)
	ctx := context.Background()
	const id = int64(9191)
	sec := time.Now().Unix()
	us := sec*1_000_000 + 500_000 // 吊销发生在这一秒的第 500 毫秒

	set := func(v int64) {
		_ = globals.CacheClient.Set(ctx, pwdChangedKey(SubjectAdmin, id), strconv.FormatInt(v, 10), time.Minute)
	}
	cases := []struct {
		name    string
		stored  int64
		claims  jwt.MapClaims
		revoked bool
	}{
		{"同一秒、吊销前 1 微秒签发的旧令牌", us, jwt.MapClaims{IdentityKeyIssuedUs: float64(us - 1), "orig_iat": float64(sec)}, true},
		{"同一秒、吊销后 1 微秒签发的新令牌", us, jwt.MapClaims{IdentityKeyIssuedUs: float64(us + 1), "orig_iat": float64(sec)}, false},
		{"同一微秒按旧令牌处理", us, jwt.MapClaims{IdentityKeyIssuedUs: float64(us), "orig_iat": float64(sec)}, true},
		{"早一秒的令牌", us, jwt.MapClaims{IdentityKeyIssuedUs: float64(us - 1_000_000)}, true},
		{"晚一秒的令牌", us, jwt.MapClaims{IdentityKeyIssuedUs: float64(us + 1_000_000)}, false},
		// 升级前签的令牌没有 iat_us：退回 orig_iat，同一秒一律作废（旧口径）
		{"老令牌同一秒", us, jwt.MapClaims{"orig_iat": float64(sec)}, true},
		{"老令牌下一秒", us, jwt.MapClaims{"orig_iat": float64(sec + 1)}, false},
		// 升级前写进缓存的秒级时间戳：按那一秒的最后一毫秒算
		{"秒级吊销时刻、同一秒的新令牌", sec, jwt.MapClaims{IdentityKeyIssuedUs: float64(sec*1_000_000 + 999_999)}, true},
		{"秒级吊销时刻、下一秒的新令牌", sec, jwt.MapClaims{IdentityKeyIssuedUs: float64((sec + 1) * 1_000_000)}, false},
		{"没有签发时刻的令牌交给其它闸", us, jwt.MapClaims{}, false},
	}
	for _, tc := range cases {
		set(tc.stored)
		if got := tokenIssuedBeforePasswordChange(ctx, tc.claims, SubjectAdmin, id); got != tc.revoked {
			t.Errorf("%s: got revoked=%v, want %v", tc.name, got, tc.revoked)
		}
	}

	// MarkPasswordChanged 写的是微秒，之后马上签的令牌不受影响
	MarkPasswordChanged(ctx, SubjectAdmin, id)
	fresh := jwt.MapClaims{IdentityKeyIssuedUs: float64(time.Now().UnixMicro() + 1), "orig_iat": float64(time.Now().Unix())}
	if tokenIssuedBeforePasswordChange(ctx, fresh, SubjectAdmin, id) {
		t.Fatal("改密之后签的令牌不该被判成旧令牌")
	}
}

// 账号状态闸：不经过禁用接口、直接在库里把账号停掉（或者吊销时间戳没写进缓存），
// 已签出的令牌也要失效；重新启用后马上能用（"不可用"不缓存）。
func TestSubjectActiveGate(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	if err := InitJWTMiddleware(); err != nil {
		t.Fatalf("init jwt: %v", err)
	}
	if err := InitAdminJWTMiddleware(); err != nil {
		t.Fatalf("init admin jwt: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool

	userID := newRefreshTestUser(t, ctx)
	var adminID int64
	if err := pool.QueryRow(ctx, `INSERT INTO admins (username, password, status, tenant_id) VALUES ($1, 'x', 1, 0) RETURNING id`,
		fmt.Sprintf("subject_active_%d", time.Now().UnixNano())).Scan(&adminID); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM admins WHERE id = $1`, adminID) })

	r := route.NewEngine(hzconfig.NewOptions(nil))
	ok := func(ctx context.Context, c *app.RequestContext) {
		_, has := c.Get(AuthMiddleware.IdentityKey)
		c.JSON(200, map[string]any{"code": 0, "identity": has})
	}
	r.GET("/api/v1/admin/info", AdminJWTAuth(), ok)
	r.GET("/api/v1/user/me", JWTAuth(), ok)
	r.GET("/api/v1/orders", JWTAuthOptional(), ok)

	adminTok, _, err := GenerateAdminToken(&entity.Admin{Id: adminID, Username: "subject_active", RoleId: zeronull.Int8(0)})
	if err != nil {
		t.Fatalf("gen admin token: %v", err)
	}
	userTok, _, err := AuthMiddleware.TokenGenerator(&entity.User{Id: userID, Username: "subject_active"})
	if err != nil {
		t.Fatalf("gen user token: %v", err)
	}
	get := func(path, tok string) (int, string) {
		w := ut.PerformRequest(r, "GET", path, nil, ut.Header{Key: "Authorization", Value: "Bearer " + tok})
		return w.Code, w.Body.String()
	}
	setStatus := func(table string, id int64, st int) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE `+table+` SET status = $1 WHERE id = $2`, st, id); err != nil {
			t.Fatalf("set status: %v", err)
		}
	}

	// 管理员
	if st, b := get("/api/v1/admin/info", adminTok); st != 200 {
		t.Fatalf("启用中的管理员应 200: %d %s", st, b)
	}
	setStatus("admins", adminID, 0)
	forgetSubjectActive(SubjectAdmin, adminID) // 模拟缓存过期（多实例时最多晚 subjectActiveTTL）
	if st, b := get("/api/v1/admin/info", adminTok); st != 401 {
		t.Fatalf("停用的管理员应 401: %d %s", st, b)
	}
	setStatus("admins", adminID, 1)
	if st, b := get("/api/v1/admin/info", adminTok); st != 200 {
		t.Fatalf("重新启用后应立刻 200（不可用不缓存）: %d %s", st, b)
	}

	// 客户：禁用 3 / 锁定 4 拦，未激活 2 / 历史脏数据 0 放行（与登录同一把尺子）
	for _, tc := range []struct {
		status int
		ok     bool
	}{{1, true}, {3, false}, {4, false}, {2, true}, {0, true}, {1, true}} {
		setStatus("users", userID, tc.status)
		forgetSubjectActive(SubjectUser, userID)
		st, b := get("/api/v1/user/me", userTok)
		if (st == 200) != tc.ok {
			t.Fatalf("users.status=%d: JWTAuth got %d %s", tc.status, st, b)
		}
		st, b = get("/api/v1/orders", userTok)
		if st != 200 || (tc.ok != (b == `{"code":0,"identity":true}`)) {
			t.Fatalf("users.status=%d: JWTAuthOptional got %d %s", tc.status, st, b)
		}
	}

	// 删掉的客户
	if _, err := pool.Exec(ctx, `UPDATE users SET deleted_at = NOW() WHERE id = $1`, userID); err != nil {
		t.Fatalf("soft delete: %v", err)
	}
	forgetSubjectActive(SubjectUser, userID)
	if st, b := get("/api/v1/user/me", userTok); st != 401 {
		t.Fatalf("删掉的客户应 401: %d %s", st, b)
	}
}
