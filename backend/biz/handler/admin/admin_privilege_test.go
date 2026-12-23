package admin

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/handler/admin_role"
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	i18nutil "Printf/backend_template/pkg/i18n"
	"Printf/backend_template/pkg/password"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	hzconfig "github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
	hertzI18n "github.com/hertz-contrib/i18n"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"golang.org/x/text/language"
)

// 后台「谁是超管、谁能管谁」的整条链路：真实的管理员 JWT 中间件 + 管理员 / 角色接口，直连库。
// 自己造的角色和管理员用完即删，不动库里原有的。

type privEnv struct {
	t       *testing.T
	ctx     context.Context
	r       *route.Engine
	seq     int
	superID int64 // 测试自己造的 super_admin 角色
}

func newPrivEnv(t *testing.T) *privEnv {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatalf("init admin jwt: %v", err)
	}
	e := &privEnv{t: t, ctx: context.Background()}
	pool := globals.DB.Pool
	// 自己造一个编码为 super_admin 的角色来用，不碰库里原有的那个
	if err := pool.QueryRow(e.ctx, `INSERT INTO roles (code, name, deleted, tenant_id) VALUES ('super_admin', '权限测试超管', false, 0) RETURNING id`).Scan(&e.superID); err != nil {
		t.Fatalf("seed super role: %v", err)
	}
	t.Cleanup(func() {
		middleware.InvalidateCachedAuthorities(e.superID)
		_, _ = pool.Exec(context.Background(), `DELETE FROM roles WHERE id = $1`, e.superID)
	})

	r := route.NewEngine(hzconfig.NewOptions(nil))
	root, loader := i18nutil.BundleSource()
	r.Use(hertzI18n.Localize(hertzI18n.WithBundle(&hertzI18n.BundleCfg{
		RootPath: root, AcceptLanguage: []language.Tag{language.Chinese}, DefaultLanguage: language.Chinese,
		FormatBundleFile: "json", UnmarshalFunc: sonic.Unmarshal, Loader: hertzI18n.LoaderFunc(loader),
	})))
	ok := func(ctx context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]any{"code": 0, "success": true})
	}
	g := r.Group("/api/v1/admin", middleware.AdminJWTAuth())
	g.GET("/users", ok) // 探针：要 admin:users:get
	g.GET("/tickets", ok)
	g.POST("/admins", CreateAdmin)
	g.PUT("/admins/:id", UpdateAdmin)
	g.DELETE("/admins/:id", DeleteAdmin)
	g.POST("/role", admin_role.CreateRole)
	g.PUT("/role/:roleId", admin_role.UpdateRole)
	g.DELETE("/role/:roleId", admin_role.DeleteRole)
	g.PUT("/role/:roleId/menus", admin_role.UpdateRoleMenus)
	e.r = r
	return e
}

func (e *privEnv) name(prefix string) string {
	e.seq++
	return fmt.Sprintf("%s%d_%d", prefix, time.Now().UnixNano()%1_000_000_000, e.seq)
}

// role 造一个普通角色，快照里只有给定的权限点。
func (e *privEnv) role(authorities ...string) int64 {
	e.t.Helper()
	menu := make([]map[string]any, 0, len(authorities))
	for i, a := range authorities {
		menu = append(menu, map[string]any{"menuId": 910000 + i, "title": a, "authority": a, "menuType": 1, "checked": true})
	}
	raw, _ := sonic.MarshalString(menu)
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO roles (code, name, deleted, tenant_id, menu)
		VALUES ($1, '权限测试角色', false, 0, $2::jsonb) RETURNING id`, e.name("pr"), raw).Scan(&id); err != nil {
		e.t.Fatalf("seed role: %v", err)
	}
	e.t.Cleanup(func() {
		middleware.InvalidateCachedAuthorities(id)
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM roles WHERE id = $1`, id)
	})
	return id
}

type privAdmin struct {
	id   int64
	name string
	role int64
	tok  string
}

// admin 造一个启用的管理员并签好令牌。roleID=0 表示没分配角色。
func (e *privEnv) admin(roleID int64) *privAdmin {
	e.t.Helper()
	a := &privAdmin{name: e.name("pa"), role: roleID}
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO admins (username, password, status, deleted, tenant_id, role_id)
		VALUES ($1, 'x', 1, false, 0, NULLIF($2::bigint, 0)) RETURNING id`, a.name, roleID).Scan(&a.id); err != nil {
		e.t.Fatalf("seed admin: %v", err)
	}
	e.t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM admins WHERE id = $1`, a.id)
	})
	tok, _, err := middleware.GenerateAdminToken(&entity.Admin{Id: a.id, Username: a.name, RoleId: zeronull.Int8(roleID)})
	if err != nil {
		e.t.Fatalf("gen token: %v", err)
	}
	a.tok = tok
	return a
}

