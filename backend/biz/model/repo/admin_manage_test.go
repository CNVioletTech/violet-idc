package repo

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/jackc/pgx/v5"
)

// authz-03：至少留一个启用的超管。整个用例在一个最后回滚的事务里跑：要先把库里别的超管停掉，不能真落库。
func TestKeepLastSuperAdmin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx)

	id := func(sql string, args ...any) (n int64) {
		t.Helper()
		if err := tx.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	uniq := time.Now().UnixNano()
	if _, err := tx.Exec(ctx, `UPDATE admins SET status = 0 WHERE role_id IN (SELECT id FROM roles WHERE code = 'super_admin')`); err != nil {
		t.Fatal(err)
	}
	super := id(`INSERT INTO roles (code, name, deleted, tenant_id) VALUES ('super_admin', '留一个', false, 0) RETURNING id`)
	plain := id(`INSERT INTO roles (code, name, deleted, tenant_id) VALUES ($1, '普通', false, 0) RETURNING id`, fmt.Sprintf("kls%d", uniq%1_000_000_000))
	admin := func(tag string, role int64) int64 {
		return id(`INSERT INTO admins (username, password, status, deleted, tenant_id, role_id) VALUES ($1, 'x', 1, false, 0, $2) RETURNING id`,
			fmt.Sprintf("kls_%s_%d", tag, uniq), role)
	}
	a, b, low := admin("a", super), admin("b", super), admin("low", plain)

	// 每一步放在保存点里：被拒的那步要能单独退回，和线上「一次请求一个事务」一样
	step := func(fn func(tx pgx.Tx) error) error {
		return pgx.BeginFunc(ctx, tx, fn)
	}
	off, nick := int16(0), "改昵称"
	demote := func(who int64) error {
		return step(func(tx pgx.Tx) error { return updateManagedTx(ctx, tx, who, super, AdminManageUpdate{RoleID: &plain}) })
	}
	disable := func(who int64) error {
		return step(func(tx pgx.Tx) error { return updateManagedTx(ctx, tx, who, super, AdminManageUpdate{Status: &off}) })
	}
	del := func(who, role int64) error {
		return step(func(tx pgx.Tx) error { return deleteManagedTx(ctx, tx, who, role) })
	}

	if err := demote(a); err != nil {
		t.Fatalf("还剩一个超管，降级应成功: %v", err)
	}
	for name, err := range map[string]error{"降级": demote(b), "停用": disable(b), "删除": del(b, super)} {
		if !errors.Is(err, ErrLastSuperAdmin) {
			t.Errorf("%s最后一个超管应被拦: %v", name, err)
		}
	}
	if n := id(`SELECT COUNT(*) FROM admins WHERE id = $1 AND status = 1 AND role_id = $2`, b, super); n != 1 {
		t.Error("被拦下的改动不该留下痕迹")
	}
	// 对照：最后一个超管改别的资料、别的管理员的改动都不受影响
	if err := step(func(tx pgx.Tx) error {
		return updateManagedTx(ctx, tx, b, super, AdminManageUpdate{Nickname: &nick})
	}); err != nil {
		t.Errorf("最后一个超管改昵称应成功: %v", err)
	}
	if err := del(low, plain); err != nil {
		t.Errorf("删普通管理员应成功: %v", err)
	}
	// 判断权限时看到的角色和现在不一样：不写
	if err := del(a, super); !errors.Is(err, ErrAdminRoleChanged) {
		t.Errorf("角色已经变了应退回: %v", err)
	}
	// 只写提交了的列
	if n := id(`SELECT COUNT(*) FROM admins WHERE id = $1 AND nickname = $2 AND password = 'x' AND status = 1 AND role_id = $3`, b, nick, super); n != 1 {
		t.Error("改昵称把别的列也动了")
	}
}
