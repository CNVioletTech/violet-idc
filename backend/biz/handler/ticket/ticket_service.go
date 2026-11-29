package ticket

import (
	"Printf/backend_template/biz/model/hertz/ticket"
	"Printf/backend_template/biz/service/ticket_service"
	"Printf/backend_template/biz/utils"
	"context"

	_ "Printf/backend_template/biz/service"

	"github.com/cloudwego/hertz/pkg/app"
)

// CreateTicket .
// @Summary CreateTicket
// @Description // CreateTicket .
// @router /api/v1/tickets [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param req body ticket.CreateTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CreateTicketResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CreateTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.CreateTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().CreateTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListTicket .
// @Summary ListTicket
// @Description // ListTicket .
// @router /api/v1/tickets [GET]
// @Tags ticket
// @Produce json
// @Param req query ticket.ListTicketReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.ListTicketResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.ListTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().ListTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetTicket .
// @Summary GetTicket
// @Description // GetTicket .
// @router /api/v1/tickets/:id [GET]
// @Tags ticket
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query ticket.GetTicketReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.GetTicketResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.GetTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().GetTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ReplyTicket .
// @Summary ReplyTicket
// @Description // ReplyTicket .
// @router /api/v1/tickets/:id/reply [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.ReplyTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ReplyTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.ReplyTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().ReplyTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// CloseTicket .
// @Summary CloseTicket
// @Description // CloseTicket .
// @router /api/v1/tickets/:id/close [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.CloseTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func CloseTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.CloseTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().CloseTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// RateTicket .
// @Summary RateTicket
// @Description // RateTicket .
// @router /api/v1/tickets/:id/rate [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.RateTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func RateTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.RateTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().RateTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListTicketCategory .
// @Summary ListTicketCategory
// @Description // ListTicketCategory .
// @router /api/v1/ticket-categories [GET]
// @Tags ticket
// @Produce json
// @Param req query ticket.ListTicketCategoryReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.ListTicketCategoryResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListTicketCategory(ctx context.Context, c *app.RequestContext) {
	var req ticket.ListTicketCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().ListTicketCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// ListKbArticle .
// @Summary ListKbArticle
// @Description // ListKbArticle .
// @router /api/v1/kb/articles [GET]
// @Tags ticket
// @Produce json
// @Param req query ticket.ListKbArticleReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.ListKbArticleResp} "成功返回分页列表"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func ListKbArticle(ctx context.Context, c *app.RequestContext) {
	var req ticket.ListKbArticleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().ListKbArticle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// GetKbArticle .
