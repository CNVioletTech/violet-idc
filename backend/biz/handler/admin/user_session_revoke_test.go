package admin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/handler/user"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	i18nutil "Printf/backend_template/pkg/i18n"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"golang.org/x/text/language"
)

// 客户侧：后台把客户禁用 / 锁定 / 删除 / 代客改密后，客户手上的旧令牌立刻失效；
// 解禁后重新登录可用；后台「强制下线」行为不变。
func TestUserDisableRevokesSessions(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatalf("init admin jwt: %v", err)
	}
	if err := middleware.InitJWTMiddleware(); err != nil {
		t.Fatalf("init jwt: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool

	var super entity.Admin
	if err := pool.QueryRow(ctx, `SELECT a.id, a.username, COALESCE(a.role_id, 0) FROM admins a
		JOIN roles r ON r.id = a.role_id WHERE r.code = 'super_admin' AND a.status = 1 ORDER BY a.id LIMIT 1`).
		Scan(&super.Id, &super.Username, &super.RoleId); err != nil {
		t.Skipf("skip: 库里没有可用的超管: %v", err)
	}
	superTok, _, err := middleware.GenerateAdminToken(&super)
	if err != nil {
		t.Fatalf("gen super token: %v", err)
	}

	var userID int64
	if err := pool.QueryRow(ctx, `INSERT INTO users (username, password, status) VALUES ($1, 'x', 1) RETURNING id`,
		fmt.Sprintf("user_revoke_%d", time.Now().UnixNano())).Scan(&userID); err != nil {
		t.Fatalf("seed user: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM users WHERE id = $1`, userID) })
	uid := strconv.FormatInt(userID, 10)

	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath: root, AcceptLanguage: []language.Tag{language.Chinese}, DefaultLanguage: language.Chinese,
		FormatBundleFile: "json", UnmarshalFunc: sonic.Unmarshal, Loader: hertzI18n.LoaderFunc(loader),
	})))
	a := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	a.PUT("/users/:id", user.UpdateUser)
	a.DELETE("/users/:id", user.DeleteUser)
	a.POST("/users/:user_id/reset-password", AdminResetUserPassword)
	a.POST("/online/force-logout", ForceLogout)
	r.GET("/api/v1/user/me", middleware.JWTAuth(), func(ctx context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]any{"code": 0})
	})

	newTok := func() string {
		tok, _, err := middleware.AuthMiddleware.TokenGenerator(&entity.User{Id: userID, Username: "user_revoke"})
		if err != nil {
			t.Fatalf("gen user token: %v", err)
		}
		return tok
	}
	me := func(tok string) int {
		return ut.PerformRequest(r, "GET", "/api/v1/user/me", nil,
			ut.Header{Key: "Authorization", Value: "Bearer " + tok}).Code
	}
	admin := func(method, path, body string) {
		t.Helper()
		w := ut.PerformRequest(r, method, path, &ut.Body{Body: strings.NewReader(body), Len: len(body)},
			ut.Header{Key: "Content-Type", Value: "application/json"},
			ut.Header{Key: "Authorization", Value: "Bearer " + superTok})
		var res map[string]any
		_ = sonic.Unmarshal(w.Body.Bytes(), &res)
		if w.Code != 200 || res["success"] != true {
			t.Fatalf("%s %s %s: %d %s", method, path, body, w.Code, w.Body.String())
		}
	}
	expect := func(name, tok string, want int) {
		t.Helper()
		if got := me(tok); got != want {
			t.Fatalf("%s: want %d, got %d", name, want, got)
		}
	}

	tok1 := newTok()
	expect("正常", tok1, 200)

	admin("PUT", "/api/v1/admin/users/"+uid, `{"status":3}`)
	expect("禁用后旧令牌", tok1, 401)
	admin("PUT", "/api/v1/admin/users/"+uid, `{"status":1}`)
	expect("解禁后，禁用前的旧令牌仍作废", tok1, 401)
	tok2 := newTok()
	expect("解禁后重新登录", tok2, 200)

	admin("PUT", "/api/v1/admin/users/"+uid, `{"status":4}`)
	expect("锁定后旧令牌", tok2, 401)
	admin("PUT", "/api/v1/admin/users/"+uid, `{"status":1}`)
	tok3 := newTok()
	expect("解锁后重新登录", tok3, 200)

	admin("PUT", "/api/v1/admin/users/"+uid, `{"password":"Cust#Reset9a"}`)
	tok4 := newTok()

	expect("代客改密（改用户接口）后旧令牌", tok3, 401)
	expect("代客改密后同一秒内重新登录", tok4, 200)

	admin("POST", "/api/v1/admin/users/"+uid+"/reset-password", `{"newPassword":"Cust#Reset9b"}`)
	tok5 := newTok()
	expect("代客重置密码后旧令牌", tok4, 401)
	expect("代客重置密码后重新登录", tok5, 200)

	admin("POST", "/api/v1/admin/online/force-logout", fmt.Sprintf(`{"user_id":%d}`, userID))
	tok6 := newTok()
	expect("强制下线后旧令牌", tok5, 401)
	expect("强制下线后重新登录", tok6, 200)

	admin("DELETE", "/api/v1/admin/users/"+uid, `{}`)
	expect("删除后旧令牌", tok6, 401)
}
