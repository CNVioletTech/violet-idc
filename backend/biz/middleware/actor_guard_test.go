package middleware

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	gojwt "github.com/golang-jwt/jwt/v4"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// 「这个标签页以为自己是谁」的比对（#124 webc2-01、weba3-11）。真连库、走真的鉴权中间件：
// 全局那一层和线上一样挂 Locale → CookieCSRFGuard → ActorGuard，后面是各路由自己的 JWTAuth / AdminJWTAuth。

type actorReply struct {
	status   int
	code     int
	message  string
	seenUser int64 // 处理函数里看到的登录用户；没走到处理函数是 0
	mismatch string
}

type actorEnv struct {
	t      *testing.T
	engine *route.Engine
}

// newActorEnv 连库、初始化两套 JWT，搭一个和线上同样顺序的引擎。库连不上就跳过（跑全量时要确认没跳）。
func newActorEnv(t *testing.T) *actorEnv {
	t.Helper()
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
	r := route.NewEngine(hzconfig.NewOptions(nil))
	r.Use(Locale(), CookieCSRFGuard(), ActorGuard())
	who := func(ctx context.Context, c *app.RequestContext) {
		uid, _ := GetUserIDFromContext(ctx, c)
		c.JSON(200, map[string]any{"code": 0, "success": true, "user": uid})
	}
	r.GET("/api/v1/user/me", JWTAuth(), who)
	r.PUT("/api/v1/tenant", JWTAuth(), who)
	r.GET("/api/v1/orders", JWTAuthOptional(), who)
	r.POST("/api/v1/auth/logout", JWTAuth(), LogoutHandler())
	// 管理员那边只看这一层拦不拦：权限点的判断不在这次范围里，用一个不过鉴权的处理函数代替
	r.GET("/api/v1/admin/ping", who)
	r.POST("/api/v1/admin/ping", who)
	return &actorEnv{t: t, engine: r}
}

type actorReq struct {
	method, path  string
	userCookie    string
	adminCookie   string
	actor         string
	authorization string
	lang          string
}

func (e *actorEnv) do(q actorReq) actorReply {
	e.t.Helper()
	if q.method == "" {
		q.method = "GET"
	}
	if q.path == "" {
		q.path = "/api/v1/user/me"
	}
	headers := []ut.Header{{Key: CSRFHeader, Value: "XMLHttpRequest"}}
	var cookies []string
	if q.userCookie != "" {
		cookies = append(cookies, UserAuthCookie+"="+q.userCookie)
	}
	if q.adminCookie != "" {
		cookies = append(cookies, AdminAuthCookie+"="+q.adminCookie)
	}
	if len(cookies) > 0 {
		headers = append(headers, ut.Header{Key: "Cookie", Value: strings.Join(cookies, "; ")})
	}
	if q.actor != "" {
		headers = append(headers, ut.Header{Key: ActorHeader, Value: q.actor})
	}
	if q.authorization != "" {
		headers = append(headers, ut.Header{Key: "Authorization", Value: q.authorization})
	}
	if q.lang != "" {
		headers = append(headers, ut.Header{Key: "Accept-Language", Value: q.lang})
	}
	w := ut.PerformRequest(e.engine, q.method, q.path, nil, headers...)
	var body struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		User    int64  `json:"user"`
	}
	_ = sonic.Unmarshal(w.Body.Bytes(), &body)
	return actorReply{
		status: w.Code, code: body.Code, message: body.Message, seenUser: body.User,
		mismatch: string(w.Header().Peek(ActorMismatchHeader)),
	}
}

func actorUserToken(t *testing.T, id int64) string {
	t.Helper()
	tok, _, err := AuthMiddleware.TokenGenerator(&entity.User{Id: id, Username: fmt.Sprintf("actor_%d", id)})
	if err != nil {
		t.Fatalf("gen user token: %v", err)
	}
	return tok
}

func actorAdmin(t *testing.T, ctx context.Context) (int64, string) {
	t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO admins (username, password, status, tenant_id) VALUES ($1, 'x', 1, 0) RETURNING id`,
		fmt.Sprintf("actor_guard_%d", time.Now().UnixNano())).Scan(&id); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM admins WHERE id = $1`, id) })
	tok, _, err := GenerateAdminToken(&entity.Admin{Id: id, Username: "actor_guard", RoleId: zeronull.Int8(0)})
	if err != nil {
		t.Fatalf("gen admin token: %v", err)
	}
	return id, tok
}

func actorOf(kind string, id int64) string { return fmt.Sprintf("%s:%d", kind, id) }

