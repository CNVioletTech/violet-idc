package admin_role_service

// 角色权限是「整份替换」：页面没取到权限树时交上来的是空列表，
// 这个角色原来的权限不能就这么被清空（底下的管理员会马上全部没有权限）。

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin_role"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestUpdateRoleMenus_EmptyNeedsConfirm(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	// 操作人要是超管（别的角色只能分配自己有的权限）
	var superAdmin int64
	if err := pool.QueryRow(ctx, `SELECT a.id FROM admins a JOIN roles r ON r.id = a.role_id
		WHERE r.code = $1 AND a.status = 1 AND a.deleted = false AND r.deleted = false LIMIT 1`, middleware.SuperAdminRoleCode).Scan(&superAdmin); err != nil {
		t.Skipf("skip: 库里没有超管账号: %v", err)
	}
	var menuIDs []int64
	rows, err := pool.Query(ctx, `SELECT id FROM menus WHERE deleted = false AND COALESCE(authority,'') <> '' ORDER BY id LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		menuIDs = append(menuIDs, id)
	}
	rows.Close()
	if len(menuIDs) < 2 {
		t.Skip("skip: 库里没有权限点")
	}
	var roleID int64
	if err := pool.QueryRow(ctx, `INSERT INTO roles (code, name, comments, deleted, tenant_id) VALUES ($1, $1, '', false, 0) RETURNING id`,
		fmt.Sprintf("rg_t_%d", time.Now().UnixNano())).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM roles WHERE id = $1`, roleID) })
	call := func(body string, ids []int64) int {
		c := app.NewContext(1)
		c.Set(middleware.IdentityKeyAdminID, &middleware.AdminIdentity{AdminID: superAdmin})
		c.Request.SetBody([]byte(body))
		_, rc := Get().UpdateRoleMenus(ctx, c, &admin_role.UpdateRoleMenusReq{RoleId: roleID, MenuIds: ids})
		return rc
	}
	granted := func() int {
		var n int
		_ = pool.QueryRow(ctx, `SELECT COALESCE(jsonb_array_length(menu), 0) FROM roles WHERE id = $1`, roleID).Scan(&n)
		return n
	}

	// 新角色原来就没有权限，交空的：放行
	if rc := call(`{"menuIds":[]}`, nil); rc != code.Success {
		t.Fatalf("原来就没有权限时交空的应当放行，得到 %d", rc)
	}
	// 对照：正常勾两项
	if rc := call(`{}`, menuIDs); rc != code.Success || granted() != 2 {
		t.Fatalf("对照：正常保存两项失败 %d，库里 %d 项", rc, granted())
	}
	// 有两项，交空的、没带确认：拦下
	if rc := call(`{"menuIds":[]}`, nil); rc != code.ReplaceToEmptyNeedsConfirm || granted() != 2 {
		t.Fatalf("没带确认就交空列表应当拦下：返回 %d，库里剩 %d 项（原来 2 项）", rc, granted())
	}
	// 对照：减到一项（不是空的）照常
	if rc := call(`{}`, menuIDs[:1]); rc != code.Success || granted() != 1 {
		t.Fatalf("对照：减到一项失败 %d，库里 %d 项", rc, granted())
	}
	// 带了确认：清空
	if rc := call(`{"menuIds":[],"confirm_empty":true}`, nil); rc != code.Success || granted() != 0 {
		t.Fatalf("带了确认应当清空：返回 %d，剩 %d 项", rc, granted())
	}
}

// RV-03：查询角色当前权限失败时必须 fail-closed（返回失败、不清空），绝不把查库失败当成「原来 0 项」放行
func TestUpdateRoleMenus_CountErrorFailClosed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	var superAdmin int64
	if err := pool.QueryRow(ctx, `SELECT a.id FROM admins a JOIN roles r ON r.id = a.role_id
		WHERE r.code = $1 AND a.status = 1 AND a.deleted = false AND r.deleted = false LIMIT 1`, middleware.SuperAdminRoleCode).Scan(&superAdmin); err != nil {
		t.Skipf("skip: 库里没有超管账号: %v", err)
	}
	var menuIDs []int64
	rows, err := pool.Query(ctx, `SELECT id FROM menus WHERE deleted = false AND COALESCE(authority,'') <> '' ORDER BY id LIMIT 2`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		_ = rows.Scan(&id)
		menuIDs = append(menuIDs, id)
	}
	rows.Close()
	if len(menuIDs) < 2 {
		t.Skip("skip: 库里没有权限点")
	}
	var roleID int64
	if err := pool.QueryRow(ctx, `INSERT INTO roles (code, name, comments, deleted, tenant_id) VALUES ($1, $1, '', false, 0) RETURNING id`,
		fmt.Sprintf("rg_err_%d", time.Now().UnixNano())).Scan(&roleID); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM roles WHERE id = $1`, roleID) })

	// 1. 先正常保存 2 项权限
	c0 := app.NewContext(1)
	c0.Set(middleware.IdentityKeyAdminID, &middleware.AdminIdentity{AdminID: superAdmin})
	c0.Request.SetBody([]byte(`{}`))
	if _, rc := Get().UpdateRoleMenus(ctx, c0, &admin_role.UpdateRoleMenusReq{RoleId: roleID, MenuIds: menuIDs}); rc != code.Success {
		t.Fatalf("预置两项权限失败: %d", rc)
	}

	// 2. 真实 countRoleGrantedMenus 遇到已取消的 ctx / 不存在的行必须返回 error（不吞错）
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := countRoleGrantedMenus(canceledCtx, roleID); err == nil {
		t.Fatal("已取消的 ctx 调用 countRoleGrantedMenus 必须返回错误，不得吞错返回 0")
	}
	if _, err := countRoleGrantedMenus(ctx, -999999); err == nil {
		t.Fatal("不存在的角色 ID 调用 countRoleGrantedMenus 必须返回错误")
	}

	// 3. 模拟查库失败：即使未带确认，UpdateRoleMenus 也必须返回 UpdateFailed 且库里 2 项权限完好无损
	orig := countRoleMenus
	countRoleMenus = func(context.Context, int64) (int64, error) {
		return 0, errors.New("simulated db error")
	}
	t.Cleanup(func() { countRoleMenus = orig })

	c1 := app.NewContext(1)
	c1.Set(middleware.IdentityKeyAdminID, &middleware.AdminIdentity{AdminID: superAdmin})
	c1.Request.SetBody([]byte(`{"menuIds":[]}`))
	if _, rc := Get().UpdateRoleMenus(ctx, c1, &admin_role.UpdateRoleMenusReq{RoleId: roleID, MenuIds: nil}); rc != code.UpdateFailed {
		t.Fatalf("查库失败应返回 UpdateFailed(%d)，得到 %d", code.UpdateFailed, rc)
	}
	var left int
	if err := pool.QueryRow(ctx, `SELECT COALESCE(jsonb_array_length(menu), 0) FROM roles WHERE id = $1`, roleID).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 2 {
		t.Fatalf("查库失败时不应清空权限，期望保留 2 项，实得 %d 项", left)
	}
}
