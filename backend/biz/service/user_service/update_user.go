package user_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/user"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *UserService) UpdateUser(ctx context.Context, c *app.RequestContext, req *user.UpdateUserReq) (*user.CommonResp, int) {
	var resp user.CommonResp

	existing := s.userRepo.FindByID(ctx, req.Id)
	if existing == nil {
		hlog.CtxWarnf(ctx, "User not found for update, id=%v", req.Id)
		return &resp, code.NotFound
	}

	// CopyInto 会把 req.Password（明文，且可能是指向空串的指针）直接盖到实体上，
	// 先记住库里已有的哈希，拷完再按情况还原/重算。
	oldPassword := existing.Password
	_, wasBlocked := middleware.BlockedLoginStatus(existing.Status)

	utils.CopyInto(existing, req)

	// 未传或传空串都视为"不修改密码"，只有真正给了新密码才重新哈希。
	if req.Password == nil || *req.Password == "" {
		existing.Password = oldPassword
	} else {
		// 管理员代客改密同样要过强度校验：不校验的话，"重置成 123456 让客户自己改"
		// 这种操作会一路畅通，而客户往往就不改了。
		if err := password.ValidateStrength(*req.Password); err != nil {
			return &resp, code.PasswordTooWeak
		}
		hashed, err := password.HashPassword(*req.Password)
		if err != nil {
			hlog.CtxErrorf(ctx, "hash password failed, id=%v: %v", req.Id, err)
			return &resp, code.PasswordHashFailed
		}
		existing.Password = hashed
	}

	ok := s.userRepo.Update(ctx, existing)
	if !ok {
		hlog.CtxErrorf(ctx, "update User failed, id=%v", req.Id)
		return &resp, code.UpdateFailed
	}

	// 禁用 / 锁定（status 3 / 4）原先只拦登录和刷新，客户手上已签出的令牌照样能用到过期。
	// 代客改密同理。两者都让此前签发的全部令牌立刻失效（与后台强制下线同一套）。
	// 租户冻结不在这里，也不踢人：冻结的客户要能登录看账单、充值解冻（见 middleware/tenant_guard.go）。
	if _, blocked := middleware.BlockedLoginStatus(existing.Status); blocked && !wasBlocked {
		middleware.MarkForceLogout(ctx, middleware.SubjectUser, existing.Id)
	} else if req.Password != nil && *req.Password != "" {
		middleware.MarkPasswordChanged(ctx, middleware.SubjectUser, existing.Id)
	}

	return &resp, code.Success
}
