// Package bootstrap 空系统的最小初始化：接口权限点、超管角色、超管账号。
//
// 抽出来单独成包，是因为有两个调用方，而它们对失败的处理完全相反：
//
//   - `smart seed`（命令行）：人工执行，失败就该停下来把错误摆出来；
//   - 首次启动自动初始化（internal/app）：装完直接起服务，这里 Fatal
//     等于"数据库有一张表建晚了，整个服务起不来"。
//
// 所以本包一律 **返回 error，不 log.Fatal**，由调用方决定轻重。
// 原先这段逻辑长在 tools/seed 的 package main 里，谁都 import 不了，
// 于是"装完系统还要再跑一个二进制"成了部署手册里绕不开的一步。
//
// 全部操作幂等，按自然键（authority / roles.code / admins.username）先查后插：
// 反复执行不产生副本，也**绝不重置已存在账号的密码**。
package bootstrap

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"

	"Printf/backend_template/biz/handler/setup"
	"Printf/backend_template/pkg/password"
	"Printf/backend_template/tools/seed/seedmenu"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AdminUsername 出厂超管账号名。
const AdminUsername = "admin"

// Result 一次最小初始化的结果。
type Result struct {
	// RoleID super_admin 角色 id
	RoleID int64
	// AdminID 超管账号 id
	AdminID int64
	// Password 本次生成的初始密码。**空串表示账号本来就在，密码没动过**——
	// 调用方据此决定要不要把"这段密码只显示一次"打出来。
	Password string
	// MenuCount 权限点数量
	MenuCount int
	// FreshInstall 这次是不是真的从零建起来的（账号此前不存在）
	FreshInstall bool

	// markPassword 是否该给这个账号打「必须改密码」标记。
	// 随机密码要打（在日志里明文出现过），开发用的固定密码不打。
	markPassword bool
}

// EnsureMinimal 确保空系统能登录：权限点 → super_admin 角色 → 超管账号。
//
// 不造任何演示数据。生产部署要的就是这个。
func EnsureMinimal(ctx context.Context, db *pgxpool.Pool) (*Result, error) {
	menuIDs, err := ensureMenus(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("权限点: %w", err)
	}
	roleID, err := EnsureSuperAdminRole(ctx, db)
	if err != nil {
		return nil, fmt.Errorf("超管角色: %w", err)
	}
	res := &Result{RoleID: roleID, MenuCount: len(menuIDs)}
	if err := ensureAdmin(ctx, db, res); err != nil {
		return nil, fmt.Errorf("超管账号: %w", err)
	}
	return res, nil
}

// AdminExists 库里有没有可用的管理员账号。
//
// 首次启动自动初始化据此判断"这是不是一套空系统"：判据是**管理员表**
// 而不是某个标记文件——标记文件会随目录被误删，而"一个管理员都没有"
// 这件事本身就等价于"这套系统还没人能登录"，不会误判。
func AdminExists(ctx context.Context, db *pgxpool.Pool) (bool, error) {
	var n int64
	if err := db.QueryRow(ctx, `SELECT COUNT(1) FROM admins WHERE deleted = false`).Scan(&n); err != nil {
		return false, err
	}
	return n > 0, nil
}

// upsertID 按查询取 id，取不到则执行插入并取 RETURNING id。
func upsertID(ctx context.Context, db *pgxpool.Pool, selectSQL string, selectArgs []any,
	insertSQL string, insertArgs []any) (int64, error) {
	var id int64
	if err := db.QueryRow(ctx, selectSQL, selectArgs...).Scan(&id); err == nil && id > 0 {
		return id, nil
	}
	if err := db.QueryRow(ctx, insertSQL, insertArgs...).Scan(&id); err != nil {
		return 0, fmt.Errorf("%w (SQL: %s)", err, insertSQL)
	}
	return id, nil
}

