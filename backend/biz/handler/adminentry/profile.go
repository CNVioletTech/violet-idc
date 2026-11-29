package adminentry

import (
	"context"
	"regexp"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 管理员自助改资料：PUT /api/v1/admin/profile
//
// 与自助改密码一样免菜单权限（middleware.adminAuthWhitelist）：改自己的昵称、
// 邮箱、手机、备注不该需要"管理员管理"的权限。只允许改这几项——用户名、角色、
// 状态、所属组织仍然只有管理员管理页能动。

var (
	emailRe = regexp.MustCompile(`^[^\s@]+@[^\s@]+\.[^\s@]+$`)
	phoneRe = regexp.MustCompile(`^[0-9+\-() ]{5,20}$`)
)

type profileReq struct {
	Nickname     string `json:"nickname"`
	Email        string `json:"email"`
	Phone        string `json:"phone"`
	Introduction string `json:"introduction"`
	Avatar       string `json:"avatar"`
}

// UpdateProfile 更新当前管理员的资料。传空串表示清空该项；avatar 空串保持原样。
func UpdateProfile(ctx context.Context, c *app.RequestContext) {
	adminID := utils.CurrentAdminID(c)
	if adminID <= 0 {
		utils.Error(ctx, c, code.ForbiddenAccess)
		return
	}
	var req profileReq
	if err := c.BindJSON(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	req.Nickname = strings.TrimSpace(req.Nickname)
	req.Email = strings.TrimSpace(req.Email)
	req.Phone = strings.TrimSpace(req.Phone)
	req.Introduction = strings.TrimSpace(req.Introduction)
	req.Avatar = strings.TrimSpace(req.Avatar)
	switch {
	case utf8.RuneCountInString(req.Nickname) > 50,
		utf8.RuneCountInString(req.Introduction) > 200,
		len(req.Email) > 100, len(req.Avatar) > 500:
		utils.Error(ctx, c, code.InvalidRequest)
		return
	case req.Email != "" && !emailRe.MatchString(req.Email):
		utils.Error(ctx, c, code.InvalidRequest)
		return
	case req.Phone != "" && !phoneRe.MatchString(req.Phone):
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}

	// 昵称空则保留原值：顶栏靠它显示，清空会变成一片空白
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE admins SET
		  nickname = COALESCE(NULLIF($1, ''), nickname),
		  email = NULLIF($2, ''),
		  phone = NULLIF($3, ''),
		  introduction = NULLIF($4, ''),
		  avatar = COALESCE(NULLIF($5, ''), avatar),
		  updated_at = NOW()
		WHERE id = $6 AND deleted = false`,
		req.Nickname, req.Email, req.Phone, req.Introduction, req.Avatar, adminID)
	if err != nil {
		hlog.CtxErrorf(ctx, "[ADMIN] 自助改资料失败 id=%d: %v", adminID, err)
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	if tag.RowsAffected() == 0 {
		utils.Error(ctx, c, code.AdminNotFound)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
