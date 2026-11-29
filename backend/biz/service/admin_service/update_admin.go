package admin_service

import (
	"context"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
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
	if req.Username != nil {
		existing.Username = *req.Username
	}
	if req.Email != nil {
		existing.Email = zeronull.Text(*req.Email)
	}
	if req.Nickname != nil {
		existing.Nickname = zeronull.Text(*req.Nickname)
	}
	if req.OrganizationId != nil {
		existing.OrganizationId = zeronull.Int8(*req.OrganizationId)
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

	// 超管这条线**必须**在写任何字段之前拦住。
	//
	// 只挡"改自己的 role_id"是不够的：一个只有 admin:admins::put 权限的普通管理员
	// 还有两条同样彻底的提权路径 ——
	//   1. 把**别人**的 role_id 改成超管角色，再拿那个账号（或直接给它设个新密码）登录；
	//   2. 直接改**超管账号本身**：给它设一个自己知道的密码，或把它停用，
	//      于是要么冒充超管、要么把唯一能管住自己的人踢出系统。
	// 两条都不需要碰自己的账号，self 判断一条也拦不住。
	//
	// 判定口径与 AdminJWTAuth 的授权器一致（配置里的超管角色 ID + 角色 code），
	// 取不到调用者身份时按"不是超管"处理（fail-closed）。
	callerIsSuper := false
	if identity, ok := middleware.GetAdminFromContext(c); ok && identity != nil {
		callerIsSuper = isSuperAdminRoleID(ctx, identity.RoleID)
	}
	if !callerIsSuper {
		if isSuperAdminRoleID(ctx, int64(existing.RoleId)) {
			hlog.CtxWarnf(ctx, "[ADMIN] 非超管试图修改超管账号 target=%d by=%d",
				existing.Id, utils.CurrentAdminID(c))
			return nil, code.ForbiddenAccess
		}
		if req.RoleId != nil && isSuperAdminRoleID(ctx, *req.RoleId) {
			hlog.CtxWarnf(ctx, "[ADMIN] 非超管试图把 target=%d 的角色改为超管 by=%d",
				existing.Id, utils.CurrentAdminID(c))
			return nil, code.ForbiddenAccess
		}
	}

	if req.RoleId != nil {
		if self {
			return nil, code.ForbiddenAccess
		}
		existing.RoleId = zeronull.Int8(*req.RoleId)
	}
	wasEnabled := existing.Status == 1
	if req.Status != nil {
		if self {
			return nil, code.ForbiddenAccess
		}
		existing.Status = int16(*req.Status)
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
		existing.Password = hashed
	}

	ok := s.adminRepo.Update(ctx, existing)
	if !ok {
		return nil, code.UpdateFailed
	}

	// 改了密码就让这个管理员此前签发的所有令牌立刻失效。
	// 不做的话，"管理员账号疑似泄露 → 后台重置他的密码" 这个动作对
	// 已经拿在别人手里的令牌毫无作用，对方在令牌到期前照样能用。
	if extra.Password != nil && *extra.Password != "" {
		middleware.MarkPasswordChanged(ctx, middleware.SubjectAdmin, existing.Id)
	}
	// 禁用同理：此前只拦登录，已经登录的人手上的令牌照样能用到过期（冒烟 6.2-2）。
	// 和改密、强制下线同一套主体级失效；鉴权路径上另有账号状态检查兜底。
	if wasEnabled && existing.Status != 1 {
		middleware.MarkForceLogout(ctx, middleware.SubjectAdmin, existing.Id)
		hlog.CtxInfof(ctx, "[ADMIN] 管理员 %d 已停用，已作废其全部会话 by=%d", existing.Id, utils.CurrentAdminID(c))
	}

	return &resp, code.Success
}

// isSuperAdminRoleID 判断一个角色 ID 是不是超管。
//
// 与 AdminJWTAuth 的授权器同口径，两条都要认：
//   - 配置里指定的超管角色 ID（APP_SECURITY_SUPER_ADMIN_ROLE_ID，默认 8）；
//   - 角色表里 code = "super_admin" 的那一条 —— 部署方自己建的超管角色
//     不一定是配置里那个 ID，只认 ID 会漏掉它。
func isSuperAdminRoleID(ctx context.Context, roleID int64) bool {
	if roleID <= 0 {
		return false
	}
	if globals.Cfg != nil && roleID == globals.Cfg.Security.SuperAdminRoleID {
		return true
	}
	role := repo.NewRoleRepo().FindByID(ctx, roleID)
	return role != nil && !role.Deleted && role.Code == "super_admin"
}
