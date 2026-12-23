package middleware

import (
	"context"
	"errors"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// AdminScope 「管管理员、管角色」时，当前这个人能管到哪里。
//
// 规矩只有一条：超管谁都能管；其他人只能管权限不超过自己的账号和角色。
// 光拦「动超管」不够——两个低权限账号可以互相加权限，或者重置一个权限更大的同事的密码再拿去登录。
//
// 每次都直接查库，不走权限缓存：这几个动作很少，而缓存可能是几分钟前的。
type AdminScope struct {
	Super  bool
	RoleID int64
	own    map[string]bool
}

// CurrentAdminScope 当前请求的管理员能管到哪里。取不到身份、查不到人、查库失败，一律按「什么都管不了」算。
func CurrentAdminScope(ctx context.Context, c *app.RequestContext) *AdminScope {
	s := &AdminScope{}
	id := CurrentAdminIdentity(c)
	if id == nil || id.AdminID <= 0 || globals.DB == nil {
		return s
	}
	var (
		roleCode string
		menu     []entity.MenuInfo
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT r.id, COALESCE(r.code, ''), COALESCE(r.menu, '[]'::jsonb)
		  FROM admins a JOIN roles r ON r.id = a.role_id AND r.deleted = false
		 WHERE a.id = $1 AND a.status = 1 AND a.deleted = false`, id.AdminID).Scan(&s.RoleID, &roleCode, &menu)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			hlog.CtxErrorf(ctx, "[ADMIN] 查当前管理员的权限失败，按没有权限处理: admin=%d err=%v", id.AdminID, err)
		}
		return s
	}
	s.Super = roleCode == SuperAdminRoleCode
	s.own = authoritiesOf(menu)
	return s
}

// Has 自己有没有某个权限点（人人都有的免授权接口算有）。
func (s *AdminScope) Has(authority string) bool {
	return s.Super || authority == "" || s.own[authority] ||
		s.own[CanonicalAuthority(authority)] || IsAdminWhitelisted(authority)
}

// CoversRole 某个角色的权限是不是都在自己的范围里。没分配角色（0）、角色已经不在了，等于没有权限，算在范围里。
func (s *AdminScope) CoversRole(ctx context.Context, roleID int64) bool {
	if s.Super || roleID <= 0 {
		return true
	}
	var (
		roleCode string
		menu     []entity.MenuInfo
	)
	err := globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(code, ''), COALESCE(menu, '[]'::jsonb) FROM roles WHERE id = $1`, roleID).
		Scan(&roleCode, &menu)
	if errors.Is(err, pgx.ErrNoRows) {
		return true
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "[ADMIN] 查角色权限失败，按超出范围处理: role=%d err=%v", roleID, err)
		return false
	}
	if roleCode == SuperAdminRoleCode {
		return false
	}
	for authority := range authoritiesOf(menu) {
		if !s.Has(authority) {
			return false
		}
	}
	return true
}
