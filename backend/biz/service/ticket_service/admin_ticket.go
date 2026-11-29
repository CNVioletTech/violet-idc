package ticket_service

import (
	"Printf/backend_template/pkg/live"
	"context"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/notify_service"
	"Printf/backend_template/biz/service/ticketattach_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// AdminListTicket 管理端工单列表
func (s *TicketService) AdminListTicket(ctx context.Context, c *app.RequestContext, req *ticket.AdminListTicketReq) (*ticket.ListTicketResp, int) {
	var resp ticket.ListTicketResp
	resp.List = []*ticket.TicketInfo{}

	repoReq := &repo.TicketFindListReq{
		Page:            req.Page,
		Limit:           req.Limit,
		Status:          req.Status,
		Priority:        req.Priority,
		AssignedAdminId: req.AssignedAdminId,
		TenantId:        req.TenantId,
		CategoryId:      req.CategoryId,
	}
	if req.Keyword != nil && *req.Keyword != "" {
		kw := *req.Keyword
		if len(kw) > 2 && kw[0] == 'T' && kw[1] == 'K' {
			repoReq.TicketNo = &kw
		} else {
			repoReq.Title = &kw
		}
	}
	res := s.ticketRepo.FindList(ctx, repoReq)
	if res == nil {
		return &resp, code.TicketSuccess
	}
	e := s.buildEnrich(ctx, res.List)
	for i := range res.List {
		resp.List = append(resp.List, toTicketInfo(&res.List[i], e, 0))
	}
	resp.Count = res.Count
	return &resp, code.TicketSuccess
}

// AdminGetTicket 管理端工单详情
func (s *TicketService) AdminGetTicket(ctx context.Context, c *app.RequestContext, req *ticket.GetTicketReq) (*ticket.GetTicketResp, int) {
	var resp ticket.GetTicketResp

	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil {
		return &resp, code.TicketNotFound
	}
	defer live.Notify(live.ModuleTickets, t.TenantId, t.Id)
	replies := s.listReplies(ctx, t.Id)
	e := s.buildEnrich(ctx, []entity.Ticket{*t})
	resp.Ticket = toTicketInfo(t, e, int32(len(replies)))
	fillBodyAttachments(ctx, resp.Ticket)
	resp.Replies = replies
	return &resp, code.TicketSuccess
}

// AdminReplyTicket 管理端回复：追加回复并置状态"已回复"；未受理时自动认领
func (s *TicketService) AdminReplyTicket(ctx context.Context, c *app.RequestContext, req *ticket.AdminReplyTicketReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil {
		return &resp, code.TicketNotFound
	}
	defer live.Notify(live.ModuleTickets, t.TenantId, t.Id)
	if t.Status == statusClosed {
		return &resp, code.TicketClosed
	}

	adminID, _ := middleware.GetAdminIDFromContext(ctx, c)
	name := ""
	if a := repo.NewAdminRepo().FindByID(ctx, adminID); a != nil {
		name = string(a.Nickname)
		if name == "" {
			name = a.Username
		}
	}
	uploader := ticketattach_service.Uploader{Type: "admin", ID: adminID}
	attIDs, att, ret := prepareAttachments(ctx, uploader, req.GetAttachments())
	if ret != code.TicketSuccess {
		return &resp, ret
	}
	reply := &entity.TicketReply{
		TicketId:    t.Id,
		ReplierType: 2,
		ReplierId:   adminID,
		ReplierName: name,
		Content:     req.GetContent(),
	}
	if att != nil {
		reply.Attachments = att
	}
	if !s.replyRepo.Create(ctx, reply) {
		return &resp, code.TicketReplyFailed
	}
	_ = ticketattach_service.Bind(ctx, uploader, t.Id, t.TenantId, reply.Id, attIDs)

	t.Status = statusReplied
	t.LastReplyAt = types.ZeroNullJsonTime(time.Now())
	if t.AssignedAdminId == 0 && adminID > 0 {
		t.AssignedAdminId = adminID // 回复即认领
	}
	if !s.ticketRepo.Update(ctx, t) {
		hlog.CtxWarnf(ctx, "admin reply ticket %d: update status failed", t.Id)
	}
	// 客户通知：工单有新回复（站内信 + 已配置的邮件/短信模板）
	notify_service.NotifyTicketReplied(ctx, t, name)
	return &resp, code.TicketSuccess
}

// AdminAssignTicket 分配受理人；待处理单转为处理中
func (s *TicketService) AdminAssignTicket(ctx context.Context, c *app.RequestContext, req *ticket.AdminAssignTicketReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil {
		return &resp, code.TicketNotFound
	}
	defer live.Notify(live.ModuleTickets, t.TenantId, t.Id)
	if t.Status == statusClosed {
		return &resp, code.TicketClosed
	}
	if repo.NewAdminRepo().FindByID(ctx, req.AdminId) == nil {
		return &resp, code.TicketAssignFailed
	}
	// 只写受理人（必要时顺带把待处理推进到处理中），不做整行回写。
	// 生成的 Update 会把读出来的每一列都写回去：用户在这中间追加了一条回复、
	// 提交了评分、或者另一个管理员改了优先级，都会被这次回写按旧值覆盖掉。
	newStatus := int16(0)
	if t.Status == statusOpen {
		newStatus = statusProcessing
	}
	if !s.ticketRepo.UpdateAssignee(ctx, t.Id, req.AdminId, newStatus) {
		return &resp, code.TicketAssignFailed
	}
	return &resp, code.TicketSuccess
}

// AdminUpdateTicket 更新状态/优先级/分类
func (s *TicketService) AdminUpdateTicket(ctx context.Context, c *app.RequestContext, req *ticket.AdminUpdateTicketReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil {
		return &resp, code.TicketNotFound
	}
	defer live.Notify(live.ModuleTickets, t.TenantId, t.Id)
	if req.Status != nil && *req.Status >= statusOpen && *req.Status <= statusClosed {
		t.Status = int16(*req.Status)
		if t.Status == statusClosed {
			t.ClosedAt = types.ZeroNullJsonTime(time.Now())
		}
	}
	if req.Priority != nil && *req.Priority >= 1 && *req.Priority <= 4 {
		t.Priority = int16(*req.Priority)
	}
	if req.CategoryId != nil && *req.CategoryId >= 0 {
		t.CategoryId = *req.CategoryId
	}
	if !s.ticketRepo.Update(ctx, t) {
		return &resp, code.TicketUpdateFailed
	}
	return &resp, code.TicketSuccess
}

// AdminCloseTicket 管理端关闭
func (s *TicketService) AdminCloseTicket(ctx context.Context, c *app.RequestContext, req *ticket.CloseTicketReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil {
		return &resp, code.TicketNotFound
	}
	defer live.Notify(live.ModuleTickets, t.TenantId, t.Id)
	if t.Status == statusClosed {
		return &resp, code.TicketClosed
	}
	t.Status = statusClosed
	t.ClosedAt = types.ZeroNullJsonTime(time.Now())
	if !s.ticketRepo.Update(ctx, t) {
		return &resp, code.TicketUpdateFailed
	}
	return &resp, code.TicketSuccess
}