// 同一个人照常；换了人被拒（读、写都拒，处理函数没跑）；没带头照旧。
func TestActorGuard_UserSameDifferentAndNoHeader(t *testing.T) {
	e := newActorEnv(t)
	ctx := context.Background()
	a, b := newRefreshTestUser(t, ctx), newRefreshTestUser(t, ctx)
	tokA, tokB := actorUserToken(t, a), actorUserToken(t, b)

	// 同一个人：照常
	if r := e.do(actorReq{userCookie: tokA, actor: actorOf("user", a)}); r.status != 200 || r.seenUser != a {
		t.Fatalf("同一个人应照常: %+v", r)
	}
	if r := e.do(actorReq{method: "PUT", path: "/api/v1/tenant", userCookie: tokA, actor: actorOf("user", a)}); r.status != 200 || r.seenUser != a {
		t.Fatalf("同一个人的写请求应照常: %+v", r)
	}

	// 换了人：标签页以为自己是甲，Cookie 已经是乙
	for _, q := range []actorReq{
		{method: "PUT", path: "/api/v1/tenant"},
		{method: "GET", path: "/api/v1/user/me"},
		{method: "GET", path: "/api/v1/orders"}, // 登不登录都能进的那一类路由也一样
	} {
		q.userCookie, q.actor = tokB, actorOf("user", a)
		r := e.do(q)
		if r.status != 409 || r.code != code.ActorMismatch || r.seenUser != 0 || r.mismatch != "1" {
			t.Fatalf("%s %s 换了人应被拒且不执行: %+v", q.method, q.path, r)
		}
		if !strings.Contains(r.message, "另一个账号") {
			t.Fatalf("被拒要说清原因: %q", r.message)
		}
	}
	if r := e.do(actorReq{userCookie: tokB, actor: actorOf("user", a), lang: "en"}); !strings.Contains(r.message, "different account") {
		t.Fatalf("英文界面要回英文: %q", r.message)
	}

	// 没带头：照旧，按 Cookie 里的人执行（升级前开着的页面、开放接口、小程序）
	if r := e.do(actorReq{userCookie: tokB}); r.status != 200 || r.seenUser != b {
		t.Fatalf("没带头应照旧: %+v", r)
	}
	if r := e.do(actorReq{method: "PUT", path: "/api/v1/tenant", userCookie: tokB}); r.status != 200 || r.seenUser != b {
		t.Fatalf("没带头的写请求应照旧: %+v", r)
	}
}

// 退出再登录不误伤：同一个人换了一张新令牌照常；退出以后（Cookie 没了、令牌作废了）还是原来的「登录过期」，不是「换了人」。
func TestActorGuard_LogoutThenLoginAgain(t *testing.T) {
	e := newActorEnv(t)
	ctx := context.Background()
	a := newRefreshTestUser(t, ctx)
	old := actorUserToken(t, a)

	// 退出：这个请求页面不带头（前端的约定）；真的把令牌作废
	if r := e.do(actorReq{method: "POST", path: "/api/v1/auth/logout", userCookie: old}); r.status != 200 {
		t.Fatalf("退出应成功: %+v", r)
	}
	// 别的标签页还以为自己是甲：浏览器里已经没有 Cookie → 照旧是 401 登录过期
	if r := e.do(actorReq{actor: actorOf("user", a)}); r.status != 401 || r.code == code.ActorMismatch {
		t.Fatalf("退出后没有 Cookie 应是登录过期: %+v", r)
	}
	// Cookie 还留着那张已作废的令牌（退出的回包没到浏览器）→ 也是 401，不是 409
	if r := e.do(actorReq{userCookie: old, actor: actorOf("user", a)}); r.status != 401 || r.code == code.ActorMismatch {
		t.Fatalf("作废的令牌应是登录过期: %+v", r)
	}
	// 同一个人重新登录：新令牌，别的标签页带着原来的身份照常能用
	again := actorUserToken(t, a)
	if again == old {
		t.Fatal("重新登录应是一张新令牌")
	}
	if r := e.do(actorReq{userCookie: again, actor: actorOf("user", a)}); r.status != 200 || r.seenUser != a {
		t.Fatalf("同一个人重新登录后应照常: %+v", r)
	}
	if r := e.do(actorReq{method: "PUT", path: "/api/v1/tenant", userCookie: again, actor: actorOf("user", a)}); r.status != 200 || r.seenUser != a {
		t.Fatalf("同一个人重新登录后写请求应照常: %+v", r)
	}
	// 退出的请求万一带着旧身份、Cookie 又已经是别人：被拒，不会把别人退出去
	b := newRefreshTestUser(t, ctx)
	tokB := actorUserToken(t, b)
	if r := e.do(actorReq{method: "POST", path: "/api/v1/auth/logout", userCookie: tokB, actor: actorOf("user", a)}); r.status != 409 {
		t.Fatalf("带着旧身份的退出应被拒: %+v", r)
	}
	if r := e.do(actorReq{userCookie: tokB, actor: actorOf("user", b)}); r.status != 200 || r.seenUser != b {
		t.Fatalf("乙不应被退出: %+v", r)
	}
}

