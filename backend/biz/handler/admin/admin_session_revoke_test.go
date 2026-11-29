package admin

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	i18nutil "Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/password"

	"github.com/bytedance/sonic"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"golang.org/x/text/language"
)

// 冒烟 6.2-2：
//   - 禁用管理员后，他手上的旧令牌调 /admin/info 仍然 200；
//   - 重置密码后同一秒内用新密码登录，新令牌第一次请求就 401。
//
// 用真实的登录 / 改管理员 / 删管理员 handler 和管理员 JWT 中间件，在克隆库上走一遍。
func TestAdminDisableRevokesSessions(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatalf("init admin jwt: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool

	// 调用方：库里的超管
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

	// 被管的人：用完即删的普通管理员（没有角色，/admin/info 免权限）
	const pwd1, pwd2 = "Sess#Revoke9a", "Sess#Revoke9b"
	hash, _ := password.HashPassword(pwd1)
	username := fmt.Sprintf("sess_revoke_%d", time.Now().UnixNano())
	var targetID int64
	if err := pool.QueryRow(ctx, `INSERT INTO admins (username, password, status, tenant_id) VALUES ($1, $2, 1, 0) RETURNING id`,
		username, hash).Scan(&targetID); err != nil {
		t.Fatalf("seed admin: %v", err)
	}
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM login_records WHERE admin_id = $1`, targetID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM admins WHERE id = $1`, targetID)
	})

	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath: root, AcceptLanguage: []language.Tag{language.Chinese}, DefaultLanguage: language.Chinese,
		FormatBundleFile: "json", UnmarshalFunc: sonic.Unmarshal, Loader: hertzI18n.LoaderFunc(loader),
	})))
	r.POST("/api/v1/admin/login", AdminLogin)
	g := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	g.GET("/info", GetAdminInfo)
	g.PUT("/admins/:id", UpdateAdmin)
	g.DELETE("/admins/:id", DeleteAdmin)

	type result struct {
		status int
		body   map[string]any
	}
	do := func(method, path, token, body string) result {
		hdr := []ut.Header{{Key: "Content-Type", Value: "application/json"}}
		if token != "" {
			hdr = append(hdr, ut.Header{Key: "Authorization", Value: "Bearer " + token})
		}
		var b *ut.Body
		if body != "" {
			b = &ut.Body{Body: strings.NewReader(body), Len: len(body)}
		}
		resp := ut.PerformRequest(r, method, path, b, hdr...).Result()
		out := result{status: resp.StatusCode()}
		_ = sonic.Unmarshal(resp.Body(), &out.body)
		return out
	}
	info := func(token string) result { return do("GET", "/api/v1/admin/info", token, "") }
	login := func(pwd string) (string, result) {
		res := do("POST", "/api/v1/admin/login", "", fmt.Sprintf(`{"username":%q,"password":%q}`, username, pwd))
		data, _ := res.body["data"].(map[string]any)
		tok, _ := data["token"].(string)
		return tok, res
	}
	update := func(body string) {
		t.Helper()
		res := do("PUT", "/api/v1/admin/admins/"+strconv.FormatInt(targetID, 10), superTok, body)
		if res.status != 200 || res.body["success"] != true {
			t.Fatalf("改管理员 %s 失败: %d %v", body, res.status, res.body)
		}
	}
	must401 := func(name, token string) {
		t.Helper()
		res := info(token)
		if res.status != 401 {
			t.Fatalf("%s: want 401, got %d %v", name, res.status, res.body)
		}
		if res.body["message"] != "登录已过期，请重新登录" {
			t.Fatalf("%s: 文案不对: %v", name, res.body)
		}
	}
	must200 := func(name, token string) {
		t.Helper()
		if res := info(token); res.status != 200 || res.body["success"] != true {
			t.Fatalf("%s: want 200, got %d %v", name, res.status, res.body)
		}
	}

	tokA, res := login(pwd1)
	if tokA == "" {
		t.Skipf("skip: 登录没拿到令牌（可能开了管理员登录验证码）: %v", res.body)
	}
	must200("禁用前", tokA)

	t.Run("禁用后旧令牌立刻401", func(t *testing.T) {
		update(`{"status":0}`)
		must401("禁用后", tokA)
		if tok, _ := login(pwd1); tok != "" {
			t.Fatal("禁用期间不该能登录")
		}
	})

	var tokB string
	t.Run("重新启用后可以重新登录", func(t *testing.T) {
		update(`{"status":1}`)
		tokB, res = login(pwd1)
		if tokB == "" {
			t.Fatalf("重新启用后登录失败: %v", res.body)
		}
		must200("重新登录", tokB)
		must401("禁用前签发的旧令牌", tokA)
	})

	t.Run("改密后同一秒内重新登录正常", func(t *testing.T) {
		sameSecond := 0
		pwds := []string{pwd2, pwd1, pwd2}
		for i, p := range pwds {
			update(fmt.Sprintf(`{"password":%q}`, p))
			resetAt := time.Now().Unix()
			tok, res := login(p)
			if tok == "" {
				t.Fatalf("第 %d 次改密后登录失败: %v", i+1, res.body)
			}
			if time.Now().Unix() == resetAt {
				sameSecond++
			}
			must200(fmt.Sprintf("第 %d 次改密后立刻登录", i+1), tok)
			must401("改密前签发的令牌", tokB)
			tokB = tok
		}
		t.Logf("%d 次里有 %d 次改密与重新登录落在同一秒", len(pwds), sameSecond)
	})

	t.Run("删除后旧令牌立刻401", func(t *testing.T) {
		res := do("DELETE", "/api/v1/admin/admins/"+strconv.FormatInt(targetID, 10), superTok, "")
		if res.body["success"] != true {
			t.Fatalf("删除失败: %v", res.body)
		}
		must401("删除后", tokB)
	})

	must200("超管自己不受影响", superTok)
}
