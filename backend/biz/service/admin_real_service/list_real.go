package admin_real_service

import (
	"context"

	"Printf/backend_template/biz/model/hertz/admin_real"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListReal 实名记录列表（审核台）。只回姓名与状态，不下发身份证密文；
// 明文需走 GetUserKyc 单查接口。
func (s *AdminRealService) ListReal(ctx context.Context, c *app.RequestContext, req *admin_real.ListRealReq) (*admin_real.ListRealResp, int) {
	resp := &admin_real.ListRealResp{List: []*admin_real.RealInfo{}}

	repoReq := &repo.RealFindListReq{
		Page:    req.GetPage(),
		Limit:   req.GetLimit(),
		RName:   req.RName,
		RStatus: req.RStatus,
		RUserId: req.RUserId,
	}
	if repoReq.Page <= 0 {
		repoReq.Page = 1
	}
	if repoReq.Limit <= 0 {
		repoReq.Limit = 20
	}

	result := s.realRepo.FindList(ctx, repoReq)
	if result == nil {
		return resp, code.Success
	}

	// 批量补用户名，避免逐行查询
	userIDs := make([]int64, 0, len(result.List))
	for i := range result.List {
		userIDs = append(userIDs, result.List[i].RUserId)
	}
	nameByID := make(map[int64]string, len(userIDs))
	for _, u := range s.userRepo.FindByIDs(ctx, userIDs) {
		nameByID[u.Id] = u.Username
	}

	for i := range result.List {
		r := &result.List[i]
		resp.List = append(resp.List, &admin_real.RealInfo{
			RId:       r.RId,
			RUserId:   r.RUserId,
			Username:  nameByID[r.RUserId],
			RName:     r.RName,
			RTimes:    int32(r.RTimes),
			RStatus:   r.RStatus,
			CreatedAt: r.CreatedAt.ToTime().Format("2006-01-02 15:04:05"),
			UpdatedAt: r.UpdatedAt.ToTime().Format("2006-01-02 15:04:05"),
		})
	}
	resp.Count = result.Count
	return resp, code.Success
}
