// Package tenantmember 租户子账号（团队成员）管理接口。
// 手写路由，见 internal/app/common_routes.go 注册（JWTAuth + TenantResolver）。
//
// 语义见 entity/tenant_member.entity.go：一人只属一个租户；
// 仅 owner/admin 可管理成员；owner 不入表、不可被管理。
package tenantmember

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5"
)

var validRoles = map[string]bool{"admin": true, "finance": true, "readonly": true}

func tenantCtx(c *app.RequestContext) (tenantID int64, role string) {
	if v, ok := c.Get("tenant_id"); ok {
		tenantID, _ = v.(int64)
	}
	role = "owner"
	if v, ok := c.Get("tenant_role"); ok {
		if s, isStr := v.(string); isStr && s != "" {
			role = s
		}
	}
	return
}

func isManager(role string) bool { return role == "owner" || role == "admin" }

// MyRole GET /v1/tenant/my-role 当前登录身份在租户内的角色（前端隐藏写按钮用；后端强制为准）
func MyRole(ctx context.Context, c *app.RequestContext) {
	tid, role := tenantCtx(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"role": role})
}

// List GET /v1/tenant/members
func List(ctx context.Context, c *app.RequestContext) {
	tid, role := tenantCtx(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	if !isManager(role) {
		utils.Error(ctx, c, code.TenantMemberNotManager)
		return
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT m.id, m.user_id, m.role, m.created_at, u.username, COALESCE(u.nickname, '')
		FROM tenant_members m JOIN users u ON u.id = m.user_id
		WHERE m.tenant_id = $1 ORDER BY m.id`, tid)
	if err != nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	defer rows.Close()
	type member struct {
		Id        int64  `json:"id"`
		UserId    int64  `json:"user_id"`
		Role      string `json:"role"`
		CreatedAt string `json:"created_at"`
		Username  string `json:"username"`
		Nickname  string `json:"nickname"`
	}
	list := []member{}
	for rows.Next() {
		var m member
		var t time.Time
		if err := rows.Scan(&m.Id, &m.UserId, &m.Role, &t, &m.Username, &m.Nickname); err == nil {
			m.CreatedAt = t.Format("2006-01-02 15:04:05")
			list = append(list, m)
		}
	}
	utils.SuccessPage(ctx, c, code.Success, int64(len(list)), list)
}

// Create POST /v1/tenant/members  body: {username, password, role, nickname}
// 创建新用户并加入本租户。不支持"拉入已有用户"——一人一租户，避免二义。
func Create(ctx context.Context, c *app.RequestContext) {
	tid, role := tenantCtx(c)
	if tid <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	if !isManager(role) {
		utils.Error(ctx, c, code.TenantMemberNotManager)
		return
	}
	var b struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
		Nickname string `json:"nickname"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	b.Username = strings.TrimSpace(b.Username)
	if len(b.Username) < 3 {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	// 子账号是租户内的正式登录账号（能下单、能操作实例），
	// 强度要求与注册/改密一致，不能因为"是子账号"就松一档。
	if err := password.ValidateStrength(b.Password); err != nil {
		utils.Error(ctx, c, code.PasswordTooWeak)
		return
	}
	if !validRoles[b.Role] {
		utils.Error(ctx, c, code.TenantMemberRoleInvalid)
		return
	}
	hashed, err := password.HashPassword(b.Password)
	if err != nil {
		utils.Error(ctx, c, code.SystemError)
		return
	}
	operatorID, _ := middleware.GetUserIDFromClaims(ctx, c)

	err = pgxTx(ctx, func(tx pgx.Tx) error {
		var exists int
		if err := tx.QueryRow(ctx,
			`SELECT COUNT(*) FROM users WHERE username = $1`, b.Username).Scan(&exists); err != nil {
			return err
		}
		if exists > 0 {
			return errUserConflict
		}
		var userID int64
		if err := tx.QueryRow(ctx, `
			INSERT INTO users (username, nickname, password, status, permission)
			VALUES ($1, $2, $3, 1, 2) RETURNING id`,
			b.Username, orDefault(b.Nickname, b.Username), hashed).Scan(&userID); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO tenant_members (tenant_id, user_id, role, created_by, created_at)
			VALUES ($1, $2, $3, $4, NOW())`, tid, userID, b.Role, operatorID); err != nil {
			return err
		}
		return nil
	})
	switch err {
	case nil:
		utils.Ok(ctx, c, code.Success, nil)
	case errUserConflict:
		utils.Error(ctx, c, code.TenantMemberUserConflict)
	default:
		utils.Error(ctx, c, code.CreateFailed)
	}
}

// UpdateRole PUT /v1/tenant/members/:id  body: {role}
func UpdateRole(ctx context.Context, c *app.RequestContext) {
	tid, role := tenantCtx(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 || id <= 0 {
		utils.Error(ctx, c, code.TenantMemberNotFound)
		return
	}
	if !isManager(role) {
		utils.Error(ctx, c, code.TenantMemberNotManager)
		return
	}
	var b struct {
		Role string `json:"role"`
	}
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if !validRoles[b.Role] {
		utils.Error(ctx, c, code.TenantMemberRoleInvalid)
		return
	}
	// admin 改自己角色（降级自己）允许；WHERE 带 tenant_id 防越权
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE tenant_members SET role = $3 WHERE id = $1 AND tenant_id = $2`, id, tid, b.Role)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.TenantMemberNotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// Delete DELETE /v1/tenant/members/:id
// 移除成员资格；用户账号保留（下次登录会惰性获得自己的个人租户）。
func Delete(ctx context.Context, c *app.RequestContext) {
	tid, role := tenantCtx(c)
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if tid <= 0 || id <= 0 {
		utils.Error(ctx, c, code.TenantMemberNotFound)
		return
	}
	if !isManager(role) {
		utils.Error(ctx, c, code.TenantMemberNotManager)
		return
	}
	// 成员 admin 不能删自己（防团队失管由 owner 处理）；owner 不在表里天然删不到
	if uid, ok := middleware.GetUserIDFromClaims(ctx, c); ok {
		var selfID int64
		_ = globals.DB.Pool.QueryRow(ctx,
			`SELECT id FROM tenant_members WHERE tenant_id = $1 AND user_id = $2`, tid, uid).Scan(&selfID)
		if selfID == id {
			utils.Error(ctx, c, code.TenantMemberSelfForbid)
			return
		}
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		DELETE FROM tenant_members WHERE id = $1 AND tenant_id = $2`, id, tid)
	if err != nil || tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.TenantMemberNotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}

// —— 小工具 ——

var errUserConflict = errString("user conflict")

type errString string

func (e errString) Error() string { return string(e) }

func pgxTx(ctx context.Context, fn func(pgx.Tx) error) error {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx) //nolint:errcheck
	if err := fn(tx); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func orDefault(s, def string) string {
	if strings.TrimSpace(s) == "" {
		return def
	}
	return s
}
