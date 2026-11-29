// Package announcement 网站公告接口。
// 手写路由，见 internal/app/common_routes.go 注册。
//
// 公开侧包装 biz/service/site_announcement_service（此前服务已写好但从未接路由，
// 租户/官网一直无公告可看）；管理侧为薄层 CRUD，直接走 repo。
// 与 /admin/messages（管理端站内公告，铃铛）是两套：这里的 announcements
// 面向站外/租户公开展示（版本发布、维护通知等），支持多语言与草稿状态。
package announcement

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/site_announcement"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/site_announcement_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// ==================== 公开侧（无鉴权） ====================

// PublicList GET /v1/announcements 已发布公告列表（lang 缺省取 Lang 头，兜底 zh-CN）
func PublicList(ctx context.Context, c *app.RequestContext) {
	var req site_announcement.ListAnnouncementReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	resp, ret := site_announcement_service.Get().ListAnnouncements(ctx, c, &req)
	utils.Ok(ctx, c, ret, resp)
}

// PublicGet GET /v1/announcements/:id 公告详情（草稿在 service 层按不存在处理）
func PublicGet(ctx context.Context, c *app.RequestContext) {
	var req site_announcement.GetAnnouncementReq
	if err := c.BindAndValidate(&req); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	info, ret := site_announcement_service.Get().GetAnnouncement(ctx, c, &req)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, ret, info)
}

// ==================== 管理侧（AdminJWTAuth） ====================

// AdminList GET /v1/admin/announcements?status=&lang=&title=&page=&limit=
// 管理端列表：与公开侧不同，草稿一并返回，用于编辑
func AdminList(ctx context.Context, c *app.RequestContext) {
	page, _ := strconv.Atoi(c.Query("page"))
	limit, _ := strconv.Atoi(c.Query("limit"))
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 200 {
		limit = 20
	}
	req := &repo.AnnouncementFindListReq{Page: int32(page), Limit: int32(limit)} //nolint:gosec
	if v := c.Query("status"); v != "" {
		if n, err := strconv.Atoi(v); err == nil {
			s := int32(n) //nolint:gosec
			req.Status = &s
		}
	}
	if v := c.Query("title"); v != "" {
		req.Title = &v
	}
	if v := c.Query("lang"); v != "" {
		req.Lang = &v
	}
	if v := c.Query("category"); v != "" {
		req.Category = &v
	}
	res := repo.NewAnnouncementRepo().FindList(ctx, req)
	utils.SuccessPage(ctx, c, code.Success, res.Count, res.List)
}

// saveBody 创建/更新公告请求体
type saveBody struct {
	Title    string `json:"title"`
	Version  string `json:"version"`
	Content  string `json:"content"`
	Link     string `json:"link"`
	Lang     string `json:"lang"`
	Category string `json:"category"`
	// 状态: 1已发布 2草稿（与表约定一致）
	Status int16 `json:"status"`
}

func (b *saveBody) normalize() bool {
	b.Title = strings.TrimSpace(b.Title)
	b.Content = strings.TrimSpace(b.Content)
	if b.Lang == "" {
		b.Lang = "zh-CN"
	}
	if b.Status != 1 {
		b.Status = 2
	}
	return b.Title != "" && b.Content != ""
}

// AdminCreate POST /v1/admin/announcements
func AdminCreate(ctx context.Context, c *app.RequestContext) {
	var b saveBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if !b.normalize() {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	row := &entity.Announcement{
		Title:    b.Title,
		Version:  b.Version,
		Content:  b.Content,
		Link:     zeronull.Text(b.Link),
		Lang:     b.Lang,
		Category: b.Category,
		Status:   b.Status,
	}
	if b.Status == 1 {
		row.PublishedAt = types.ZeroNullJsonTime(time.Now())
	}
	if !repo.NewAnnouncementRepo().Create(ctx, row) {
		utils.Error(ctx, c, code.CreateFailed)
		return
	}
	// 生成的 repo.Create 不回填自增 ID，row.Id 恒为 0，别把它当真实 ID 返回
	utils.Ok(ctx, c, code.Success, nil)
}

// AdminUpdate PUT /v1/admin/announcements/:id
func AdminUpdate(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	var b saveBody
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		utils.BadRequest(ctx, c, err)
		return
	}
	if !b.normalize() {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	r := repo.NewAnnouncementRepo()
	row := r.FindByID(ctx, id)
	if row == nil {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	row.Title = b.Title
	row.Version = b.Version
	row.Content = b.Content
	row.Link = zeronull.Text(b.Link)
	row.Lang = b.Lang
	row.Category = b.Category
	// 首次发布时补 published_at；再次编辑已发布公告不刷新发布时间
	if b.Status == 1 && row.Status != 1 {
		row.PublishedAt = types.ZeroNullJsonTime(time.Now())
	}
	row.Status = b.Status
	if !r.Update(ctx, row) {
		utils.Error(ctx, c, code.UpdateFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, row)
}

// AdminDelete DELETE /v1/admin/announcements/:id（软删）
func AdminDelete(ctx context.Context, c *app.RequestContext) {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	if id <= 0 {
		utils.Error(ctx, c, code.NotFound)
		return
	}
	if !repo.NewAnnouncementRepo().Delete(ctx, id) {
		utils.Error(ctx, c, code.DeleteFailed)
		return
	}
	utils.Ok(ctx, c, code.Success, nil)
}
