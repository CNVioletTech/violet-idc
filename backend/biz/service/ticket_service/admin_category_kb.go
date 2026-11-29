package ticket_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 工单分类管理 ====================

// AdminListTicketCategory 管理端分类列表（含停用）
func (s *TicketService) AdminListTicketCategory(ctx context.Context, c *app.RequestContext, req *ticket.ListTicketCategoryReq) (*ticket.ListTicketCategoryResp, int) {
	var resp ticket.ListTicketCategoryResp
	resp.List = []*ticket.TicketCategoryInfo{}

	res := s.categoryRepo.FindList(ctx, &repo.TicketCategoryFindListReq{Page: 1, Limit: 500})
	if res == nil {
		return &resp, code.TicketSuccess
	}
	for i := range res.List {
		resp.List = append(resp.List, toCategoryInfo(&res.List[i]))
	}
	return &resp, code.TicketSuccess
}

// AdminCreateTicketCategory 新建分类
func (s *TicketService) AdminCreateTicketCategory(ctx context.Context, c *app.RequestContext, req *ticket.AdminCreateTicketCategoryReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	status := int16(1)
	if req.Status != nil && *req.Status > 0 {
		status = int16(*req.Status)
	}
	ent := &entity.TicketCategory{
		Name:      req.GetName(),
		SortOrder: int(req.GetSortOrder()),
		Status:    status,
	}
	if !s.categoryRepo.Create(ctx, ent) {
		return &resp, code.TicketCategoryCreateFailed
	}
	return &resp, code.TicketSuccess
}

// AdminUpdateTicketCategory 更新分类
func (s *TicketService) AdminUpdateTicketCategory(ctx context.Context, c *app.RequestContext, req *ticket.AdminUpdateTicketCategoryReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	ent := s.categoryRepo.FindByID(ctx, req.Id)
	if ent == nil {
		return &resp, code.TicketCategoryNotFound
	}
	if req.Name != nil && *req.Name != "" {
		ent.Name = *req.Name
	}
	if req.SortOrder != nil {
		ent.SortOrder = int(*req.SortOrder)
	}
	if req.Status != nil && *req.Status > 0 {
		ent.Status = int16(*req.Status)
	}
	if !s.categoryRepo.Update(ctx, ent) {
		return &resp, code.TicketCategoryUpdateFailed
	}
	return &resp, code.TicketSuccess
}

// AdminDeleteTicketCategory 删除分类
func (s *TicketService) AdminDeleteTicketCategory(ctx context.Context, c *app.RequestContext, req *ticket.AdminDeleteTicketCategoryReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	if s.categoryRepo.FindByID(ctx, req.Id) == nil {
		return &resp, code.TicketCategoryNotFound
	}
	if !s.categoryRepo.Delete(ctx, req.Id) {
		return &resp, code.TicketCategoryDeleteFailed
	}
	return &resp, code.TicketSuccess
}

// ==================== 知识库管理 ====================

// AdminListKbArticle 管理端知识库列表（含草稿与正文）
func (s *TicketService) AdminListKbArticle(ctx context.Context, c *app.RequestContext, req *ticket.AdminListKbArticleReq) (*ticket.ListKbArticleResp, int) {
	var resp ticket.ListKbArticleResp
	resp.List = []*ticket.KbArticleInfo{}

	repoReq := &repo.KbArticleFindListReq{Page: req.Page, Limit: req.Limit, Status: req.Status}
	if req.Category != nil && *req.Category != "" {
		repoReq.Category = req.Category
	}
	if req.Keyword != nil && *req.Keyword != "" {
		repoReq.Title = req.Keyword
	}
	res := s.kbRepo.FindList(ctx, repoReq)
	if res == nil {
		return &resp, code.TicketSuccess
	}
	for i := range res.List {
		// 管理端列表保留正文，编辑草稿时无需另行拉取
		resp.List = append(resp.List, toKbInfo(&res.List[i]))
	}
	resp.Count = res.Count
	return &resp, code.TicketSuccess
}

// AdminCreateKbArticle 新建文章
func (s *TicketService) AdminCreateKbArticle(ctx context.Context, c *app.RequestContext, req *ticket.AdminCreateKbArticleReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	status := int16(2) // 默认草稿
	if req.Status != nil && *req.Status > 0 {
		status = int16(*req.Status)
	}
	ent := &entity.KbArticle{
		Category:  req.GetCategory(),
		Title:     req.GetTitle(),
		Content:   req.GetContent(),
		SortOrder: int(req.GetSortOrder()),
		Status:    status,
	}
	if !s.kbRepo.Create(ctx, ent) {
		return &resp, code.KbArticleCreateFailed
	}
	return &resp, code.TicketSuccess
}

// AdminUpdateKbArticle 更新文章
func (s *TicketService) AdminUpdateKbArticle(ctx context.Context, c *app.RequestContext, req *ticket.AdminUpdateKbArticleReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	ent := s.kbRepo.FindByID(ctx, req.Id)
	if ent == nil {
		return &resp, code.KbArticleNotFound
	}
	if req.Title != nil && *req.Title != "" {
		ent.Title = *req.Title
	}
	if req.Content != nil && *req.Content != "" {
		ent.Content = *req.Content
	}
	if req.Category != nil {
		ent.Category = *req.Category
	}
	if req.SortOrder != nil {
		ent.SortOrder = int(*req.SortOrder)
	}
	if req.Status != nil && *req.Status > 0 {
		ent.Status = int16(*req.Status)
	}
	if !s.kbRepo.Update(ctx, ent) {
		return &resp, code.KbArticleUpdateFailed
	}
	return &resp, code.TicketSuccess
}

// AdminDeleteKbArticle 删除文章
func (s *TicketService) AdminDeleteKbArticle(ctx context.Context, c *app.RequestContext, req *ticket.AdminDeleteKbArticleReq) (*ticket.CommonResp, int) {
	var resp ticket.CommonResp

	if s.kbRepo.FindByID(ctx, req.Id) == nil {
		return &resp, code.KbArticleNotFound
	}
	if !s.kbRepo.Delete(ctx, req.Id) {
		return &resp, code.KbArticleDeleteFailed
	}
	return &resp, code.TicketSuccess
}
