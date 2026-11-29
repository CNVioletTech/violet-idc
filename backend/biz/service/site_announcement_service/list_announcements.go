package site_announcement_service

import (
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/site_announcement"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
)

func (s *SiteAnnouncementService) ListAnnouncements(ctx context.Context, c *app.RequestContext, req *site_announcement.ListAnnouncementReq) (*site_announcement.ListAnnouncementResp, int) {
	if req.Lang == "" {
		req.Lang = string(c.GetHeader("Lang"))
	}
	var resp site_announcement.ListAnnouncementResp

	repoReq := utils.Copy[repo.AnnouncementFindListReq](req)

	published := int32(1)
	repoReq.Status = &published

	// 原先写的是 Limit = 9999，而仓储层的 ClampPage 会把它压到
	// postgres.MaxPageLimit（500）——超出的部分被**静默丢弃**。
	// 这个接口不带分页参数，语义就是"返回全部已发布公告"，
	// 所以按 MaxPageLimit 翻页取到取空为止。
	all := s.fetchAllAnnouncements(ctx, repoReq)

	// 如果结果为空，则无视语言，查询 zh-CN 的公告
	if len(all) == 0 {
		zh := "zh-CN"
		repoReq.Lang = &zh
		all = s.fetchAllAnnouncements(ctx, repoReq)
	}
	if len(all) == 0 {
		resp.List = []*site_announcement.AnnouncementBriefInfo{}
		return &resp, code.Success
	}
	resp.List = utils.ArrCopyPtr[site_announcement.AnnouncementBriefInfo](all)
	return &resp, code.Success
}

// fetchAllAnnouncements 按 postgres.MaxPageLimit 翻页取全量。
//
// 中途某一页失败（仓储层返回 nil）时返回已取到的部分，而不是整个丢空：
// 公告列表少几条比整块消失好。
func (s *SiteAnnouncementService) fetchAllAnnouncements(
	ctx context.Context, repoReq *repo.AnnouncementFindListReq,
) []entity.Announcement {
	const pageSize = postgres.MaxPageLimit
	var all []entity.Announcement
	for page := int32(1); page <= postgres.MaxPageNumber; page++ {
		repoReq.Page = page
		repoReq.Limit = pageSize
		result := s.announcementRepo.FindList(ctx, repoReq)
		if result == nil {
			break
		}
		all = append(all, result.List...)
		if int32(len(result.List)) < pageSize {
			break
		}
	}
	return all
}