type privResp struct {
	status  int
	success bool
	raw     string
}

func (r privResp) String() string { return fmt.Sprintf("HTTP %d %s", r.status, r.raw) }

func (e *privEnv) do(a *privAdmin, method, path string, body any) privResp {
	e.t.Helper()
	hdr := []ut.Header{{Key: "Content-Type", Value: "application/json"}, {Key: "Authorization", Value: "Bearer " + a.tok}}
	var b *ut.Body
	if body != nil {
		s, _ := sonic.MarshalString(body)
		b = &ut.Body{Body: strings.NewReader(s), Len: len(s)}
	}
	resp := ut.PerformRequest(e.r, method, "/api/v1/admin"+path, b, hdr...).Result()
	out := privResp{status: resp.StatusCode(), raw: string(resp.Body())}
	var m struct {
		Success bool `json:"success"`
	}
	_ = sonic.Unmarshal(resp.Body(), &m)
	out.success = m.Success
	return out
}

func (e *privEnv) one(sql string, args ...any) int64 {
	e.t.Helper()
	var n int64
	if err := globals.DB.Pool.QueryRow(e.ctx, sql, args...).Scan(&n); err != nil {
		e.t.Fatalf("query: %v", err)
	}
	return n
}

func (e *privEnv) dropAdminsNamed(names ...string) {
	e.t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM admins WHERE username = ANY($1)`, names)
	})
}

// menuID 库里某个权限点的菜单行；没有就补一行。
func (e *privEnv) menuID(authority string) int64 {
	e.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT id FROM menus WHERE authority = $1 AND deleted = false`, authority).Scan(&id); err == nil {
		return id
	}
	if err := globals.DB.Pool.QueryRow(e.ctx, `INSERT INTO menus (parent_id, title, path, authority, menu_type, sort_number, hide, deleted, tenant_id)
		VALUES (0, $1, '', $1, 1, 0, false, false, 0) RETURNING id`, authority).Scan(&id); err != nil {
		e.t.Fatalf("seed menu: %v", err)
	}
	e.t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM menus WHERE id = $1`, id) })
	return id
}

const privProbe = "/users?page=1&limit=1"

// authz-01：超管只认角色编码 super_admin。配置里的角色编号指到谁，都不能让谁变成超管。
func TestSuperAdminOnlyByRoleCode(t *testing.T) {
	e := newPrivEnv(t)
	prev := globals.Cfg.Security.LegacySuperAdminRoleID
	t.Cleanup(func() { globals.Cfg.Security.LegacySuperAdminRoleID = prev })

	empty := e.role()                      // 一个权限都没勾
	mgr := e.role("admin:admins::put")     // 只有「管理员-修改」
	tickets := e.role("admin:tickets:get") // 对照：普通角色
	super, noRole := e.admin(e.superID), e.admin(0)

	for _, tc := range []struct {
		name   string
		number int64
	}{
		{"编号指向没勾权限的角色", empty},
		{"编号是零", 0},
		{"编号是负数", -1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			globals.Cfg.Security.LegacySuperAdminRoleID = tc.number
			if r := e.do(super, "GET", privProbe, nil); r.status != 200 {
				t.Errorf("真超管应照常能用: %s", r)
			}
			if r := e.do(e.admin(empty), "GET", privProbe, nil); r.status != 403 {
				t.Errorf("没勾权限的角色应 403: %s", r)
			}
			if r := e.do(noRole, "GET", privProbe, nil); r.status != 403 {
				t.Errorf("没分配角色的管理员应 403: %s", r)
			}
			a := e.admin(tickets)
			if r := e.do(a, "GET", "/tickets", nil); r.status != 200 {
				t.Errorf("普通角色勾过的权限应照常能用: %s", r)
			}
			if r := e.do(a, "GET", privProbe, nil); r.status != 403 {
				t.Errorf("普通角色没勾的权限应 403: %s", r)
			}
		})
	}

	t.Run("业务层的几处判断同一口径", func(t *testing.T) {
		globals.Cfg.Security.LegacySuperAdminRoleID = mgr
		if middleware.IsSuperAdminRoleID(e.ctx, mgr) || middleware.RoleHasAuthority(e.ctx, mgr, "admin:users:get") {
			t.Error("编号指向的普通角色被业务层当成超管")
		}
		if !middleware.IsSuperAdminRoleID(e.ctx, e.superID) || !middleware.RoleHasAuthority(e.ctx, e.superID, "admin:users:get") {
			t.Error("super_admin 角色应当是超管")
		}
		if middleware.IsSuperAdminRoleID(e.ctx, 0) {
			t.Error("没分配角色不该是超管")
		}
		c := app.NewContext(1)
		c.Set(middleware.IdentityKeyAdminID, &middleware.AdminIdentity{AdminID: super.id, RoleID: mgr})
		if middleware.AdminCan(e.ctx, c, "admin:users:get") {
			t.Error("AdminCan 把编号指向的普通角色当成超管")
		}
		// 改超管账号：编号指向的角色有「管理员-修改」也不行
		if r := e.do(e.admin(mgr), "PUT", fmt.Sprintf("/admins/%d", super.id), map[string]any{"nickname": "x"}); r.success {
			t.Errorf("普通角色改了超管账号: %s", r)
		}
	})
}

// authz-03：只有「管理员 / 角色管理」权限的账号，不能给自己或别人弄出超出自己的权限。
func TestAdminManagementCannotEscalate(t *testing.T) {
	e := newPrivEnv(t)
	all := []string{
		"admin:admins:post", "admin:admins::put", "admin:admins::delete",
		"admin:role:post", "admin:role::put", "admin:role::delete", "admin:role::menus:put",
	}
	mgrRole := e.role(all...)
	bigRole := e.role("admin:users:get", "admin:tickets:get") // 有经办人没有的权限
	smallRole := e.role("admin:admins:post")                  // 是经办人权限的一部分
	emptyRole := e.role()
	mgr := e.admin(mgrRole)
	superAdmin := e.admin(e.superID)
	big := e.admin(bigRole)

	refused := func(t *testing.T, r privResp) {
		t.Helper()
		if r.status != 200 || r.success {
			t.Errorf("应当被拒绝: %s", r)
		}
	}
	allowed := func(t *testing.T, r privResp) {
		t.Helper()
		if r.status != 200 || !r.success {
			t.Errorf("应当成功: %s", r)
		}
	}
	roleOf := func(id int64) int64 { return e.one(`SELECT COALESCE(role_id, 0) FROM admins WHERE id = $1`, id) }
	const pw = "Str0ng#Pass-91"

	t.Run("新建管理员", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			role int64
			ok   bool
		}{
			{"挂超管角色", e.superID, false},
			{"挂权限比自己多的角色", bigRole, false},
			{"挂权限不超过自己的角色", smallRole, true},
			{"挂空角色", emptyRole, true},
		} {
			t.Run(tc.name, func(t *testing.T) {
				n := e.name("new")
				e.dropAdminsNamed(n)
				r := e.do(mgr, "POST", "/admins", map[string]any{"username": n, "password": pw, "roleId": tc.role, "status": 1})
				got := e.one(`SELECT count(*) FROM admins WHERE username = $1`, n)
				if tc.ok {
					allowed(t, r)
				} else {
					refused(t, r)
				}
				if (got == 1) != tc.ok {
					t.Errorf("库里建出 %d 个，应 ok=%v", got, tc.ok)
				}
			})
		}
		t.Run("超管照常能建超管", func(t *testing.T) {
			n := e.name("new")
			e.dropAdminsNamed(n)
			allowed(t, e.do(superAdmin, "POST", "/admins", map[string]any{"username": n, "password": pw, "roleId": e.superID, "status": 1}))
		})
	})

	t.Run("修改管理员", func(t *testing.T) {
		victim := e.admin(e.superID)
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/admins/%d", victim.id), map[string]any{"password": pw}))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/admins/%d", big.id), map[string]any{"password": pw}))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/admins/%d", big.id), map[string]any{"status": 0}))
		if n := e.one(`SELECT count(*) FROM admins WHERE id = ANY($1) AND password = 'x' AND status = 1`, []int64{victim.id, big.id}); n != 2 {
			t.Errorf("比自己权限大的账号被改动了，没动的只剩 %d 个", n)
		}
		pal := e.admin(smallRole)
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/admins/%d", pal.id), map[string]any{"roleId": e.superID}))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/admins/%d", pal.id), map[string]any{"roleId": bigRole}))
		if got := roleOf(pal.id); got != smallRole {
			t.Errorf("角色被换成了 %d", got)
		}
		// 对照：权限不超过自己的，照常能改资料、换角色、重置密码、启停
		allowed(t, e.do(mgr, "PUT", fmt.Sprintf("/admins/%d", pal.id), map[string]any{"nickname": "小李", "roleId": emptyRole, "password": pw, "status": 0}))
		var nick, hash string
		var status int16
		if err := globals.DB.Pool.QueryRow(e.ctx, `SELECT COALESCE(nickname, ''), password, status FROM admins WHERE id = $1`, pal.id).Scan(&nick, &hash, &status); err != nil {
			t.Fatal(err)
		}
		if nick != "小李" || !password.CheckPassword(pw, hash) || status != 0 || roleOf(pal.id) != emptyRole {
			t.Errorf("正常修改没生效: nick=%s status=%d role=%d", nick, status, roleOf(pal.id))
		}
		allowed(t, e.do(superAdmin, "PUT", fmt.Sprintf("/admins/%d", big.id), map[string]any{"nickname": "超管改的"}))
	})

	t.Run("删除管理员", func(t *testing.T) {
		victim, bigOne, pal := e.admin(e.superID), e.admin(bigRole), e.admin(smallRole)
		refused(t, e.do(mgr, "DELETE", fmt.Sprintf("/admins/%d", victim.id), nil))
		refused(t, e.do(mgr, "DELETE", fmt.Sprintf("/admins/%d", bigOne.id), nil))
		allowed(t, e.do(mgr, "DELETE", fmt.Sprintf("/admins/%d", pal.id), nil))
		if n := e.one(`SELECT count(*) FROM admins WHERE id = ANY($1)`, []int64{victim.id, bigOne.id}); n != 2 {
			t.Errorf("删掉了不该删的，还剩 %d 个", n)
		}
		allowed(t, e.do(superAdmin, "DELETE", fmt.Sprintf("/admins/%d", victim.id), nil))
	})

	t.Run("超管编码是保留的", func(t *testing.T) {
		fake := e.name("仿冒")
		t.Cleanup(func() { _, _ = globals.DB.Pool.Exec(context.Background(), `DELETE FROM roles WHERE name = $1`, fake) })
		target := e.role()
		for name, who := range map[string]*privAdmin{"普通角色": mgr, "超管": superAdmin} {
			for _, codeStr := range []string{"super_admin", " Super_Admin "} {
				refused(t, e.do(who, "POST", "/role", map[string]any{"roleCode": codeStr, "roleName": fake}))
				refused(t, e.do(who, "PUT", fmt.Sprintf("/role/%d", target), map[string]any{"roleCode": codeStr}))
			}
			refused(t, e.do(who, "PUT", fmt.Sprintf("/role/%d", e.superID), map[string]any{"roleCode": "boss"}))
			refused(t, e.do(who, "DELETE", fmt.Sprintf("/role/%d", e.superID), nil))
			if n := e.one(`SELECT count(*) FROM roles WHERE id = $1 AND code = 'super_admin' AND deleted = false`, e.superID); n != 1 {
				t.Errorf("%s 把 super_admin 角色改掉或删掉了", name)
			}
			if n := e.one(`SELECT count(*) FROM roles WHERE name = $1 OR (id = $2 AND lower(btrim(code)) = 'super_admin')`, fake, target); n != 0 {
				t.Errorf("%s 弄出了 %d 个新的 super_admin 角色", name, n)
			}
		}
		// 对照：超管给超管角色改备注（编码原样带回来）照常能存
		allowed(t, e.do(superAdmin, "PUT", fmt.Sprintf("/role/%d", e.superID), map[string]any{"roleCode": "super_admin", "comments": "拥有全部后台权限"}))
	})

	t.Run("分配权限", func(t *testing.T) {
		usersMenu, admMenu := e.menuID("admin:users:get"), e.menuID("admin:admins:post")
		target := e.role()
		pal := e.admin(target)
		// 给别人的角色勾自己没有的权限（两个账号互相加）、改自己所在的角色、改权限比自己大的角色
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d/menus", target), map[string]any{"menuIds": []int64{usersMenu, admMenu}}))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d/menus", mgrRole), map[string]any{"menuIds": []int64{usersMenu}}))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d/menus", mgrRole), map[string]any{"menuIds": []int64{admMenu}}))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d/menus", bigRole), map[string]any{"menuIds": []int64{}}))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d/menus", e.superID), map[string]any{"menuIds": []int64{}}))
		if r := e.do(pal, "GET", privProbe, nil); r.status != 403 {
			t.Errorf("同事拿到了经办人没有的权限: %s", r)
		}
		if r := e.do(big, "GET", privProbe, nil); r.status != 200 {
			t.Errorf("权限比经办人大的角色被改动了: %s", r)
		}
		// 对照：勾自己有的权限照常能存、马上生效；超管什么都能勾
		allowed(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d/menus", target), map[string]any{"menuIds": []int64{admMenu}}))
		if !middleware.RoleHasAuthority(e.ctx, target, "admin:admins:post") {
			t.Error("勾上的权限没生效")
		}
		allowed(t, e.do(superAdmin, "PUT", fmt.Sprintf("/role/%d/menus", target), map[string]any{"menuIds": []int64{usersMenu}}))
		if r := e.do(pal, "GET", privProbe, nil); r.status != 200 {
			t.Errorf("超管勾的权限应当马上生效: %s", r)
		}
	})

	t.Run("改名和删除角色", func(t *testing.T) {
		mine, other := e.role("admin:role:post"), e.role("admin:orders:get")
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d", mgrRole), map[string]any{"roleName": "自己"}))
		refused(t, e.do(mgr, "DELETE", fmt.Sprintf("/role/%d", mgrRole), nil))
		refused(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d", other), map[string]any{"roleName": "别人的"}))
		refused(t, e.do(mgr, "DELETE", fmt.Sprintf("/role/%d", other), nil))
		allowed(t, e.do(mgr, "PUT", fmt.Sprintf("/role/%d", mine), map[string]any{"roleName": "改个名"}))
		allowed(t, e.do(mgr, "DELETE", fmt.Sprintf("/role/%d", mine), nil))
		if n := e.one(`SELECT count(*) FROM roles WHERE id = ANY($1)`, []int64{mgrRole, other, mine}); n != 2 {
			t.Errorf("角色剩 %d 个，应 2 个", n)
		}
	})
}

// authz-11：换了角色，已经签出去的令牌马上按新角色算，不用等令牌过期；人不会被踢下线。
func TestRoleChangeAppliesToIssuedToken(t *testing.T) {
	e := newPrivEnv(t)
	boss := e.admin(e.superID)
	low := e.role("admin:tickets:get")

	t.Run("超管降级", func(t *testing.T) {
		target := e.admin(e.superID)
		if r := e.do(target, "GET", privProbe, nil); r.status != 200 {
			t.Fatalf("前提不成立: %s", r)
		}
		if r := e.do(boss, "PUT", fmt.Sprintf("/admins/%d", target.id), map[string]any{"roleId": low}); !r.success {
			t.Fatalf("降级失败: %s", r)
		}
		if r := e.do(target, "GET", privProbe, nil); r.status != 403 {
			t.Errorf("降级后旧令牌应 403: %s", r)
		}
		if r := e.do(target, "GET", "/tickets", nil); r.status != 200 {
			t.Errorf("新角色勾过的权限应马上能用: %s", r)
		}
		// 拿着旧令牌也不能再动超管账号
		if r := e.do(target, "PUT", fmt.Sprintf("/admins/%d", boss.id), map[string]any{"nickname": "x"}); r.status != 403 {
			t.Errorf("降级后不该还能改管理员: %s", r)
		}
	})
	t.Run("普通角色升级", func(t *testing.T) {
		target := e.admin(low)
		if r := e.do(target, "GET", privProbe, nil); r.status != 403 {
			t.Fatalf("前提不成立: %s", r)
		}
		if r := e.do(boss, "PUT", fmt.Sprintf("/admins/%d", target.id), map[string]any{"roleId": e.superID}); !r.success {
			t.Fatalf("升级失败: %s", r)
		}
		if r := e.do(target, "GET", privProbe, nil); r.status != 200 {
			t.Errorf("升级后旧令牌应马上按新角色算: %s", r)
		}
	})
	t.Run("角色没变的不受影响", func(t *testing.T) {
		target := e.admin(low)
		if r := e.do(boss, "PUT", fmt.Sprintf("/admins/%d", target.id), map[string]any{"nickname": "改昵称"}); !r.success {
			t.Fatalf("改昵称失败: %s", r)
		}
		if r := e.do(target, "GET", "/tickets", nil); r.status != 200 {
			t.Errorf("只改昵称不该影响令牌: %s", r)
		}
	})
}
