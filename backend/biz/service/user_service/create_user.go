package user_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/user"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *UserService) CreateUser(ctx context.Context, c *app.RequestContext, req *user.CreateUserReq) (*user.CommonResp, int) {
	var resp user.CommonResp

	entityData := utils.Copy[entity.User](req)

	// CreateUserReq.status 是可选字段（proto 注释写的就是"默认1正常"），不传时拷贝出来是 0。
	// 而 Create 用固定列清单 INSERT，status 一定会被写进去，数据库的 DEFAULT 1 不会生效，
	// 于是管理员建的号会落成 status=0。0 是 STATUS_UNSPECIFIED，不是任何有意义的状态，一律纠成正常。
	if entityData.Status == repo.UserStatusUnspecified {
		entityData.Status = repo.UserStatusActive
	}

	// 空密码必须拒绝，不能"就这么建一个没密码的号"。
	//
	// HashPassword("") 是能成功的（bcrypt 接受空串），于是账号建出来
	// password 字段是一个合法哈希，看起来完全正常。而 users.password 为空串
	// 在别处（OAuth-only 账号）另有含义，这里更糟：账号带着一个谁也不知道的
	// 密码存在着，只能靠管理员重置才能用——建号的人却以为建好了。
	if req.Password == "" {
		return &resp, code.InvalidRequest
	}
	// 强度校验必须在这里做一遍。用户自助改密（biz/handler/user/password.go）
	// 和注册都校验了，唯独管理员代客建号这条路没有——而这条路建出来的弱密码，
	// 账号背后同样是钱包余额和云主机控制权。
	if err := password.ValidateStrength(req.Password); err != nil {
		return &resp, code.PasswordTooWeak
	}

	// 密码必须哈希后落库：Copy 出来的是请求里的明文，直接 Create 会把明文写进 users.password。
	hashed, err := password.HashPassword(req.Password)
	if err != nil {
		hlog.CtxErrorf(ctx, "hash password failed: %v", err)
		return &resp, code.PasswordHashFailed
	}
	entityData.Password = hashed

	ok := s.userRepo.Create(ctx, entityData)
	if !ok {
		hlog.CtxErrorf(ctx, "create User failed")
		return &resp, code.CreateFailed
	}

	return &resp, code.Success
}
