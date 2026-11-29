package site_announcement_service

import (
	"Printf/backend_template/biz/model/repo"
	"sync"
)

var (
	svc  *SiteAnnouncementService
	once sync.Once
)

type SiteAnnouncementService struct {
	announcementRepo repo.AnnouncementRepo
}

func Get() *SiteAnnouncementService {
	once.Do(func() {
		svc = &SiteAnnouncementService{
			announcementRepo: repo.NewAnnouncementRepo(),
		}
	})
	return svc
}
