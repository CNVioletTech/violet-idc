package admin_service

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	pkgcode "Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

func TestMain(m *testing.M) {
	// go test sets cwd to the package directory; walk up to the project root
	// so that godotenv.Load() inside globals.Init() can find .env.
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			_ = os.Chdir(dir)
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	os.Exit(m.Run())
}

func TestAdminService_ListAdmin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.ListAdminReq{}
	resp, code := s.ListAdmin(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminService_GetAdmin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.GetAdminReq{}
	resp, code := s.GetAdmin(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminService_CreateAdmin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()

	// 自造角色与唯一用户名，避免依赖预置数据（roles 外键 / username 唯一键）
	ts := time.Now().UnixNano()
	var roleId int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO roles (code, name, deleted, tenant_id) VALUES ($1, 'Seed Admin Role', false, 0) RETURNING id`,
		fmt.Sprintf("seed_ar_%d", ts%1000000000)).Scan(&roleId); err != nil {
		t.Fatalf("seed role: %v", err)
	}
	username := fmt.Sprintf("admin_%d", ts)
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM admins WHERE username = $1", username)
		_, _ = globals.DB.Pool.Exec(ctx, "DELETE FROM roles WHERE id = $1", roleId)
	}()

	nickname := "管理员"
	status := int32(1)
	email := fmt.Sprintf("admin_%d@example.com", ts)

	req := &admin.CreateAdminReq{
		Username: username,
		Password: "Dj@2026!xKq9#Lm",
		Email:    &email,
		RoleId:   &roleId,
		Nickname: &nickname,
		Status:   &status,
	}

	resp, bizCode := s.CreateAdmin(ctx, c, req)
	if bizCode != pkgcode.Success {
		t.Fatalf("CreateAdmin failed: %v", bizCode)
	}
	t.Logf("CreateAdmin success: code=%d, msg=%s", bizCode, resp.Msg)
}

func TestAdminService_UpdateAdmin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.UpdateAdminReq{}
	resp, code := s.UpdateAdmin(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminService_DeleteAdmin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.DeleteAdminReq{}
	resp, code := s.DeleteAdmin(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminService_AdminUpdateUser(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.AdminUpdateUserReq{}
	resp, code := s.AdminUpdateUser(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminService_AdminResetUserPassword(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.AdminResetUserPasswordReq{}
	resp, code := s.AdminResetUserPassword(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminService_AdminLogin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.AdminLoginReq{}
	resp, code := s.AdminLogin(ctx, c, req)
	_ = resp
	_ = code
}

func TestAdminService_GetAdminInfo(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	resp, code := s.GetAdminInfo(ctx, c)
	_ = resp
	_ = code
}

func TestAdminService_SetupTotp(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	resp, err := s.SetupTotp(ctx, c)
	_ = resp
	_ = err
}

func TestAdminService_VerifyTotp(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &admin.VerifyTotpReq{}
	resp, err := s.VerifyTotp(ctx, c, req)
	_ = resp
	_ = err
}

func TestAdminService_GenRoleMenuSnapshot(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	menuRepo := repo.NewMenuRepo()
	roleRepo := repo.NewRoleRepo()

	allMenus := menuRepo.FindAll(ctx)
	codeFilter := "super_admin"
	roleList := roleRepo.FindList(ctx, &repo.RoleFindListReq{Page: 1, Limit: 1, Code: &codeFilter})
	if roleList == nil || len(roleList.List) == 0 {
		t.Skip("super_admin role not seeded; run TestAdminService_SeedMenusAndRole first")
	}
	role := &roleList.List[0]
	role.Menu = utils.ArrCopy[entity.MenuInfo](allMenus)
	if !roleRepo.Update(ctx, role) {
		t.Fatal("update role failed")
	}

	_ = allMenus
}

// TestAdminService_SeedMenusAndRole 种子数据：插入目录、页面、API 三类菜单，
// 创建 super_admin 角色关联全部菜单，并将角色绑定到 admin 账号。
func TestAdminService_SeedMenusAndRole(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()

	type menuSeed struct {
		Type       int16
		Title      string
		Path       string
		Authority  string
		Icon       string
		Component  string
		ParentPath string // 目录菜单的 path，用于解析 parentId
		Hide       bool
		SortNumber int
	}

	// ---- 目录 (type=1)，SortNumber 为同级排序 ----
	dirSeeds := []menuSeed{
		{Type: 0, Title: "系统管理", Path: "/zmdmap", Icon: "SettingOutlined", SortNumber: 0},
		{Type: 0, Title: "内容管理", Path: "/zmdmap-content", Icon: "AppstoreOutlined", SortNumber: 1},
		{Type: 0, Title: "运营管理", Path: "/zmdmap-operate", Icon: "AuditOutlined", SortNumber: 2},
	}

	// ---- 页面 (type=2)，SortNumber 为同一父目录内排序 ----
	pageSeeds := []menuSeed{
		{Type: 0, Title: "管理员管理", Path: "/zmdmap/admin", Component: "/zmdmap/admin", ParentPath: "/zmdmap", SortNumber: 0},
		{Type: 0, Title: "角色管理", Path: "/zmdmap/role", Component: "/zmdmap/role", ParentPath: "/zmdmap", SortNumber: 1},
		{Type: 0, Title: "菜单管理", Path: "/zmdmap/menu", Component: "/zmdmap/menu", ParentPath: "/zmdmap", SortNumber: 2},
		{Type: 0, Title: "公告管理", Path: "/zmdmap/announcement", Component: "/zmdmap/announcement", ParentPath: "/zmdmap-content", SortNumber: 0},
		{Type: 0, Title: "Banner管理", Path: "/zmdmap/banner", Component: "/zmdmap/banner", ParentPath: "/zmdmap-content", SortNumber: 1},
		{Type: 0, Title: "消息管理", Path: "/zmdmap/message", Component: "/zmdmap/message", ParentPath: "/zmdmap-content", SortNumber: 2},
		{Type: 0, Title: "举报管理", Path: "/zmdmap/report", Component: "/zmdmap/report", ParentPath: "/zmdmap-operate", SortNumber: 0},
		{Type: 0, Title: "游戏角色绑定", Path: "/zmdmap/game-role", Component: "/zmdmap/game-role", ParentPath: "/zmdmap-operate", SortNumber: 1},
	}

	// ---- API 权限 (type=3) ----
	apiSeeds := []menuSeed{
		// 白名单接口（hide=true）
		{Type: 1, Title: "管理员登录", Path: "/api/v1/admin/login", Authority: "admin:login:post", Hide: true, SortNumber: 0},
		{Type: 1, Title: "获取管理员信息", Path: "/api/v1/admin/info", Authority: "admin:info:get", Hide: true, SortNumber: 1},
		{Type: 1, Title: "TOTP绑定", Path: "/api/v1/admin/totp/setup", Authority: "admin:totp:setup:post", Hide: true, SortNumber: 2},
		{Type: 1, Title: "TOTP验证", Path: "/api/v1/admin/totp/verify", Authority: "admin:totp:verify:post", Hide: true, SortNumber: 3},
		// 管理员管理
		{Type: 1, Title: "查询管理员列表", Path: "/api/v1/admin/admins", Authority: "admin:admins:get", SortNumber: 4},
		{Type: 1, Title: "创建管理员", Path: "/api/v1/admin/admins", Authority: "admin:admins:post", SortNumber: 5},
		{Type: 1, Title: "查询管理员详情", Path: "/api/v1/admin/admins/:id", Authority: "admin:admins::get", SortNumber: 6},
		{Type: 1, Title: "更新管理员", Path: "/api/v1/admin/admins/:id", Authority: "admin:admins::put", SortNumber: 7},
		{Type: 1, Title: "删除管理员", Path: "/api/v1/admin/admins/:id", Authority: "admin:admins::delete", SortNumber: 8},
		// 用户管理
		{Type: 1, Title: "修改用户信息", Path: "/api/v1/admin/users/:user_id", Authority: "admin:users::put", SortNumber: 9},
		{Type: 1, Title: "重置用户密码", Path: "/api/v1/admin/users/:user_id/reset-password", Authority: "admin:users::reset-password:post", SortNumber: 10},
		// 消息管理
		{Type: 1, Title: "查询消息列表", Path: "/api/v1/admin/messages", Authority: "admin:messages:get", SortNumber: 11},
		{Type: 1, Title: "创建消息", Path: "/api/v1/admin/messages", Authority: "admin:messages:post", SortNumber: 12},
		{Type: 1, Title: "查询消息详情", Path: "/api/v1/admin/messages/:id", Authority: "admin:messages::get", SortNumber: 13},
		{Type: 1, Title: "更新消息", Path: "/api/v1/admin/messages/:id", Authority: "admin:messages::put", SortNumber: 14},
		{Type: 1, Title: "删除消息", Path: "/api/v1/admin/messages/:id", Authority: "admin:messages::delete", SortNumber: 15},
		// Banner管理
		{Type: 1, Title: "查询Banner列表", Path: "/api/v1/admin/banners", Authority: "admin:banners:get", SortNumber: 16},
		{Type: 1, Title: "创建Banner", Path: "/api/v1/admin/banners", Authority: "admin:banners:post", SortNumber: 17},
		{Type: 1, Title: "查询Banner详情", Path: "/api/v1/admin/banners/:id", Authority: "admin:banners::get", SortNumber: 18},
		{Type: 1, Title: "更新Banner", Path: "/api/v1/admin/banners/:id", Authority: "admin:banners::put", SortNumber: 19},
		{Type: 1, Title: "删除Banner", Path: "/api/v1/admin/banners/:id", Authority: "admin:banners::delete", SortNumber: 20},
		// 公告管理
		{Type: 1, Title: "查询公告列表", Path: "/api/v1/admin/announcements", Authority: "admin:announcements:get", SortNumber: 21},
		{Type: 1, Title: "创建公告", Path: "/api/v1/admin/announcements", Authority: "admin:announcements:post", SortNumber: 22},
		{Type: 1, Title: "查询公告详情", Path: "/api/v1/admin/announcements/:id", Authority: "admin:announcements::get", SortNumber: 23},
		{Type: 1, Title: "更新公告", Path: "/api/v1/admin/announcements/:id", Authority: "admin:announcements::put", SortNumber: 24},
		{Type: 1, Title: "删除公告", Path: "/api/v1/admin/announcements/:id", Authority: "admin:announcements::delete", SortNumber: 25},
		// 角色管理
		{Type: 1, Title: "查询角色列表", Path: "/api/v1/admin/role/list", Authority: "admin:role:list:get", SortNumber: 26},
		{Type: 1, Title: "创建角色", Path: "/api/v1/admin/role", Authority: "admin:role:put", SortNumber: 27},
		{Type: 1, Title: "查询角色详情", Path: "/api/v1/admin/role/:id", Authority: "admin:role::get", SortNumber: 28},
		{Type: 1, Title: "更新角色", Path: "/api/v1/admin/role/:id", Authority: "admin:role::post", SortNumber: 29},
		{Type: 1, Title: "删除角色", Path: "/api/v1/admin/role/:id", Authority: "admin:role::delete", SortNumber: 30},
		// 菜单管理
		{Type: 1, Title: "查询菜单列表", Path: "/api/v1/admin/menus", Authority: "admin:menus:get", SortNumber: 31},
		{Type: 1, Title: "创建菜单", Path: "/api/v1/admin/menus", Authority: "admin:menus:post", SortNumber: 32},
		{Type: 1, Title: "查询菜单详情", Path: "/api/v1/admin/menus/:id", Authority: "admin:menus::get", SortNumber: 33},
		{Type: 1, Title: "更新菜单", Path: "/api/v1/admin/menus/:id", Authority: "admin:menus::put", SortNumber: 34},
		{Type: 1, Title: "删除菜单", Path: "/api/v1/admin/menus/:id", Authority: "admin:menus::delete", SortNumber: 35},
		// 举报管理
		{Type: 1, Title: "查询举报列表", Path: "/api/v1/admin/preset-share-reports", Authority: "admin:preset-share-reports:get", SortNumber: 36},
		{Type: 1, Title: "查询举报详情", Path: "/api/v1/admin/preset-share-reports/:id", Authority: "admin:preset-share-reports::get", SortNumber: 37},
		{Type: 1, Title: "处理举报", Path: "/api/v1/admin/preset-share-reports/:id/handle", Authority: "admin:preset-share-reports::handle:put", SortNumber: 38},
		// 游戏角色管理
		{Type: 1, Title: "查询游戏角色列表", Path: "/api/v1/admin/user-game-roles", Authority: "admin:user-game-roles:get", SortNumber: 39},
		{Type: 1, Title: "绑定游戏角色", Path: "/api/v1/admin/user-game-roles/bind", Authority: "admin:user-game-roles:bind:post", SortNumber: 40},
		{Type: 1, Title: "解绑游戏角色", Path: "/api/v1/admin/user-game-roles/unbind", Authority: "admin:user-game-roles:unbind:post", SortNumber: 41},
	}

	menuRepo := repo.NewMenuRepo()

	// 1) 插入目录菜单
	for _, s := range dirSeeds {
		m := &entity.Menu{
			MenuType:   s.Type,
			Title:      s.Title,
			Path:       zeronull.Text(s.Path),
			Icon:       zeronull.Text(s.Icon),
			SortNumber: s.SortNumber,
		}
		menuRepo.Create(ctx, m)
	}
	t.Logf("inserted %d directory menus", len(dirSeeds))

	// 建立 path → id 映射，用于解析页面菜单的 parentId
	allMenus := menuRepo.FindAll(ctx)
	pathToId := make(map[string]int64)
	for _, m := range allMenus {
		pathToId[string(m.Path)] = m.Id
	}

	// 2) 插入页面菜单
	for _, s := range pageSeeds {
		parentId, ok := pathToId[s.ParentPath]
		if !ok {
			t.Fatalf("parent directory not found for path %q", s.ParentPath)
		}
		m := &entity.Menu{
			MenuType:   s.Type,
			Title:      s.Title,
			Path:       zeronull.Text(s.Path),
			Component:  zeronull.Text(s.Component),
			ParentId:   parentId,
			SortNumber: s.SortNumber,
		}
		menuRepo.Create(ctx, m)
	}
	t.Logf("inserted %d page menus", len(pageSeeds))

	// 3) 插入 API 权限菜单
	for _, s := range apiSeeds {
		m := &entity.Menu{
			MenuType:   s.Type,
			Title:      s.Title,
			Path:       zeronull.Text(s.Path),
			Authority:  zeronull.Text(s.Authority),
			Hide:       s.Hide,
			SortNumber: s.SortNumber,
		}
		menuRepo.Create(ctx, m)
	}
	t.Logf("inserted %d API menus", len(apiSeeds))

	// 4) 查回所有菜单，生成完整快照 JSON
	allMenus = menuRepo.FindAll(ctx)
	totalSeeds := len(dirSeeds) + len(pageSeeds) + len(apiSeeds)
	if len(allMenus) < totalSeeds {
		t.Fatalf("expected at least %d menus, got %d", totalSeeds, len(allMenus))
	}

	snapshots := make([]middleware.RoleMenuSnapshot, 0, len(allMenus))
	for _, m := range allMenus {
		snapshots = append(snapshots, middleware.RoleMenuSnapshot{
			MenuId:     m.Id,
			Title:      m.Title,
			Path:       string(m.Path),
			Authority:  string(m.Authority),
			MenuType:   m.MenuType,
			ParentId:   m.ParentId,
			TenantId:   m.TenantId,
			SortNumber: m.SortNumber,
			Icon:       string(m.Icon),
			Hide:       boolToHideInt(m.Hide),
			Component:  string(m.Component),
			Deleted:    0,
		})
	}
	t.Logf("menu snapshot count: %d", len(snapshots))

	// 5) 创建或更新 super_admin 角色
	roleRepo := repo.NewRoleRepo()
	roleListReq := &repo.RoleFindListReq{Page: 1, Limit: 1}
	codeFilter := "super_admin"
	roleListReq.Code = &codeFilter
	roleList := roleRepo.FindList(ctx, roleListReq)

	var createdRole entity.Role
	if roleList != nil && len(roleList.List) > 0 {
		createdRole = roleList.List[0]
		createdRole.Menu = utils.ArrCopy[entity.MenuInfo](allMenus)
		if !roleRepo.Update(ctx, &createdRole) {
			t.Fatal("update super_admin role failed")
		}
		t.Logf("updated existing super_admin role ID: %d", createdRole.Id)
	} else {
		newRole := &entity.Role{
			Code:     "super_admin",
			Name:     "超级管理员",
			Comments: zeronull.Text("拥有所有管理后台权限"),
			Menu:     utils.ArrCopy[entity.MenuInfo](allMenus),
		}
		if !roleRepo.Create(ctx, newRole) {
			t.Fatal("create super_admin role failed")
		}
		roleList = roleRepo.FindList(ctx, roleListReq)
		if roleList == nil || len(roleList.List) == 0 {
			t.Fatal("super_admin role not found after creation")
		}
		createdRole = roleList.List[0]
		t.Logf("created new super_admin role ID: %d", createdRole.Id)
	}

	// 6) 将角色绑定到 admin 账号
	adminRepo := repo.NewAdminRepo()
	if adminEntity := adminRepo.FindByUsername(ctx, "admin"); adminEntity == nil {
		t.Log("admin account not found, skip role binding")
	} else {
		adminEntity.RoleId = zeronull.Int8(createdRole.Id)
		if !adminRepo.Update(ctx, adminEntity) {
			t.Fatal("update admin role_id failed")
		}
		t.Logf("admin account bound to super_admin role (role_id=%d)", createdRole.Id)
	}

	// 7) 验证 API 菜单的 PathToAuthority 与种子数据一致
	for _, s := range apiSeeds {
		method := extractMethod(s.Authority)
		computed := middleware.PathToAuthority(s.Path, method)
		if computed != s.Authority {
			t.Errorf("authority mismatch for %s %s: expected %q, got %q", method, s.Path, s.Authority, computed)
		}
	}
	t.Log("all authority strings validated")
}

func boolToHideInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func extractMethod(authority string) string {
	methods := []string{"get", "post", "put", "delete", "patch"}
	for _, m := range methods {
		if len(authority) > len(m) && authority[len(authority)-len(m):] == m &&
			authority[len(authority)-len(m)-1] == ':' {
			return m
		}
	}
	return ""
}

func splitLast(s, sep string) [2]string {
	idx := len(s) - 1
	for idx >= 0 {
		if string(s[idx]) == sep {
			return [2]string{s[:idx], s[idx+1:]}
		}
		idx--
	}
	return [2]string{s, ""}
}

// TestAdminService_VerifyAuthority 验证 PathToAuthority 对各种路径格式的转换
func TestAdminService_VerifyAuthority(t *testing.T) {
	cases := []struct {
		path, method, expected string
	}{
		{"/api/v1/admin/admins", "GET", "admin:admins:get"},
		{"/api/v1/admin/admins", "POST", "admin:admins:post"},
		{"/api/v1/admin/admins/:id", "GET", "admin:admins::get"},
		{"/api/v1/admin/admins/:id", "PUT", "admin:admins::put"},
		{"/api/v1/admin/admins/:id", "DELETE", "admin:admins::delete"},
		{"/api/v1/admin/users/:user_id", "PUT", "admin:users::put"},
		{"/api/v1/admin/users/:user_id/reset-password", "POST", "admin:users::reset-password:post"},
		{"/api/v1/admin/preset-share-reports/:id/handle", "PUT", "admin:preset-share-reports::handle:put"},
		{"/api/v1/admin/totp/setup", "POST", "admin:totp:setup:post"},
		{"/api/v1/admin/role/list", "GET", "admin:role:list:get"},
		{"/api/v1/admin/user-game-roles/bind", "POST", "admin:user-game-roles:bind:post"},
	}

	for _, tc := range cases {
		got := middleware.PathToAuthority(tc.path, tc.method)
		if got != tc.expected {
			t.Errorf("PathToAuthority(%q, %q) = %q, want %q", tc.path, tc.method, got, tc.expected)
		}
	}

	_ = fmt.Sprintf // suppress unused import if needed
}
