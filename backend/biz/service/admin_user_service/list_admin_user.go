package admin_user_service

import (
	"Printf/backend_template/biz/model/hertz/admin_user"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *AdminUserService) ListAdminUser(ctx context.Context, c *app.RequestContext, req *admin_user.ListAdminUserReq) (*admin_user.ListAdminUserResp, int) {
	var resp admin_user.ListAdminUserResp

	// Build query parameters from request
	repoReq := utils.Copy[repo.UserFindListReq](req)

	// Query database
	result := s.userRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*admin_user.UserInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	// Convert entity list to response list
	resp.List = make([]*admin_user.UserInfo, len(result.List))
	for i, user := range result.List {
		avatar := string(user.Avatar)
		lastLoginIp := string(user.LastLoginIp)
		lastLoginAt := user.LastLoginAt.ToTime().Format("2006-01-02 15:04:05")
		resp.List[i] = &admin_user.UserInfo{
			UserId:      user.Id,
			Username:    user.Username,
			Nickname:    string(user.Nickname),
			Avatar:      &avatar,
			LastLoginIp: &lastLoginIp,
			LastLoginAt: &lastLoginAt,
			Deleted:     false,
			CreateTime:  user.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
			UpdateTime:  user.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
		}
	}
	resp.Count = result.Count
	return &resp, code.Success
}