// 拿不准的一律不拦：Cookie 过期 / 验不过、头的写法不认得、身份来自 Authorization 头。
func TestActorGuard_PassWhenUnsure(t *testing.T) {
	e := newActorEnv(t)
	ctx := context.Background()
	a, b := newRefreshTestUser(t, ctx), newRefreshTestUser(t, ctx)
	tokA, tokB := actorUserToken(t, a), actorUserToken(t, b)

	// 乙的令牌已过期：照旧是 401（页面走登录过期），不是 409
	expired := signRefreshTestToken(t, b, NewJTI(), time.Now().Add(-2*time.Hour), time.Now().Add(-time.Minute))
	if r := e.do(actorReq{userCookie: expired, actor: actorOf("user", a)}); r.status != 401 || r.code == code.ActorMismatch {
		t.Fatalf("过期的 Cookie 应照旧 401: %+v", r)
	}
	// 别的密钥签的令牌（验不过）：同上
	forged, _ := gojwt.NewWithClaims(gojwt.SigningMethodHS256, gojwt.MapClaims{
		IdentityKeyUserID: float64(b), IdentityKeyTokenType: TokenTypeUser, "exp": time.Now().Add(time.Hour).Unix(),
	}).SignedString([]byte("not-the-real-secret"))
	if r := e.do(actorReq{userCookie: forged, actor: actorOf("user", a)}); r.status != 401 || r.code == code.ActorMismatch {
		t.Fatalf("验不过的 Cookie 应照旧 401: %+v", r)
	}
	// 头的写法不认得：当没带
	for _, bad := range []string{"user:", "user:abc", "user:0", "user:-3", "guest:7", "7", ":7", "tenant:" + fmt.Sprint(a)} {
		if r := e.do(actorReq{userCookie: tokB, actor: bad}); r.status != 200 || r.seenUser != b {
			t.Fatalf("头 %q 不认得应照旧放行: %+v", bad, r)
		}
	}
	// 带了 Authorization 头：身份不来自 Cookie，不比
	if r := e.do(actorReq{userCookie: tokB, actor: actorOf("user", a), authorization: "Bearer " + tokA}); r.status != 200 || r.seenUser != a {
		t.Fatalf("Authorization 头优先，不该被拦: %+v", r)
	}
	// 头两边有空格、大小写不同的头名：照常认
	if r := e.do(actorReq{userCookie: tokB, actor: "  user: " + fmt.Sprint(a) + " "}); r.status != 409 {
		t.Fatalf("带空格的头也应比对: %+v", r)
	}
}

// 管理员和客户是两个 Cookie：头里写哪一种只比哪一种。
func TestActorGuard_AdminAndUserSideBySide(t *testing.T) {
	e := newActorEnv(t)
	ctx := context.Background()
	a, b := newRefreshTestUser(t, ctx), newRefreshTestUser(t, ctx)
	tokA, tokB := actorUserToken(t, a), actorUserToken(t, b)
	x, tokX := actorAdmin(t, ctx)
	y, tokY := actorAdmin(t, ctx)
	const ping = "/api/v1/admin/ping"

	// 后台标签页：同一个管理员照常
	if r := e.do(actorReq{path: ping, adminCookie: tokX, actor: actorOf("admin", x)}); r.status != 200 {
		t.Fatalf("同一个管理员应照常: %+v", r)
	}
	// 换了管理员：读、写都拒
	for _, m := range []string{"GET", "POST"} {
		if r := e.do(actorReq{method: m, path: ping, adminCookie: tokY, actor: actorOf("admin", x)}); r.status != 409 || r.code != code.ActorMismatch {
			t.Fatalf("%s 换了管理员应被拒: %+v", m, r)
		}
	}
	// 没带头：照旧
	if r := e.do(actorReq{method: "POST", path: ping, adminCookie: tokY}); r.status != 200 {
		t.Fatalf("没带头应照旧: %+v", r)
	}
	// 管理员代登录了另一个客户（客户 Cookie 从甲换成乙）：后台标签页不受影响，先开的客户标签页被拒
	if r := e.do(actorReq{path: ping, adminCookie: tokX, userCookie: tokB, actor: actorOf("admin", x)}); r.status != 200 {
		t.Fatalf("客户 Cookie 换人不该影响后台标签页: %+v", r)
	}
	if r := e.do(actorReq{adminCookie: tokX, userCookie: tokB, actor: actorOf("user", a)}); r.status != 409 {
		t.Fatalf("先开的客户标签页应被拒: %+v", r)
	}
	if r := e.do(actorReq{adminCookie: tokX, userCookie: tokB, actor: actorOf("user", b)}); r.status != 200 || r.seenUser != b {
		t.Fatalf("新客户的标签页应照常: %+v", r)
	}
	// 编号碰巧一样也不串：客户标签页拿客户编号去比的只是客户 Cookie
	if r := e.do(actorReq{adminCookie: tokY, userCookie: tokA, actor: actorOf("user", a)}); r.status != 200 || r.seenUser != a {
		t.Fatalf("管理员 Cookie 换人不该影响客户标签页: %+v", r)
	}
	// 只登着管理员、没有客户 Cookie，标签页自称客户：这里不拦，后面的鉴权按没登录处理
	if r := e.do(actorReq{adminCookie: tokX, actor: actorOf("user", a)}); r.status != 401 || r.code == code.ActorMismatch {
		t.Fatalf("没有客户 Cookie 应是登录过期: %+v", r)
	}
	_ = y
}
