package domain

import (
	"context"
	"encoding/base64"
	"io"
	"strings"

	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/domain_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

// ==================== 客户端（JWTAuth + TenantResolver） ====================

// Overview GET /api/v1/domain/overview
func Overview(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	utils.Ok(ctx, c, code.Success, domain_service.GetOverview(ctx, tid))
}

// ListDomains GET /api/v1/domains
func ListDomains(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	list, n := domain_service.ListDomains(ctx, domain_service.DomainFilter{TenantID: tid, Keyword: q(c, "keyword"),
		Status: q(c, "status"), ExpiringDays: qInt(c, "expiring_days"), AutoRenew: qBool(c, "auto_renew"),
		Suffix: q(c, "suffix"), Page: qInt(c, "page"), Limit: qInt(c, "limit"), OrderBy: q(c, "order_by")})
	page(ctx, c, n, list)
}

// Search GET /api/v1/domain/search?keyword=&limit=
func Search(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": domain_service.SearchTenantDomains(ctx, tid, q(c, "keyword"), qInt(c, "limit"))})
}

// GetDomain GET /api/v1/domains/:id
func GetDomain(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := domain_service.GetDomain(ctx, tid, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// DomainTasks GET /api/v1/domains/:id/tasks
func DomainTasks(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	id := idParam(c, "id")
	if _, e := domain_service.GetDomain(ctx, tid, id); e != nil {
		replyErr(ctx, c, e)
		return
	}
	list, n := domain_service.ListTasks(ctx, domain_service.TaskFilter{TenantID: tid, DomainID: id, Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// Tasks GET /api/v1/domain/tasks 操作记录
func Tasks(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	list, n := domain_service.ListTasks(ctx, domain_service.TaskFilter{TenantID: tid, Status: q(c, "status"),
		Action: q(c, "action"), Keyword: q(c, "keyword"), DomainID: qInt64(c, "domain_id"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// Orders GET /api/v1/domain/orders 域名订单行
func Orders(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	list, n := domain_service.ListOrderItems(ctx, domain_service.ItemFilter{TenantID: tid, OrderID: qInt64(c, "order_id"),
		Status: q(c, "status"), Action: q(c, "action"), Keyword: q(c, "keyword"), Page: qInt(c, "page"), Limit: qInt(c, "limit")})
	page(ctx, c, n, list)
}

// GetOrder GET /api/v1/domain/orders/:order_id
func GetOrder(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := domain_service.GetOrder(ctx, tid, idParam(c, "order_id"))
	reply(ctx, c, v, e)
}

type cartItemReq struct {
	Name     string `json:"name"`
	Years    int    `json:"years"`
	Action   string `json:"action"`
	AuthCode string `json:"auth_code"`
}

func addToCart(ctx context.Context, c *app.RequestContext, force string) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		Items []cartItemReq `json:"items"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	if len(req.Items) == 0 {
		utils.Error(ctx, c, code.DomainInvalidRequest)
		return
	}
	items := make([]cart_service.ExtAddItem, 0, len(req.Items))
	for _, it := range req.Items {
		action := it.Action
		if force != "" {
			action = force
		}
		p := map[string]any{"name": it.Name, "years": it.Years, "action": action}
		if it.AuthCode != "" {
			p["auth_code"] = it.AuthCode
		}
		items = append(items, cart_service.ExtAddItem{Kind: domain_service.CartKind, Payload: p})
	}
	ids, ret := cart_service.ExtAddForTenant(ctx, tid, &cart_service.ExtAddReq{Items: items})
	if ids == nil {
		ids = []int64{}
	}
	utils.Ok(ctx, c, ret, map[string]any{"ids": ids})
}

// AddToCart POST /api/v1/domain/cart {"items":[{"name":"example.com","years":1}]}
func AddToCart(ctx context.Context, c *app.RequestContext) { addToCart(ctx, c, "") }

// Transfer POST /api/v1/domain/transfer {"items":[{"name":"example.com","auth_code":"…"}]} 转入：加进购物车
func Transfer(ctx context.Context, c *app.RequestContext) { addToCart(ctx, c, "transfer") }

// Renew POST /api/v1/domain/renew {"ids":[1,2],"years":1,"coupon_code":""}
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
	v, e := domain_service.CreateRenewOrder(ctx, tid, req.IDs, req.Years, strings.TrimSpace(req.CouponCode))
	reply(ctx, c, v, e)
}

// SetAutoRenew PUT /api/v1/domain/auto-renew {"ids":[1,2],"enabled":true}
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
	res, e := domain_service.SetAutoRenew(ctx, tid, req.IDs, req.Enabled)
	reply(ctx, c, map[string]any{"results": res}, e)
}

// SetNameServers PUT /api/v1/domain/nameservers {"ids":[1],"dns_mode":"custom","name_servers":["ns1.example.com","ns2.example.com"]}
func SetNameServers(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		IDs         []int64  `json:"ids"`
		DNSMode     string   `json:"dns_mode"`
		NameServers []string `json:"name_servers"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	res, e := domain_service.SetNameServers(ctx, tid, req.IDs, req.DNSMode, req.NameServers, userActor(ctx, c))
	reply(ctx, c, map[string]any{"results": res}, e)
}

// ChangeContact PUT /api/v1/domains/:id/contact {"contact_id":3} 过户
func ChangeContact(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		ContactID int64 `json:"contact_id"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	taskID, e := domain_service.ChangeContact(ctx, tid, idParam(c, "id"), req.ContactID, userActor(ctx, c))
	reply(ctx, c, map[string]any{"task_id": taskID}, e)
}

// AuthCode GET /api/v1/domains/:id/auth-code 转移码（不落库，每次现取）
func AuthCode(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := domain_service.GetAuthCode(ctx, tid, idParam(c, "id"))
	reply(ctx, c, map[string]any{"auth_code": v}, e)
}

// SetLock PUT /api/v1/domains/:id/lock {"locked":false}
func SetLock(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		Locked bool `json:"locked"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	reply(ctx, c, map[string]any{"locked": req.Locked}, domain_service.SetLock(ctx, tid, idParam(c, "id"), req.Locked))
}

// RedeemQuote GET /api/v1/domains/:id/redeem-quote
func RedeemQuote(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	amt, e := domain_service.RedeemQuote(ctx, tid, idParam(c, "id"))
	reply(ctx, c, map[string]any{"amount": amt}, e)
}

// Redeem POST /api/v1/domains/:id/redeem {"coupon_code":""}
func Redeem(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var req struct {
		CouponCode string `json:"coupon_code"`
	}
	if !bind(ctx, c, &req) {
		return
	}
	v, e := domain_service.CreateRedeemOrder(ctx, tid, idParam(c, "id"), strings.TrimSpace(req.CouponCode))
	reply(ctx, c, v, e)
}

// ListRecords GET /api/v1/domains/:id/records
func ListRecords(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	list, e := domain_service.ListRecords(ctx, tid, idParam(c, "id"))
	reply(ctx, c, map[string]any{"list": list}, e)
}

// AddRecord POST /api/v1/domains/:id/records
func AddRecord(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var rec plugin.DNSRecord
	if !bind(ctx, c, &rec) {
		return
	}
	v, e := domain_service.AddRecord(ctx, tid, idParam(c, "id"), rec)
	reply(ctx, c, v, e)
}

// UpdateRecord PUT /api/v1/domains/:id/records/:rid
func UpdateRecord(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var rec plugin.DNSRecord
	if !bind(ctx, c, &rec) {
		return
	}
	rec.ID = c.Param("rid")
	reply(ctx, c, nil, domain_service.UpdateRecord(ctx, tid, idParam(c, "id"), rec))
}

// DeleteRecord DELETE /api/v1/domains/:id/records/:rid
func DeleteRecord(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	reply(ctx, c, nil, domain_service.DeleteRecord(ctx, tid, idParam(c, "id"), c.Param("rid")))
}

// ==================== 信息模板 ====================

// ListContacts GET /api/v1/domain/contacts
func ListContacts(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	utils.Ok(ctx, c, code.Success, map[string]any{"list": domain_service.ListContacts(ctx, tid)})
}

// GetContact GET /api/v1/domain/contacts/:id
func GetContact(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := domain_service.GetContact(ctx, tid, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// CreateContact POST /api/v1/domain/contacts
func CreateContact(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var in domain_service.ContactInput
	if !bind(ctx, c, &in) {
		return
	}
	v, e := domain_service.CreateContact(ctx, tid, in)
	reply(ctx, c, v, e)
}

// UpdateContact PUT /api/v1/domain/contacts/:id
func UpdateContact(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	var in domain_service.ContactInput
	if !bind(ctx, c, &in) {
		return
	}
	v, e := domain_service.UpdateContact(ctx, tid, idParam(c, "id"), in)
	reply(ctx, c, v, e)
}

// DeleteContact DELETE /api/v1/domain/contacts/:id
func DeleteContact(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	reply(ctx, c, nil, domain_service.DeleteContact(ctx, tid, idParam(c, "id")))
}

// RefreshContact POST /api/v1/domain/contacts/:id/refresh 立即查一次审核结果
func RefreshContact(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	v, e := domain_service.RefreshContact(ctx, tid, idParam(c, "id"))
	reply(ctx, c, v, e)
}

// SubmitContact POST /api/v1/domain/contacts/:id/submit 提交实名到一个注册商。
//
// 两种格式：
//   - multipart/form-data：registrar、id_number，文件字段名就是证件类型（id_front / id_back / license / other）
//   - JSON：{"registrar":"…","id_number":"…","documents":[{"kind":"id_front","filename":"a.jpg","data":"<base64 或 data URL>"}]}
//
// 证件照只在内存里转交上游，不落盘。整个请求不超过 4MB。
func SubmitContact(ctx context.Context, c *app.RequestContext) {
	tid, ok := tenant(ctx, c)
	if !ok {
		return
	}
	req := domain_service.SubmitContactReq{}
	if strings.HasPrefix(string(c.ContentType()), "multipart/form-data") {
		form, err := c.MultipartForm()
		if err != nil {
			utils.BadRequest(ctx, c, err)
			return
		}
		if v := form.Value["registrar"]; len(v) > 0 {
			req.Registrar = v[0]
		}
		if v := form.Value["id_number"]; len(v) > 0 {
			req.IdNumber = v[0]
		}
		for kind, files := range form.File {
			for _, fh := range files {
				f, err := fh.Open()
				if err != nil {
					utils.BadRequest(ctx, c, err)
					return
				}
				data, err := io.ReadAll(io.LimitReader(f, 2<<20+1))
				_ = f.Close()
				if err != nil {
					utils.BadRequest(ctx, c, err)
					return
				}
				req.Documents = append(req.Documents, domain_service.Document{Kind: kind, Filename: fh.Filename, Data: data})
			}
		}
	} else {
		var body struct {
			Registrar string `json:"registrar"`
			IdNumber  string `json:"id_number"`
			Documents []struct {
				Kind     string `json:"kind"`
				Filename string `json:"filename"`
				Data     string `json:"data"`
			} `json:"documents"`
		}
		if !bind(ctx, c, &body) {
			return
		}
		req.Registrar, req.IdNumber = body.Registrar, body.IdNumber
		for _, d := range body.Documents {
			raw := d.Data
			if i := strings.Index(raw, ";base64,"); i >= 0 && strings.HasPrefix(raw, "data:") {
				raw = raw[i+len(";base64,"):]
			}
			data, err := base64.StdEncoding.DecodeString(strings.TrimSpace(raw))
			if err != nil {
				utils.ErrorDetail(ctx, c, code.DomainDocumentInvalid, "证件照不是合法的 base64")
				return
			}
			req.Documents = append(req.Documents, domain_service.Document{Kind: d.Kind, Filename: d.Filename, Data: data})
		}
	}
	v, e := domain_service.SubmitContact(ctx, tid, idParam(c, "id"), req)
	reply(ctx, c, v, e)
}
