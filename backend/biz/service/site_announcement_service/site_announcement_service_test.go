package site_announcement_service

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/app"

	"Printf/backend_template/biz/model/hertz/site_announcement"
)

func TestSiteAnnouncementService_ListAnnouncements(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &site_announcement.ListAnnouncementReq{}
	resp, code := s.ListAnnouncements(ctx, c, req)
	_ = resp
	_ = code
}

func TestSiteAnnouncementService_GetAnnouncement(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	c := app.NewContext(1)
	s := Get()
	req := &site_announcement.GetAnnouncementReq{}
	resp, code := s.GetAnnouncement(ctx, c, req)
	_ = resp
	_ = code
}
