package user_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/user"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"
	"strings"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *UserService) ListUser(ctx context.Context, c *app.RequestContext, req *user.ListUserReq) (*user.ListUserResp, int) {
	var resp user.ListUserResp

	// users.username / phone / email 上有唯一索引，代码生成器因此把它们排除出了
	// UserFindListReq，只生成了 FindByXxx。utils.Copy 按字段名拷贝，名字对不上就
	// 静默丢弃，于是这三个筛选参数被无声忽略、返回全量数据。传了就改走精确查询。
	if hasUniqueFilter(req) {
		return s.listUserByUnique(ctx, req), code.Success
	}

	repoReq := utils.Copy[repo.UserFindListReq](req)

	result := s.userRepo.FindList(ctx, repoReq)
	if result == nil {
		resp.List = []*user.UserInfo{}
		resp.Count = 0
		return &resp, code.Success
	}

	resp.List = utils.ArrCopyPtr[user.UserInfo](result.List)
	resp.Count = result.Count
	return &resp, code.Success
}

// hasUniqueFilter 是否传了唯一列筛选。空串按"没传"处理，与 FindList 对字符串
// 条件的判定一致；否则 username= 会命中历史脏数据里用户名为空的账号。
func hasUniqueFilter(req *user.ListUserReq) bool {
	return strings.TrimSpace(req.GetUsername()) != "" ||
		strings.TrimSpace(req.GetPhone()) != "" ||
		strings.TrimSpace(req.GetEmail()) != ""
}

// listUserByUnique 按唯一列精确查询，结果最多一条。
// 与其它筛选条件是 AND 关系：多个唯一列同时传时必须指向同一个人，
// 且命中的用户还要满足 status/permission/level/nickname/real_name 等条件，
// 否则返回空集 —— 不能因为唯一列命中就无视其它条件。
func (s *UserService) listUserByUnique(ctx context.Context, req *user.ListUserReq) *user.ListUserResp {
	resp := &user.ListUserResp{List: []*user.UserInfo{}, Count: 0}

	lookups := []struct {
		value string
		find  func(context.Context, string) *entity.User
	}{
		{strings.TrimSpace(req.GetUsername()), s.userRepo.FindByUsername},
		{strings.TrimSpace(req.GetPhone()), s.userRepo.FindByPhone},
		{strings.TrimSpace(req.GetEmail()), s.userRepo.FindByEmail},
	}

	var found *entity.User
	for _, lookup := range lookups {
		if lookup.value == "" {
			continue
		}
		hit := lookup.find(ctx, lookup.value)
		if hit == nil || (found != nil && found.Id != hit.Id) {
			return resp
		}
		found = hit
	}
	if found == nil || !matchListFilters(found, req) {
		return resp
	}

	resp.Count = 1
	// 命中只有一条，第 2 页起返回空列表但保留 count，与分页语义一致
	if req.GetPage() > 1 {
		return resp
	}
	resp.List = []*user.UserInfo{utils.Copy[user.UserInfo](found)}
	return resp
}

// matchListFilters 复核 FindList 中实际生效的那几个条件。
// 这里在内存里比对，语义要与 user_repo.gen.go 的 SQL 对齐：
// 数值列是等值，昵称/真实姓名是 ILIKE '%x%'（大小写不敏感的子串）。
func matchListFilters(u *entity.User, req *user.ListUserReq) bool {
	if req.Status != nil && int32(u.Status) != *req.Status {
		return false
	}
	if req.Permission != nil && int32(u.Permission) != *req.Permission {
		return false
	}
	if req.Level != nil && int32(u.Level) != *req.Level {
		return false
	}
	if v := req.GetNickname(); v != "" && !containsFold(string(u.Nickname), v) {
		return false
	}
	if v := req.GetRealName(); v != "" && !containsFold(string(u.RealName), v) {
		return false
	}
	return true
}

func containsFold(s, substr string) bool {
	return strings.Contains(strings.ToLower(s), strings.ToLower(substr))
}
