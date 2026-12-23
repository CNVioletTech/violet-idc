package admin_role_service

import (
	"context"
	"errors"

	"Printf/backend_template/biz/middleware"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// superAdminCheck 启动时查一次「谁是超管」的结果。
type superAdminCheck struct {
	NumberedRole     int64  // 旧配置里的编号指到的普通角色；没有这种情况是 0
	NumberedRoleName string // 该角色的名字
	NumberedAdmins   int    // 绑在这个角色上、启用着的管理员
	SuperAdmins      int    // 真超管（角色编码 super_admin）里启用着的
}

// promoteSuperAdminSQL 把账号换成超级管理员，后面接用户名。没有超管角色时一行都不改，不会把账号的角色写成空。
const promoteSuperAdminSQL = `UPDATE admins SET role_id = r.id, status = 1 FROM (SELECT id FROM roles WHERE code = 'super_admin' AND deleted = false ORDER BY id LIMIT 1) r WHERE username = `

// checkSuperAdmins 只查，不改。numberedRoleID 是旧配置 APP_SECURITY_SUPER_ADMIN_ROLE_ID 的值（默认 8）。
func checkSuperAdmins(ctx context.Context, db *pgxpool.Pool, numberedRoleID int64) (superAdminCheck, error) {
	var out superAdminCheck
	err := db.QueryRow(ctx, `
		SELECT COUNT(*) FROM admins a JOIN roles r ON r.id = a.role_id AND r.deleted = false
		 WHERE r.code = $1 AND a.status = 1 AND a.deleted = false`, middleware.SuperAdminRoleCode).Scan(&out.SuperAdmins)
	if err != nil || numberedRoleID <= 0 {
		return out, err
	}
	var name string
	var n int
	err = db.QueryRow(ctx, `
		SELECT COALESCE(r.name, ''), COUNT(a.id)
		  FROM roles r JOIN admins a ON a.role_id = r.id AND a.status = 1 AND a.deleted = false
		 WHERE r.id = $1 AND r.code IS DISTINCT FROM $2
		 GROUP BY r.id, r.name`, numberedRoleID, middleware.SuperAdminRoleCode).Scan(&name, &n)
	if errors.Is(err, pgx.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, err
	}
	out.NumberedRole, out.NumberedRoleName, out.NumberedAdmins = numberedRoleID, name, n
	return out, nil
}

// WarnNumberedSuperAdmin 启动时提醒两件事，**只打告警，不改任何人的权限**：
//
//   - 以前按角色编号认超管（默认编号 8）。编号正好落在一个普通角色上的站，绑在那个角色上的管理员
//     之前实际上什么都能做；现在只按勾选的权限算。站长要知道这件事，也要看一眼这段时间他们动过什么。
//   - 一个启用的真超管都没有（以前手工把编号填成自建角色、又没留 super_admin 账号的站）：
//     升级后没有人能管管理员和角色，要在服务器上把一个账号换回超管角色。
func WarnNumberedSuperAdmin(ctx context.Context, db *pgxpool.Pool, numberedRoleID int64) {
	if db == nil {
		return
	}
	got, err := checkSuperAdmins(ctx, db, numberedRoleID)
	if err != nil {
		hlog.CtxWarnf(ctx, "[RBAC] 启动检查超管账号没做成（不影响使用）: %v", err)
		return
	}
	if got.NumberedRole > 0 {
		hlog.CtxWarnf(ctx, "[RBAC] 角色「%s」（编号 %d）不是超级管理员，但旧版本会按编号把它当成超级管理员，"+
			"现有 %d 个启用的管理员绑在上面。从这一版起他们只有角色里勾选的权限；"+
			"请在「操作日志」里核对他们之前做过什么，确实需要全部权限的，由超级管理员改成「超级管理员」角色",
			got.NumberedRoleName, got.NumberedRole, got.NumberedAdmins)
	}
	if got.SuperAdmins == 0 {
		hlog.CtxWarnf(ctx, "[RBAC] 没有启用的超级管理员（角色编码 super_admin），没有人能管理管理员和角色。"+
			"请先在服务器上执行 `./smart seed --i-know`（Docker 里是 `/app/seed --minimal --i-know`）：它会补上超级管理员角色，"+
			"并把用户名 admin 的账号换成超级管理员（不改密码）。要用别的账号当超管，再到数据库里执行："+promoteSuperAdminSQL+"'要当超管的账号'")
	}
}
