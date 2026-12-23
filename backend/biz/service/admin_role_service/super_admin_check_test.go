package admin_role_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// authz-01：启动时发现旧编号指到一个普通角色、上面又有启用的管理员，只报出来，不给谁升权。
func TestCheckSuperAdmins(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx, pool := context.Background(), globals.DB.Pool
	uniq := time.Now().UnixNano()

	newRole := func(roleCode string) (id int64) {
		if err := pool.QueryRow(ctx, `INSERT INTO roles (code, name, deleted, tenant_id) VALUES ($1, '启动检查角色', false, 0) RETURNING id`, roleCode).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM roles WHERE id = $1`, id) })
		return id
	}
	seq := 0
	newAdmin := func(role int64, status int) {
		seq++
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO admins (username, password, status, deleted, tenant_id, role_id) VALUES ($1, 'x', $2, false, 0, $3) RETURNING id`,
			fmt.Sprintf("sac_%d_%d", uniq, seq), status, role).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM admins WHERE id = $1`, id) })
	}
	check := func(number int64) superAdminCheck {
		t.Helper()
		got, err := checkSuperAdmins(ctx, pool, number)
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	plain, super, idle := newRole(fmt.Sprintf("sac%d", uniq%1_000_000_000)), newRole("super_admin"), newRole("")
	newAdmin(plain, 1)
	newAdmin(plain, 1)
	newAdmin(plain, 0) // 停用的不算
	newAdmin(super, 1)
	newAdmin(idle, 0)

	if got := check(plain); got.NumberedRole != plain || got.NumberedAdmins != 2 || got.NumberedRoleName != "启动检查角色" || got.SuperAdmins < 1 {
		t.Errorf("编号指到普通角色应报出来: %+v", got)
	}
	for name, number := range map[string]int64{"编号就是超管角色": super, "角色上没有启用的管理员": idle, "没有这个角色": 1 << 40, "没配编号": 0} {
		if got := check(number); got.NumberedRole != 0 || got.SuperAdmins < 1 {
			t.Errorf("%s 不该报: %+v", name, got)
		}
	}

	// 跑完告警，谁的角色都没变
	WarnNumberedSuperAdmin(ctx, pool, plain)
	var n int
	if err := pool.QueryRow(ctx, `SELECT COUNT(*) FROM admins WHERE role_id = $1`, plain).Scan(&n); err != nil || n != 3 {
		t.Errorf("启动检查不该动任何人的角色: 剩 %d 个 err=%v", n, err)
	}
	var roleCode string
	if err := pool.QueryRow(ctx, `SELECT code FROM roles WHERE id = $1`, plain).Scan(&roleCode); err != nil || roleCode == "super_admin" {
		t.Errorf("启动检查不该改角色编码: %q err=%v", roleCode, err)
	}
}

// 启动提示里给站长的那句 SQL：没有超管角色时一行都不改（以前会把账号的角色写成空），有了才换过去。
func TestPromoteSuperAdminSQL(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }() // 只在事务里改，不动库里原来的角色
	if _, err := tx.Exec(ctx, `UPDATE roles SET code = 'gone_' || id WHERE code = 'super_admin'`); err != nil {
		t.Fatal(err)
	}
	name := fmt.Sprintf("psa_%d", time.Now().UnixNano())
	var plain, super int64
	newRole := `INSERT INTO roles (code, name, deleted, tenant_id) VALUES ($1, '补救测试', false, 0) RETURNING id`
	if err := tx.QueryRow(ctx, newRole, fmt.Sprintf("psa%d", time.Now().UnixNano()%1_000_000_000)).Scan(&plain); err != nil {
		t.Fatal(err)
	}
	if _, err := tx.Exec(ctx, `INSERT INTO admins (username, password, status, deleted, tenant_id, role_id) VALUES ($1, 'x', 0, false, 0, $2)`, name, plain); err != nil {
		t.Fatal(err)
	}
	run := func() (rows int64, role *int64, status int16) {
		tag, err := tx.Exec(ctx, promoteSuperAdminSQL+"'"+name+"'")
		if err != nil {
			t.Fatal(err)
		}
		if err := tx.QueryRow(ctx, `SELECT role_id, status FROM admins WHERE username = $1`, name).Scan(&role, &status); err != nil {
			t.Fatal(err)
		}
		return tag.RowsAffected(), role, status
	}
	if n, role, status := run(); n != 0 || role == nil || *role != plain || status != 0 {
		t.Errorf("没有超管角色时不该动账号: 改了 %d 行 角色=%v 状态=%d", n, role, status)
	}
	if err := tx.QueryRow(ctx, newRole, "super_admin").Scan(&super); err != nil {
		t.Fatal(err)
	}
	if n, role, status := run(); n != 1 || role == nil || *role != super || status != 1 {
		t.Errorf("有超管角色时应换过去并启用: 改了 %d 行 角色=%v 状态=%d", n, role, status)
	}
}
