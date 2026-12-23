package admin_service

import (
	"context"
	"errors"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// updateAdminExtra 承载 UpdateAdminReq 里没有的字段。
//
// idl/hertz/admin/admin.proto 的 UpdateAdminReq 没有 password（字段号 6 空着，
// 历史上被摘掉了），而后台「重置管理员密码」就是往这个接口 PUT {"password": "..."}。
// 加回 proto 字段要重跑整条 protoc/hz 代码生成链，改动面远大于这个修复本身，
// 所以在这里单独解一次 body。绑定失败一律忽略：没带 password 是常态。
type updateAdminExtra struct {
	Password *string `json:"password"`
}

func (s *AdminService) UpdateAdmin(ctx context.Context, c *app.RequestContext, req *admin.UpdateAdminReq) (*admin.CommonResp, int) {
	var resp admin.CommonResp

	existing := s.adminRepo.FindByID(ctx, req.Id)
	if existing == nil {
		return nil, code.RecordNotFound
	}

	// 白名单更新，不做整体覆盖：直接 CopyInto 的话请求里任何一个字段
	// （包括 password 哈希、locked_until、login_fail_count）都能被外部改写。
	up := repo.AdminManageUpdate{
		Username:       req.Username,
		Email:          req.Email,
		Nickname:       req.Nickname,
		OrganizationID: req.OrganizationId,
	}

	// role_id / status 此前完全不可改，后台「管理员管理」页的角色下拉和启用/禁用
	// 开关点了没反应——保存成功，刷新后还是老值，没有任何报错。
	//
	// 但**不能改自己的**：
	//   - 改自己的 role_id 就是提权（把自己换成超管角色），
	//     这个接口本身只需要 admin:admins::put 权限；
	//   - 改自己的 status 是自锁，禁用后连登录都进不来，只能去数据库里救。
	// 改别人由 RBAC 把关（能进这个接口的人本来就管得了别的管理员）。
	self := utils.CurrentAdminID(c) == existing.Id

	// 管得了谁，**必须**在写任何字段之前判断。
	//
	// 只挡"改自己的 role_id"是不够的，改别人也要看权限大小：
	// 超管谁都能改；其他人只能改权限不超过自己的账号，也只能把人换到权限不超过自己的角色上
	// （超管角色永远超过）。取不到调用者身份时按"没有任何权限"处理（fail-closed）。
	scope := middleware.CurrentAdminScope(ctx, c)
	if !scope.CoversRole(ctx, int64(existing.RoleId)) {
		hlog.CtxWarnf(ctx, "[ADMIN] 拒绝修改权限更大的管理员 target=%d by=%d", existing.Id, utils.CurrentAdminID(c))
		return nil, code.AdminBeyondOwnScope
	}
	if req.RoleId != nil && !scope.CoversRole(ctx, *req.RoleId) {
		hlog.CtxWarnf(ctx, "[ADMIN] 拒绝把 target=%d 换到权限更大的角色 %d by=%d",
			existing.Id, *req.RoleId, utils.CurrentAdminID(c))
		return nil, code.AdminBeyondOwnScope
	}

	if req.RoleId != nil {
		if self {
			return nil, code.ForbiddenAccess
		}
		up.RoleID = req.RoleId
	}
	disabled := false
	if req.Status != nil {
		if self {
			return nil, code.ForbiddenAccess
		}
		status := int16(*req.Status)
		up.Status = &status
		disabled = existing.Status == 1 && status != 1
	}

	var extra updateAdminExtra
	_ = sonic.Unmarshal(c.Request.Body(), &extra)
	if extra.Password != nil && *extra.Password != "" {
		// 改**自己的**密码不能走这条路：本接口不校验旧密码。
		//
		// 意味着任何拿到一个已登录管理员会话的人（XSS、借用没锁屏的电脑、
		// 会话令牌被复制走）都能直接把该账号的密码改成自己的，账号当场易主，
		// 而真正的机主连"有人改过密码"都不会收到任何信号。
		// 自助改密走 /admin/password，那条路径要求提供旧密码。
		if self {
			hlog.CtxWarnf(ctx, "[ADMIN] 拒绝经管理员管理接口修改自己的密码 id=%d（须走 /admin/password 验旧密码）", existing.Id)
			return nil, code.ForbiddenAccess
		}
		if err := password.ValidateStrength(*extra.Password); err != nil {
			return nil, code.PasswordTooWeak
		}
		hashed, err := password.HashPassword(*extra.Password)
		if err != nil {
			hlog.CtxErrorf(ctx, "[ADMIN] 重置管理员密码：哈希失败 id=%d: %v", existing.Id, err)
			return nil, code.PasswordHashFailed
		}
		up.PasswordHash = &hashed
	}

	switch err := s.adminRepo.UpdateManaged(ctx, existing.Id, int64(existing.RoleId), up); {
	case errors.Is(err, repo.ErrLastSuperAdmin):
		return nil, code.LastSuperAdminRequired
	case err != nil:
		return nil, code.UpdateFailed
	}

	// 换了角色，他手上的令牌从下一个请求起按新角色算（令牌里写的是登录那一刻的角色）。
	if up.RoleID != nil && *up.RoleID != int64(existing.RoleId) {
		middleware.ForgetAdminRole(existing.Id)
		hlog.CtxInfof(ctx, "[ADMIN] 管理员 %d 的角色 %d → %d by=%d", existing.Id, int64(existing.RoleId), *up.RoleID, utils.CurrentAdminID(c))
	}

	// 改了密码就让这个管理员此前签发的所有令牌立刻失效。
	// 不做的话，"管理员账号疑似泄露 → 后台重置他的密码" 这个动作对
	// 已经拿在别人手里的令牌毫无作用，对方在令牌到期前照样能用。
	if extra.Password != nil && *extra.Password != "" {
		middleware.MarkPasswordChanged(ctx, middleware.SubjectAdmin, existing.Id)
	}
	// 禁用同理：此前只拦登录，已经登录的人手上的令牌照样能用到过期（冒烟 6.2-2）。
	// 和改密、强制下线同一套主体级失效；鉴权路径上另有账号状态检查兜底。
	if disabled {
		middleware.MarkForceLogout(ctx, middleware.SubjectAdmin, existing.Id)
		hlog.CtxInfof(ctx, "[ADMIN] 管理员 %d 已停用，已作废其全部会话 by=%d", existing.Id, utils.CurrentAdminID(c))
	}

	return &resp, code.Success
}
