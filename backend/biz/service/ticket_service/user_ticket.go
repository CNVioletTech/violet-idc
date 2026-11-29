package ticket_service

import (
	"Printf/backend_template/pkg/live"
	"context"
	"fmt"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/ticketattach_service"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 工单状态
const (
	statusOpen       = 1 // 待处理
	statusProcessing = 2 // 处理中
	statusReplied    = 3 // 已回复(待客户)
	statusClosed     = 4 // 已关闭
)

// CreateTicket 用户新建工单
func (s *TicketService) CreateTicket(ctx context.Context, c *app.RequestContext, req *ticket.CreateTicketReq) (*ticket.CreateTicketResp, int) {
	var resp ticket.CreateTicketResp

	userID, tenantID, ok := identity(ctx, c)
	defer func() { live.Notify(live.ModuleTickets, tenantID, 0) }()
	if !ok {
		return &resp, code.TicketUserIdentityMissing
	}

	priority := int16(2)
	if req.Priority != nil && *req.Priority >= 1 && *req.Priority <= 4 {
		priority = int16(*req.Priority)
	}
	uploader := ticketattach_service.Uploader{Type: "user", ID: userID, TenantID: tenantID}
	attIDs, _, ret := prepareAttachments(ctx, uploader, req.GetAttachments())
	if ret != code.TicketSuccess {
		return &resp, ret
	}

	ent := &entity.Ticket{
		TicketNo:    genTicketNo(),
		TenantId:    tenantID,
		UserId:      userID,
		CategoryId:  req.GetCategoryId(),
		Title:       req.GetTitle(),
		Content:     req.GetContent(),
		Priority:    priority,
		Status:      statusOpen,
		RelatedType: req.GetRelatedType(),
		RelatedId:   req.GetRelatedId(),
	}
	if !s.ticketRepo.Create(ctx, ent) {
		hlog.CtxErrorf(ctx, "create ticket failed, tenant=%d user=%d", tenantID, userID)
		return &resp, code.TicketCreateFailed
	}

	// Create 未回填自增ID时按工单号查一次
	created := ent
	if created.Id == 0 {
		if res := s.ticketRepo.FindList(ctx, &repo.TicketFindListReq{Page: 1, Limit: 1, TicketNo: &ent.TicketNo}); res != nil && len(res.List) > 0 {
			created = &res.List[0]
		}
	}
	resp.Id = created.Id
	resp.TicketNo = ent.TicketNo
	if len(attIDs) > 0 && created.Id > 0 {
		_ = ticketattach_service.Bind(ctx, uploader, created.Id, tenantID, 0, attIDs)
	}
	return &resp, code.TicketSuccess
}

// ListTicket 我的工单
func (s *TicketService) ListTicket(ctx context.Context, c *app.RequestContext, req *ticket.ListTicketReq) (*ticket.ListTicketResp, int) {
	var resp ticket.ListTicketResp
	resp.List = []*ticket.TicketInfo{}

	userID, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.TicketUserIdentityMissing
	}

	// 可见范围按租户角色定：owner/admin 看整个租户，受限子账号只看自己的。
	// 只按 tenant_id 过滤对子账号是不够的——工单里常带订单/发票细节甚至
	// 联系方式，同事之间不该互相可见；反过来一律叠 user_id 又会让租户
	// 管理员看不到自己团队的单。
	repoReq := &repo.TicketFindListReq{Page: req.Page, Limit: req.Limit, TenantId: &tenantID}
	if !seesWholeTenant(c) {
		repoReq.UserId = &userID
	}
	if req.Status != nil && *req.Status > 0 {
		repoReq.Status = req.Status
	}
	if req.Keyword != nil && *req.Keyword != "" {
		repoReq.Title = req.Keyword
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

// GetTicket 工单详情（含回复；校验归属）
func (s *TicketService) GetTicket(ctx context.Context, c *app.RequestContext, req *ticket.GetTicketReq) (*ticket.GetTicketResp, int) {
	var resp ticket.GetTicketResp

	userID, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.TicketUserIdentityMissing
	}
	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil || t.TenantId != tenantID || (!seesWholeTenant(c) && t.UserId != userID) {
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

// ReplyTicket 用户回复：追加回复并把状态置回"待处理"
func (s *TicketService) ReplyTicket(ctx context.Context, c *app.RequestContext, req *ticket.ReplyTicketReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	userID, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.TicketUserIdentityMissing
	}
	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil || t.TenantId != tenantID || (!seesWholeTenant(c) && t.UserId != userID) {
		return &resp, code.TicketNotFound
	}
	defer live.Notify(live.ModuleTickets, t.TenantId, t.Id)
	if t.Status == statusClosed {
		return &resp, code.TicketClosed
	}

	uploader := ticketattach_service.Uploader{Type: "user", ID: userID, TenantID: tenantID}
	attIDs, att, ret := prepareAttachments(ctx, uploader, req.GetAttachments())
	if ret != code.TicketSuccess {
		return &resp, ret
	}
	name, _ := middleware.GetUsernameFromClaims(ctx, c)
	reply := &entity.TicketReply{
		TicketId:    t.Id,
		ReplierType: 1,
		ReplierId:   userID,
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

	t.Status = statusOpen
	t.LastReplyAt = types.ZeroNullJsonTime(time.Now())
	if !s.ticketRepo.Update(ctx, t) {
		hlog.CtxWarnf(ctx, "reply ticket %d: update status failed", t.Id)
	}
	return &resp, code.TicketSuccess
}

// CloseTicket 用户关闭自己的工单
func (s *TicketService) CloseTicket(ctx context.Context, c *app.RequestContext, req *ticket.CloseTicketReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	userID, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.TicketUserIdentityMissing
	}
	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil || t.TenantId != tenantID || (!seesWholeTenant(c) && t.UserId != userID) {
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

// RateTicket 评价已关闭工单（一次性）
func (s *TicketService) RateTicket(ctx context.Context, c *app.RequestContext, req *ticket.RateTicketReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	userID, tenantID, ok := identity(ctx, c)
	if !ok {
		return &resp, code.TicketUserIdentityMissing
	}
	t := s.ticketRepo.FindByID(ctx, req.Id)
	if t == nil || t.TenantId != tenantID || (!seesWholeTenant(c) && t.UserId != userID) {
		return &resp, code.TicketNotFound
	}
	defer live.Notify(live.ModuleTickets, t.TenantId, t.Id)
	if t.Status != statusClosed {
		return &resp, code.TicketNotClosed
	}
	if t.Rating > 0 {
		return &resp, code.TicketRated
	}
	t.Rating = int16(req.Rating)
	if !s.ticketRepo.Update(ctx, t) {
		return &resp, code.TicketUpdateFailed
	}
	return &resp, code.TicketSuccess
}

// CreateInternalTicket 由平台内部流程（如流失风险回访）代客户建单。
// 与用户自助建单的区别：无需请求上下文身份，由调用方显式给定租户与用户，
// 且默认高优先级、直接进入处理中，便于客服立刻跟进。
func (s *TicketService) CreateInternalTicket(ctx context.Context, tenantID, userID int64, title, content string) (int64, string, error) {
	defer live.Notify(live.ModuleTickets, tenantID, 0)
	ent := &entity.Ticket{
		TicketNo:    genTicketNo(),
		TenantId:    tenantID,
		UserId:      userID,
		Title:       title,
		Content:     content,
		Priority:    3, // 高
		Status:      statusProcessing,
		RelatedType: "health",
	}
	if !s.ticketRepo.Create(ctx, ent) {
		return 0, "", fmt.Errorf("create internal ticket failed")
	}
	created := ent
	if created.Id == 0 {
		if res := s.ticketRepo.FindList(ctx, &repo.TicketFindListReq{Page: 1, Limit: 1, TicketNo: &ent.TicketNo}); res != nil && len(res.List) > 0 {
			created = &res.List[0]
		}
	}
	return created.Id, ent.TicketNo, nil
}
