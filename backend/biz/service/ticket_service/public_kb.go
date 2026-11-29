package ticket_service

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ListTicketCategory 工单分类（公开，仅启用）
func (s *TicketService) ListTicketCategory(ctx context.Context, c *app.RequestContext, req *ticket.ListTicketCategoryReq) (*ticket.ListTicketCategoryResp, int) {
	var resp ticket.ListTicketCategoryResp
	resp.List = []*ticket.TicketCategoryInfo{}

	enabled := int32(1)
	res := s.categoryRepo.FindList(ctx, &repo.TicketCategoryFindListReq{Page: 1, Limit: 500, Status: &enabled})
	if res == nil {
		return &resp, code.TicketSuccess
	}
	for i := range res.List {
		resp.List = append(resp.List, toCategoryInfo(&res.List[i]))
	}
	return &resp, code.TicketSuccess
}

func toCategoryInfo(c *entity.TicketCategory) *ticket.TicketCategoryInfo {
	return &ticket.TicketCategoryInfo{
		Id:        c.Id,
		Name:      c.Name,
		SortOrder: int32(c.SortOrder),
		Status:    int32(c.Status),
	}
}

// ListKbArticle 知识库文章列表（公开，仅发布；不含正文）
func (s *TicketService) ListKbArticle(ctx context.Context, c *app.RequestContext, req *ticket.ListKbArticleReq) (*ticket.ListKbArticleResp, int) {
	var resp ticket.ListKbArticleResp
	resp.List = []*ticket.KbArticleInfo{}

	published := int32(1)
	repoReq := &repo.KbArticleFindListReq{Page: req.Page, Limit: req.Limit, Status: &published}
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
		info := toKbInfo(&res.List[i])
		info.Content = "" // 列表不返回正文
		resp.List = append(resp.List, info)
	}
	resp.Count = res.Count
	return &resp, code.TicketSuccess
}

// GetKbArticle 文章详情（公开，浏览量+1）
func (s *TicketService) GetKbArticle(ctx context.Context, c *app.RequestContext, req *ticket.GetKbArticleReq) (*ticket.GetKbArticleResp, int) {
	var resp ticket.GetKbArticleResp

	a := s.kbRepo.FindByID(ctx, req.Id)
	if a == nil || a.Status != 1 {
		return &resp, code.KbArticleNotFound
	}
	resp.Article = toKbInfo(a)

	// 浏览量自增（尽力而为，不影响响应）
	if globals.DB != nil && globals.DB.Pool != nil {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE kb_articles SET views = views + 1 WHERE id = $1`, a.Id)
		resp.Article.Views++
	}
	return &resp, code.TicketSuccess
}

func toKbInfo(a *entity.KbArticle) *ticket.KbArticleInfo {
	return &ticket.KbArticleInfo{
		Id:        a.Id,
		Category:  a.Category,
		Title:     a.Title,
		Content:   a.Content,
		Views:     int32(a.Views),
		SortOrder: int32(a.SortOrder),
		Status:    int32(a.Status),
		CreatedAt: fmtT(a.CreatedAt),
		UpdatedAt: fmtT(a.UpdatedAt),
	}
}
