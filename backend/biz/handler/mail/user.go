package mail

import (
	"context"
	"strings"

	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/mail_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 访客（JWTAuthOptional） ====================

// Editions GET /api/v1/mail/editions 在售版本与价格 + 购买须知
func Editions(ctx context.Context, c *app.RequestContext) {
	utils.Ok(ctx, c, code.Success, mail_service.PublicEditions(ctx))
}

// Quote GET /api/v1/mail/quote?edition_id=&users=&years= 新购报价
func Quote(ctx context.Context, c *app.RequestContext) {
	v, e := mail_service.QuoteCreate(ctx, qInt64(c, "edition_id"), qInt(c, "users"), qInt(c, "years"))
	reply(ctx, c, v, e)
}

// ==================== 客户端（JWTAuth + TenantResolver） ====================

// Overview GET /api/v1/mail/overview
func Overview(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	utils.Ok(ctx, c, code.Success, mail_service.GetOverview(ctx, tid))
}

type cartItemReq struct {
	EditionID int64  `json:"edition_id"`
	Users     int    `json:"users"`
	Years     int    `json:"years"`
	Domain    string `json:"domain"`
}

// AddToCart POST /api/v1/mail/cart {"items":[{"edition_id":3,"users":5,"years":1,"domain":""}]}
func AddToCart(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		Items []cartItemReq `json:"items"`
		cartItemReq
	}
	if !bind(ctx, c, &req) {
		return
	}
	if len(req.Items) == 0 && req.EditionID > 0 {
		req.Items = []cartItemReq{req.cartItemReq}
	}
	if len(req.Items) == 0 {
		utils.Error(ctx, c, code.MailInvalidRequest)
		return
	}
	items := make([]cart_service.ExtAddItem, 0, len(req.Items))
	for _, it := range req.Items {
		items = append(items, cart_service.ExtAddItem{Kind: mail_service.CartKind, Payload: map[string]any{
			"edition_id": it.EditionID, "users": it.Users, "years": it.Years, "domain": it.Domain}})
	}
	ids, ret := cart_service.ExtAddForTenant(ctx, tid, &cart_service.ExtAddReq{Items: items})
	if ids == nil {
		ids = []int64{}
	}
	utils.Ok(ctx, c, ret, map[string]any{"ids": ids})
}

// ListMailboxes GET /api/v1/mail/mailboxes
func ListMailboxes(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	list, n := mail_service.ListMailboxes(ctx, mail_service.MailboxFilter{TenantID: tid, Keyword: q(c, "keyword"),
		Status: q(c, "status"), ExpiringDays: qInt(c, "expiring_days"), AutoRenew: qBool(c, "auto_renew"),
		Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// GetMailbox GET /api/v1/mail/mailboxes/:id
func GetMailbox(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := mail_service.GetMailbox(ctx, tid, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// DomainCheck GET /api/v1/mail/mailboxes/:id/domain-check?domain=example.com
func DomainCheck(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := mail_service.CheckDomain(ctx, tid, idParam(c, "id"), q(c, "domain"))
	reply(ctx, c, v, e)
}

// BindDomain PUT /api/v1/mail/mailboxes/:id/domain {"domain":"example.com"}
func BindDomain(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		Domain string `json:"domain"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := mail_service.BindDomain(ctx, tid, idParam(c, "id"), req.Domain, userActor(ctx, c))
	reply(ctx, c, v, e)
}

// ResetPassword POST /api/v1/mail/mailboxes/:id/reset-password {"password":""}（留空 = 平台生成）
func ResetPassword(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		Password string `json:"password"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := mail_service.ResetAdminPassword(ctx, tid, idParam(c, "id"), req.Password)
	reply(ctx, c, v, e)
}

// GetDNS GET /api/v1/mail/mailboxes/:id/dns
func GetDNS(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := mail_service.GetDNS(ctx, tid, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// ApplyDNS POST /api/v1/mail/mailboxes/:id/dns/apply 一键添加解析
func ApplyDNS(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := mail_service.ApplyDNS(ctx, tid, idParam(c, "id"))
	reply(ctx, c, map[string]any{"results": v}, e)
}

// MailboxQuote GET /api/v1/mail/mailboxes/:id/quote?action=renew&years=1 | add_users&add_users=5 | upgrade&edition_id=4
func MailboxQuote(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, _, e := mail_service.QuoteChange(ctx, tid, idParam(c, "id"), q(c, "action"), qInt(c, "years"), qInt(c, "add_users"), qInt64(c, "edition_id"))
	reply(ctx, c, v, e)
}

// Renew POST /api/v1/mail/renew {"ids":[1,2],"years":1,"coupon_code":""}
func Renew(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		IDs        []int64 `json:"ids"`
		Years      int     `json:"years"`
		CouponCode string  `json:"coupon_code"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := mail_service.CreateRenewOrder(ctx, tid, req.IDs, req.Years, strings.TrimSpace(req.CouponCode))
	reply(ctx, c, v, e)
}

// AddUsers POST /api/v1/mail/mailboxes/:id/add-users {"add_users":5,"coupon_code":""}
func AddUsers(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		AddUsers   int    `json:"add_users"`
		CouponCode string `json:"coupon_code"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := mail_service.CreateAddUsersOrder(ctx, tid, idParam(c, "id"), req.AddUsers, strings.TrimSpace(req.CouponCode))
	reply(ctx, c, v, e)
}

// Upgrade POST /api/v1/mail/mailboxes/:id/upgrade {"edition_id":4,"coupon_code":""}
func Upgrade(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		EditionID  int64  `json:"edition_id"`
		CouponCode string `json:"coupon_code"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := mail_service.CreateUpgradeOrder(ctx, tid, idParam(c, "id"), req.EditionID, strings.TrimSpace(req.CouponCode))
	reply(ctx, c, v, e)
}

// SetAutoRenew PUT /api/v1/mail/auto-renew {"ids":[1,2],"enabled":true}
func SetAutoRenew(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		IDs     []int64 `json:"ids"`
		Enabled bool    `json:"enabled"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := mail_service.SetAutoRenew(ctx, tid, req.IDs, req.Enabled)
	reply(ctx, c, map[string]any{"results": v}, e)
}

// Tasks GET /api/v1/mail/tasks
func Tasks(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	list, n := mail_service.ListTasks(ctx, mail_service.TaskFilter{TenantID: tid, MailboxID: qInt64(c, "mailbox_id"),
		Status: q(c, "status"), Action: q(c, "action"), Keyword: q(c, "keyword"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// MailboxTasks GET /api/v1/mail/mailboxes/:id/tasks
func MailboxTasks(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	id := idParam(c, "id")
	if _, e := mail_service.GetMailbox(ctx, tid, id); e != nil {
		replyErr(ctx, c, e)
		return
	}
	list, n := mail_service.ListTasks(ctx, mail_service.TaskFilter{TenantID: tid, MailboxID: id,
		Status: q(c, "status"), Action: q(c, "action"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// Orders GET /api/v1/mail/orders
func Orders(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	list, n := mail_service.ListOrderItems(ctx, mail_service.ItemFilter{TenantID: tid, OrderID: qInt64(c, "order_id"),
		MailboxID: qInt64(c, "mailbox_id"), Status: q(c, "status"), Action: q(c, "action"), Keyword: q(c, "keyword"),
		Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// GetOrder GET /api/v1/mail/orders/:order_id
func GetOrder(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := mail_service.GetOrder(ctx, tid, idParam(c, "order_id"))
	reply(ctx, c, v, e)
}
