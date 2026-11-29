// Package ticketattach 工单附件的 HTTP 薄层（路由见 internal/app/console_modules.go）。
package ticketattach

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/ticketattach_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
)

// AdminTicketViewAuthority 管理员下载附件除了本接口的权限点，还得能看工单详情。
const AdminTicketViewAuthority = "admin:tickets::get"

func idParam(c *app.RequestContext) int64 {
	id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
	return id
}

func userViewer(ctx context.Context, c *app.RequestContext) ticketattach_service.UserViewer {
	uid, _ := middleware.GetUserIDFromClaims(ctx, c)
	return ticketattach_service.UserViewer{
		TenantID: middleware.TenantIDFromRequest(c), UserID: uid,
		SeesWholeTenant: middleware.TenantRoleIsManager(middleware.TenantRoleFromRequest(c)),
	}
}

func adminID(ctx context.Context, c *app.RequestContext) int64 {
	id, _ := middleware.GetAdminIDFromContext(ctx, c)
	return id
}

// Upload POST /api/v1/ticket-attachments （multipart，字段名 file）
func Upload(ctx context.Context, c *app.RequestContext) {
	uid, _ := middleware.GetUserIDFromClaims(ctx, c)
	upload(ctx, c, ticketattach_service.Uploader{Type: "user", ID: uid, TenantID: middleware.TenantIDFromRequest(c)})
}

// AdminUpload POST /api/v1/admin/ticket-attachments
func AdminUpload(ctx context.Context, c *app.RequestContext) {
	upload(ctx, c, ticketattach_service.Uploader{Type: "admin", ID: adminID(ctx, c)})
}

func upload(ctx context.Context, c *app.RequestContext, up ticketattach_service.Uploader) {
	fh, err := c.FormFile("file")
	if err != nil {
		utils.Error(ctx, c, code.TicketAttachmentMissing)
		return
	}
	m, ret := ticketattach_service.Upload(ctx, up, fh)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	utils.Ok(ctx, c, code.Success, m)
}

// Policy GET /api/v1/ticket-attachments/policy（管理端同名接口同一份数据）
func Policy(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, ticketattach_service.CurrentPolicy(ctx))
}

// Download GET /api/v1/ticket-attachments/:id
func Download(ctx context.Context, c *app.RequestContext) {
	a, ret := ticketattach_service.CheckUser(ctx, userViewer(ctx, c), idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	stream(ctx, c, a)
}

// Link GET /api/v1/ticket-attachments/:id/link —— 现签一个 5 分钟有效的下载地址（<img> 预览用）
func Link(ctx context.Context, c *app.RequestContext) {
	a, ret := ticketattach_service.CheckUser(ctx, userViewer(ctx, c), idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	link(ctx, c, a)
}

// AdminDownload GET /api/v1/admin/ticket-attachments/:id
func AdminDownload(ctx context.Context, c *app.RequestContext) {
	a, ok := adminCheck(ctx, c)
	if !ok {
		return
	}
	stream(ctx, c, a)
}

// AdminLink GET /api/v1/admin/ticket-attachments/:id/link
func AdminLink(ctx context.Context, c *app.RequestContext) {
	a, ok := adminCheck(ctx, c)
	if !ok {
		return
	}
	link(ctx, c, a)
}

func adminCheck(ctx context.Context, c *app.RequestContext) (*entity.TicketAttachment, bool) {
	if !middleware.AdminCan(ctx, c, AdminTicketViewAuthority) {
		utils.Error(ctx, c, code.TicketAttachmentNotFound)
		return nil, false
	}
	a, ret := ticketattach_service.CheckAdmin(ctx, adminID(ctx, c), idParam(c))
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return nil, false
	}
	return a, true
}

func link(ctx context.Context, c *app.RequestContext, a *entity.TicketAttachment) {
	token, exp := ticketattach_service.SignLink(a.Id, time.Now())
	utils.Ok(ctx, c, code.Success, map[string]any{
		"url":        "/api/v1/ticket-files/" + token,
		"expires_at": exp.Local().Format("2006-01-02 15:04:05"),
	})
}

// File GET /api/v1/ticket-files/:token —— 短链下载（不要登录态，令牌即凭据，5 分钟过期）
func File(ctx context.Context, c *app.RequestContext) {
	id, err := ticketattach_service.VerifyLink(c.Param("token"), time.Now())
	if err != nil {
		utils.Error(ctx, c, code.TicketAttachmentLinkExpired)
		return
	}
	a, ret := ticketattach_service.LoadByID(ctx, id)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	stream(ctx, c, a)
}

// stream 把附件发给浏览器：类型用服务端认定的 MIME，图片 inline（能直接预览），
// 其余 attachment；nosniff + 不缓存到共享缓存。
func stream(ctx context.Context, c *app.RequestContext, a *entity.TicketAttachment) {
	r, ret := ticketattach_service.Open(ctx, a)
	if ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	disp := "attachment"
	if a.Kind == "image" {
		disp = "inline"
	}
	ascii := strings.Map(func(ch rune) rune {
		if ch < 0x20 || ch > 0x7e || ch == '"' || ch == '\\' {
			return '_'
		}
		return ch
	}, a.FileName)
	c.Response.Header.Set("Content-Type", a.Mime)
	c.Response.Header.Set("Content-Disposition", disp+`; filename="`+ascii+`"; filename*=UTF-8''`+url.PathEscape(a.FileName))
	c.Response.Header.Set("X-Content-Type-Options", "nosniff")
	c.Response.Header.Set("Cache-Control", "private, no-store")
	c.SetStatusCode(200)
	size := int(a.Size)
	if size <= 0 {
		size = -1
	}
	c.Response.SetBodyStream(r, size) // 写完后由 Hertz Close（r 实现了 io.Closer）
}

// AdminGetSettings GET /api/v1/admin/ticket-attachments/settings
func AdminGetSettings(ctx context.Context, c *app.RequestContext) {
	p := ticketattach_service.CurrentPolicy(ctx)
	utils.Ok(ctx, c, code.Success, map[string]any{"max_size_mb": p.MaxSizeMB, "max_count": p.MaxCount, "effective_max_size_bytes": p.MaxSizeBytes})
}

// AdminSaveSettings PUT /api/v1/admin/ticket-attachments/settings {max_size_mb, max_count}
func AdminSaveSettings(ctx context.Context, c *app.RequestContext) {
	var s ticketattach_service.Settings
	if body := c.Request.Body(); len(body) > 0 && sonic.Unmarshal(body, &s) != nil {
		utils.Error(ctx, c, code.InvalidRequest)
		return
	}
	if ret := ticketattach_service.SaveSettings(ctx, s); ret != code.Success {
		utils.Error(ctx, c, ret)
		return
	}
	AdminGetSettings(ctx, c)
}