// ensureMenus 种接口级权限点（menu_type=1 + authority），返回全部菜单 id。
//
// 后台菜单树不在这张表里：前端 src/utils/menu-util.ts 硬编码，按 authority 过滤。
// menus 表只当权限点表用。清单在 tools/seed/seedmenu，
// biz/middleware/authority_coverage_test.go 会拿它和实际注册的路由逐条比对。
func ensureMenus(ctx context.Context, db *pgxpool.Pool) ([]int64, error) {
	apis := seedmenu.AdminMenus()
	ids := make([]int64, 0, len(apis))
	for i, a := range apis {
		id, err := upsertID(ctx, db,
			`SELECT id FROM menus WHERE authority = $1 AND deleted = false`, []any{a.Authority},
			`INSERT INTO menus (parent_id, title, path, authority, menu_type, sort_number, hide, deleted, tenant_id)
			 VALUES (0, $1, $2, $3, 1, $4, false, false, 0) RETURNING id`,
			[]any{a.Title, a.Path, a.Authority, i})
		if err != nil {
			return nil, err
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// EnsureSuperAdminRole 建 super_admin 角色，并把全部权限点快照进 roles.menu。
func EnsureSuperAdminRole(ctx context.Context, db *pgxpool.Pool) (int64, error) {
	roleID, err := upsertID(ctx, db,
		`SELECT id FROM roles WHERE code = 'super_admin' AND deleted = false`, nil,
		`INSERT INTO roles (code, name, comments, deleted, tenant_id)
		 VALUES ('super_admin', '超级管理员', '拥有全部后台权限', false, 0) RETURNING id`, nil)
	if err != nil {
		return 0, err
	}
	if _, err := db.Exec(ctx, `
		UPDATE roles SET menu = (
			SELECT COALESCE(jsonb_agg(jsonb_build_object(
				'menuId', m.id, 'parentId', m.parent_id, 'title', m.title,
				'path', COALESCE(m.path, ''), 'component', COALESCE(m.component, ''),
				'menuType', m.menu_type, 'sortNumber', m.sort_number,
				'authority', COALESCE(m.authority, ''), 'icon', COALESCE(m.icon, ''),
				'hide', m.hide, 'deleted', m.deleted, 'tenantId', m.tenant_id
			)), '[]'::jsonb)
			FROM menus m WHERE m.deleted = false
		), updated_at = NOW()
		WHERE id = $1`, roleID); err != nil {
		return 0, fmt.Errorf("刷新角色菜单快照: %w", err)
	}
	return roleID, nil
}

// RandomPassword 生成一次性初始密码。
//
// 生产不能用固定密码：admin/Admin@123456 这种组合会被扫描器批量试。
// 只在首次创建时生成并打印一次，之后没有任何地方能读到明文。
func RandomPassword() (string, error) {
	b := make([]byte, 18)
	if _, err := rand.Read(b); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// ensureAdmin 确保超管账号存在。
//
// **不重置已存在账号的密码。** 这段逻辑会被反复执行（每次启动、每次跑 seed），
// 无条件 UPDATE 意味着任何一次重启都把管理员密码打回初始值。
func ensureAdmin(ctx context.Context, db *pgxpool.Pool, res *Result) error {
	var existingID int64
	if err := db.QueryRow(ctx, `SELECT id FROM admins WHERE username = $1`, AdminUsername).
		Scan(&existingID); err == nil && existingID > 0 {
		// 账号已存在：只保证它能用（角色对、状态启用），绝不动密码。
		if _, err := db.Exec(ctx,
			`UPDATE admins SET role_id = $2, status = 1, updated_at = NOW() WHERE id = $1`,
			existingID, res.RoleID); err != nil {
			return err
		}
		res.AdminID = existingID
		return nil
	}

	plain, err := RandomPassword()
	if err != nil {
		return fmt.Errorf("生成随机密码: %w", err)
	}
	return createAdmin(ctx, db, res, plain)
}

// CreateAdminWithPassword 用指定密码建超管（开发种子数据用固定密码走这里）。
// 账号已存在时不动密码，只返回已有 id。
func CreateAdminWithPassword(ctx context.Context, db *pgxpool.Pool, roleID int64, plain string) (*Result, error) {
	res := &Result{RoleID: roleID}
	var existingID int64
	if err := db.QueryRow(ctx, `SELECT id FROM admins WHERE username = $1`, AdminUsername).
		Scan(&existingID); err == nil && existingID > 0 {
		if _, err := db.Exec(ctx,
			`UPDATE admins SET role_id = $2, status = 1, updated_at = NOW() WHERE id = $1`,
			existingID, roleID); err != nil {
			return nil, err
		}
		res.AdminID = existingID
		return res, nil
	}
	if err := createAdmin(ctx, db, res, plain); err != nil {
		return nil, err
	}
	// 固定密码是公开的，提醒改密码没有意义（谁都不会改，只留一个消不掉的红点）。
	res.markPassword = false
	return res, nil
}

func createAdmin(ctx context.Context, db *pgxpool.Pool, res *Result, plain string) error {
	hashed, err := password.HashPassword(plain)
	if err != nil {
		return fmt.Errorf("密码哈希: %w", err)
	}
	var id int64
	if err := db.QueryRow(ctx,
		`INSERT INTO admins (username, password, nickname, email, email_verified, role_id, status)
		 VALUES ($1, $2, '超级管理员', 'admin@example.com', 1, $3, 1) RETURNING id`,
		AdminUsername, hashed, res.RoleID).Scan(&id); err != nil {
		return err
	}
	res.AdminID = id
	res.Password = plain
	res.FreshInstall = true
	res.markPassword = true
	return nil
}

// MarkMustChangePassword 给新建的超管打「必须改密码」标记，供后台引导向导提醒。
// 随机初始密码在部署日志里明文出现过，改掉它是上线前的必做项。
func (r *Result) MarkMustChangePassword(ctx context.Context, db *pgxpool.Pool) error {
	if !r.markPassword || r.AdminID == 0 {
		return nil
	}
	return setup.MarkMustChangePassword(ctx, db, r.AdminID)
}

// ResetAdminPassword 给指定管理员换一个随机密码并启用账号，返回新密码明文。
//
// 这是"所有管理员都进不去"时的出路。原先手册里写的是"联系供应商"——
// 对单文件部署来说完全没必要：能在服务器上跑这条命令的人，本来就拿着
// 配置文件和数据库口令，系统早就是他的了，重置一个后台密码不会多出任何风险。
//
// 账号不存在时返回错误，不会顺手建一个：建号是首次初始化的事，
// 混在一起会让"输错了用户名"变成"多了一个不该有的超管"。
func ResetAdminPassword(ctx context.Context, db *pgxpool.Pool, username string) (string, error) {
	var id int64
	if err := db.QueryRow(ctx,
		`SELECT id FROM admins WHERE username = $1 AND deleted = false`, username).Scan(&id); err != nil {
		return "", fmt.Errorf("管理员 %q 不存在", username)
	}
	plain, err := RandomPassword()
	if err != nil {
		return "", fmt.Errorf("生成随机密码: %w", err)
	}
	hashed, err := password.HashPassword(plain)
	if err != nil {
		return "", fmt.Errorf("密码哈希: %w", err)
	}
	if _, err := db.Exec(ctx,
		`UPDATE admins SET password = $2, status = 1, updated_at = NOW() WHERE id = $1`, id, hashed); err != nil {
		return "", err
	}
	// 新密码在终端里明文出现过，登录后该改掉
	if err := setup.MarkMustChangePassword(ctx, db, id); err != nil {
		return plain, fmt.Errorf("密码已重置，但打「必须改密码」标记失败（不影响登录）: %w", err)
	}
	return plain, nil
}