// @Summary GetKbArticle
// @Description // GetKbArticle .
// @router /api/v1/kb/articles/:id [GET]
// @Tags ticket
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query ticket.GetKbArticleReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.GetKbArticleResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func GetKbArticle(ctx context.Context, c *app.RequestContext) {
	var req ticket.GetKbArticleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().GetKbArticle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListTicket .
// @Summary AdminListTicket
// @Description // AdminListTicket .
// @router /api/v1/admin/tickets [GET]
// @Tags ticket
// @Produce json
// @Param req query ticket.AdminListTicketReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.ListTicketResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminListTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminListTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminGetTicket .
// @Summary AdminGetTicket
// @Description // AdminGetTicket .
// @router /api/v1/admin/tickets/:id [GET]
// @Tags ticket
// @Produce json
// @Param id path integer true "资源ID"
// @Param req query ticket.GetTicketReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.GetTicketResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminGetTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.GetTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminGetTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminReplyTicket .
// @Summary AdminReplyTicket
// @Description // AdminReplyTicket .
// @router /api/v1/admin/tickets/:id/reply [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.AdminReplyTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminReplyTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminReplyTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminReplyTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminAssignTicket .
// @Summary AdminAssignTicket
// @Description // AdminAssignTicket .
// @router /api/v1/admin/tickets/:id/assign [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.AdminAssignTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminAssignTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminAssignTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminAssignTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminUpdateTicket .
// @Summary AdminUpdateTicket
// @Description // AdminUpdateTicket .
// @router /api/v1/admin/tickets/:id [PUT]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.AdminUpdateTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUpdateTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminUpdateTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminUpdateTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminCloseTicket .
// @Summary AdminCloseTicket
// @Description // AdminCloseTicket .
// @router /api/v1/admin/tickets/:id/close [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.CloseTicketReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminCloseTicket(ctx context.Context, c *app.RequestContext) {
	var req ticket.CloseTicketReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminCloseTicket(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListTicketCategory .
// @Summary AdminListTicketCategory
// @Description // AdminListTicketCategory .
// @router /api/v1/admin/ticket-categories [GET]
// @Tags ticket
// @Produce json
// @Param req query ticket.ListTicketCategoryReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.ListTicketCategoryResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListTicketCategory(ctx context.Context, c *app.RequestContext) {
	var req ticket.ListTicketCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminListTicketCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminCreateTicketCategory .
// @Summary AdminCreateTicketCategory
// @Description // AdminCreateTicketCategory .
// @router /api/v1/admin/ticket-categories [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param req body ticket.AdminCreateTicketCategoryReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminCreateTicketCategory(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminCreateTicketCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminCreateTicketCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminUpdateTicketCategory .
// @Summary AdminUpdateTicketCategory
// @Description // AdminUpdateTicketCategory .
// @router /api/v1/admin/ticket-categories/:id [PUT]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.AdminUpdateTicketCategoryReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUpdateTicketCategory(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminUpdateTicketCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminUpdateTicketCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminDeleteTicketCategory .
// @Summary AdminDeleteTicketCategory
// @Description // AdminDeleteTicketCategory .
// @router /api/v1/admin/ticket-categories/:id [DELETE]
// @Tags ticket
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.AdminDeleteTicketCategoryReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminDeleteTicketCategory(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminDeleteTicketCategoryReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminDeleteTicketCategory(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminListKbArticle .
// @Summary AdminListKbArticle
// @Description // AdminListKbArticle .
// @router /api/v1/admin/kb/articles [GET]
// @Tags ticket
// @Produce json
// @Param req query ticket.AdminListKbArticleReq true "查询参数"
// @Success 200 {object} utils.ApiResult{data=ticket.ListKbArticleResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminListKbArticle(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminListKbArticleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminListKbArticle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminCreateKbArticle .
// @Summary AdminCreateKbArticle
// @Description // AdminCreateKbArticle .
// @router /api/v1/admin/kb/articles [POST]
// @Tags ticket
// @Accept json
// @Produce json
// @Param req body ticket.AdminCreateKbArticleReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminCreateKbArticle(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminCreateKbArticleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminCreateKbArticle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminUpdateKbArticle .
// @Summary AdminUpdateKbArticle
// @Description // AdminUpdateKbArticle .
// @router /api/v1/admin/kb/articles/:id [PUT]
// @Tags ticket
// @Accept json
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.AdminUpdateKbArticleReq true "请求体参数"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminUpdateKbArticle(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminUpdateKbArticleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminUpdateKbArticle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}

// AdminDeleteKbArticle .
// @Summary AdminDeleteKbArticle
// @Description // AdminDeleteKbArticle .
// @router /api/v1/admin/kb/articles/:id [DELETE]
// @Tags ticket
// @Produce json
// @Param id path integer true "资源ID"
// @Param req body ticket.AdminDeleteKbArticleReq false "请求体参数（可选）"
// @Success 200 {object} utils.ApiResult{data=ticket.CommonResp} "成功返回"
// @Failure 400 {object} utils.ApiResult "请求参数错误"
func AdminDeleteKbArticle(ctx context.Context, c *app.RequestContext) {
	var req ticket.AdminDeleteKbArticleReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}

	resp, code := ticket_service.Get().AdminDeleteKbArticle(ctx, c, &req)
	utils.Ok(ctx, c, code, resp)
}
