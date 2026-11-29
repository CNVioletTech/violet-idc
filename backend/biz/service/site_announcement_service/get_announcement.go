package site_announcement_service

import (
	"Printf/backend_template/biz/model/hertz/site_announcement"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"context"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

func (s *SiteAnnouncementService) GetAnnouncement(ctx context.Context, c *app.RequestContext, req *site_announcement.GetAnnouncementReq) (*site_announcement.AnnouncementInfo, int) {
	result := s.announcementRepo.FindByID(ctx, req.Id)
	if result == nil {
		hlog.CtxWarnf(ctx, "Announcement not found, id=%v", req.Id)
		return nil, code.NotFound
	}
	// 本服务是公开口径（官网/租户侧），草稿一律当不存在；管理端编辑走 admin CRUD
	if result.Status != 1 {
		return nil, code.NotFound
	}

	return utils.Copy[site_announcement.AnnouncementInfo](result), code.Success
}
