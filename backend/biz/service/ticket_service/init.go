package ticket_service

import (
	"sync"

	"Printf/backend_template/biz/model/repo"
)

var (
	svc  *TicketService
	once sync.Once
)

type TicketService struct {
	ticketRepo   repo.TicketRepo
	replyRepo    repo.TicketReplyRepo
	categoryRepo repo.TicketCategoryRepo
	kbRepo       repo.KbArticleRepo
}

func Get() *TicketService {
	once.Do(func() {
		svc = &TicketService{
			ticketRepo:   repo.NewTicketRepo(),
			replyRepo:    repo.NewTicketReplyRepo(),
			categoryRepo: repo.NewTicketCategoryRepo(),
			kbRepo:       repo.NewKbArticleRepo(),
		}
	})
	return svc
}
