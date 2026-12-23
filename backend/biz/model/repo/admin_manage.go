package repo

import (
	"context"
	"errors"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// 后台「管理员管理」里的修改和删除。
//
// 和通用的 Update / Delete 分开，是因为这两个动作各有两条要在同一个事务里守住的事：
//   - 动手前判断过「管不管得了这个人」，判断依据是他当时的角色。写的时候角色已经变了（别人刚把他
//     升成超管），那次判断就不算数，这次不写（expectRoleID）；
//   - 改完、删完，至少还剩一个启用的超管，否则整套后台没有人能管，只能去改库。

// ErrLastSuperAdmin 这次改动会让系统里一个启用的超管都不剩。
var ErrLastSuperAdmin = errors.New("last enabled super admin")

// ErrAdminRoleChanged 要动的管理员不在了，或者角色和判断时不一样了。
var ErrAdminRoleChanged = errors.New("admin role changed meanwhile")

// AdminManageUpdate 管理员管理能改的列；nil 表示这次没提交、不动它。
//
// 只写提交了的列：整行写回会把别人同时改的角色、登录失败次数冲回旧值。
type AdminManageUpdate struct {
	Username       *string
	Email          *string
	Nickname       *string
	OrganizationID *int64
	RoleID         *int64
	Status         *int16
	PasswordHash   *string
}

// UpdateManaged 修改一个管理员。expectRoleID 是调用方判断权限时看到的角色（没分配是 0）。
func (r *AdminRepoImpl) UpdateManaged(ctx context.Context, id, expectRoleID int64, up AdminManageUpdate) error {
	return pgx.BeginFunc(ctx, globals.DB.Pool, func(tx pgx.Tx) error {
		return updateManagedTx(ctx, tx, id, expectRoleID, up)
	})
}

// DeleteManaged 删除一个管理员。expectRoleID 同 UpdateManaged。
func (r *AdminRepoImpl) DeleteManaged(ctx context.Context, id, expectRoleID int64) error {
	return pgx.BeginFunc(ctx, globals.DB.Pool, func(tx pgx.Tx) error {
		return deleteManagedTx(ctx, tx, id, expectRoleID)
	})
}

func updateManagedTx(ctx context.Context, tx pgx.Tx, id, expectRoleID int64, up AdminManageUpdate) error {
	ub := pgq.Update("admins").Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ? AND COALESCE(role_id, 0) = ?", id, expectRoleID))
	if up.Username != nil {
		ub = ub.Set("username", *up.Username)
	}
	// 空串存成 NULL：和整行写回时的写法一样（zeronull）
	if up.Email != nil {
		ub = ub.Set("email", pgq.Expr("NULLIF(?, '')", *up.Email))
	}
	if up.Nickname != nil {
		ub = ub.Set("nickname", pgq.Expr("NULLIF(?, '')", *up.Nickname))
	}
	if up.OrganizationID != nil {
		ub = ub.Set("organization_id", pgq.Expr("NULLIF(?::bigint, 0)", *up.OrganizationID))
	}
	if up.RoleID != nil {
		ub = ub.Set("role_id", pgq.Expr("NULLIF(?::bigint, 0)", *up.RoleID))
	}
	if up.Status != nil {
		ub = ub.Set("status", *up.Status)
	}
	if up.PasswordHash != nil {
		ub = ub.Set("password", *up.PasswordHash)
	}
	sql, args, err := ub.SQL()
	if err != nil {
		return err
	}
	return keepSuperAdmin(ctx, tx, sql, args)
}

func deleteManagedTx(ctx context.Context, tx pgx.Tx, id, expectRoleID int64) error {
	return keepSuperAdmin(ctx, tx, `DELETE FROM admins WHERE id = $1 AND COALESCE(role_id, 0) = $2`, []any{id, expectRoleID})
}

const enabledSuperAdmins = `
	SELECT a.id FROM admins a
	  JOIN roles r ON r.id = a.role_id AND r.code = 'super_admin' AND r.deleted = false
	 WHERE a.status = 1 AND a.deleted = false`

// keepSuperAdmin 执行一条改动；原来有启用的超管、改完一个都不剩，就退回并回 ErrLastSuperAdmin。
//
// 先把现有超管的行全锁住再改：两个超管同时互相降级 / 删除时，后来的那个要等前一个提交，
// 再看到的就是降级之后的样子。原来就一个都没有的站（只能去改库的那种）不拦，免得连别的都改不了。
func keepSuperAdmin(ctx context.Context, tx pgx.Tx, sql string, args []any) error {
	rows, err := tx.Query(ctx, enabledSuperAdmins+` ORDER BY a.id FOR UPDATE OF a`)
	if err != nil {
		return err
	}
	before, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return err
	}
	tag, err := tx.Exec(ctx, sql, args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "[ADMIN] 管理员改动失败: %v", err)
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrAdminRoleChanged
	}
	if len(before) == 0 {
		return nil
	}
	var left bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (`+enabledSuperAdmins+`)`).Scan(&left); err != nil {
		return err
	}
	if !left {
		return ErrLastSuperAdmin
	}
	return nil
}
