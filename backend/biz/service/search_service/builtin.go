package search_service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/productline_service"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// 内置搜索源。Order 决定结果分组的先后（留了间隔，后注册的源可以插进来，例如域名用 25）。
func init() {
	RegisterUserSource(UserSource{Type: "instance", Label: "实例", Order: 10, Search: userInstances})
	RegisterUserSource(UserSource{Type: "order", Label: "订单", Order: 30, Search: userOrders})
	RegisterUserSource(UserSource{Type: "invoice", Label: "账单", Order: 40, Search: userInvoices})
	RegisterUserSource(UserSource{Type: "ticket", Label: "工单", Order: 50, Search: userTickets})
	RegisterUserSource(UserSource{Type: "kb", Label: "帮助文档", Order: 60, Search: kbArticles})

	RegisterAdminSource(AdminSource{Type: "customer", Label: "客户", Order: 10, Authority: "admin:tenants:get", Search: adminCustomers})
	RegisterAdminSource(AdminSource{Type: "instance", Label: "实例", Order: 20, Authority: "admin:service-instances:get", Search: adminInstances})
	RegisterAdminSource(AdminSource{Type: "order", Label: "订单", Order: 30, Authority: "admin:orders:get", Search: adminOrders})
	RegisterAdminSource(AdminSource{Type: "ticket", Label: "工单", Order: 40, Authority: "admin:tickets:get", Search: adminTickets})
}

func db() interface {
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
} {
	return globals.DB.Pool
}

func joinNonEmpty(sep string, parts ...string) string {
	out := make([]string, 0, len(parts))
	for _, p := range parts {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, sep)
}

var instanceStatus = map[int16]string{0: "待开通", 1: "运行中", 2: "已暂停", 3: "已过期", 4: "已退订"}

// instanceSQL 实例匹配：名称、编号（identifier）、主 IP、附加 IP / IPv6、实例 ID。
// tenantFilter 为空 = 管理端（全平台）。
func searchInstances(ctx context.Context, tenantFilter string, args []any, like string, id int64, limit int, withTenant bool) ([]Hit, error) {
	n := len(args)
	sql := `
		SELECT si.id, si.name, COALESCE(si.identifier, ''), si.status, COALESCE(p.resource_type_id, 0), COALESCE(p.name, ''),
		       COALESCE(h.main_ip, ''), si.tenant_id, COALESCE(t.name, '')
		  FROM service_instances si
		  LEFT JOIN products p ON p.id = si.product_id
		  LEFT JOIN service_instance_hosts h ON h.service_instance_id = si.id
		  LEFT JOIN tenants t ON t.id = si.tenant_id
		 WHERE si.deleted_at IS NULL ` + tenantFilter + `
		   AND (si.name ILIKE $` + strconv.Itoa(n+1) + ` ESCAPE '\'
		        OR si.identifier ILIKE $` + strconv.Itoa(n+1) + ` ESCAPE '\'
		        OR h.main_ip LIKE $` + strconv.Itoa(n+1) + ` ESCAPE '\'
		        OR h.extra_ips::text LIKE $` + strconv.Itoa(n+1) + ` ESCAPE '\'
		        OR h.ipv6::text ILIKE $` + strconv.Itoa(n+1) + ` ESCAPE '\'
		        OR si.id = $` + strconv.Itoa(n+2) + `)
		 ORDER BY (si.status = 4), si.id DESC
		 LIMIT $` + strconv.Itoa(n+3)
	args = append(args, like, id, limit)
	rows, err := db().Query(ctx, sql, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	var lines map[int64]string // 实例 → 业务线 key（客户端不给渠道 id）
	rts := []int64{}
	for rows.Next() {
		var (
			sid, rt, tid              int64
			name, ident, prod, ip, tn string
			status                    int16
		)
		if err := rows.Scan(&sid, &name, &ident, &status, &rt, &prod, &ip, &tid, &tn); err != nil {
			continue
		}
		no := service_instance_service.InstanceNoOf(&entity.ServiceInstance{Name: name, Identifier: zeronull.Text(ident)})
		h := Hit{Id: sid, Title: name, Subtitle: joinNonEmpty(" · ", no, ip, prod, instanceStatus[status]),
			Extra: map[string]any{"instance_id": sid, "instance_no": no, "status": status, "ip": ip}}
		if withTenant {
			h.Extra["tenant_id"] = tid
			h.Extra["resource_type_id"] = rt // 管理端才给开通渠道
			h.Subtitle = joinNonEmpty(" · ", h.Subtitle, tn)
		}
		out = append(out, h)
		rts = append(rts, rt)
	}
	if err := rows.Err(); err != nil {
		return out, err
	}
	rows.Close()
	if len(out) > 0 {
		lines = productline_service.ChannelLineKeys(ctx)
		for i := range out {
			out[i].Extra["product_line"] = productline_service.LineKeyOf(lines, rts[i])
		}
	}
	return out, nil
}

func userInstances(ctx context.Context, q UserQuery) ([]Hit, error) {
	return searchInstances(ctx, "AND si.tenant_id = $1", []any{q.TenantID}, q.Like, numericID(q.Keyword), q.Limit, false)
}

func adminInstances(ctx context.Context, q AdminQuery) ([]Hit, error) {
	return searchInstances(ctx, "", nil, q.Like, numericID(q.Keyword), q.Limit, true)
}

var orderStatus = map[int16]string{0: "待支付", 1: "已支付", 2: "已取消", 3: "已退款", 4: "已关闭"}
var orderTypes = map[string]string{"new": "新购", "renew": "续费", "upgrade": "升配", "downgrade": "降配", "recharge": "充值"}

func fmtDate(t time.Time) string { return t.Local().Format("2006-01-02 15:04") }

// orders 订单号匹配：先精确（唯一索引），再模糊补齐。
func searchOrders(ctx context.Context, tenantID int64, kw, like string, limit int, withTenant bool) ([]Hit, error) {
	cond, args := "", []any{kw, like, limit}
	if tenantID > 0 {
		cond = " AND o.tenant_id = $4"
		args = append(args, tenantID)
	}
	rows, err := db().Query(ctx, `
		SELECT o.id, o.order_no, o.type, o.status, o.payable_amount::text, o.created_at, o.tenant_id, COALESCE(t.name, '')
		  FROM orders o LEFT JOIN tenants t ON t.id = o.tenant_id
		 WHERE (o.order_no = $1 OR o.order_no ILIKE $2 ESCAPE '\')`+cond+`
		 ORDER BY (o.order_no = $1) DESC, o.id DESC LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	for rows.Next() {
		var (
			id, tid          int64
			no, typ, amt, tn string
			st               int16
			created          time.Time
		)
		if rows.Scan(&id, &no, &typ, &st, &amt, &created, &tid, &tn) != nil {
			continue
		}
		label := orderTypes[typ]
		if label == "" {
			label = typ
		}
		h := Hit{Id: id, Title: no, Subtitle: joinNonEmpty(" · ", label, money.Normalize(amt)+" 元", orderStatus[st], fmtDate(created)),
			Extra: map[string]any{"order_id": id, "order_no": no, "status": st}}
		if withTenant {
			h.Extra["tenant_id"] = tid
			h.Subtitle = joinNonEmpty(" · ", h.Subtitle, tn)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func userOrders(ctx context.Context, q UserQuery) ([]Hit, error) {
	return searchOrders(ctx, q.TenantID, q.Keyword, q.Like, q.Limit, false)
}

func adminOrders(ctx context.Context, q AdminQuery) ([]Hit, error) {
	return searchOrders(ctx, 0, q.Keyword, q.Like, q.Limit, true)
}

var invoiceStatus = map[int16]string{0: "待支付", 1: "已支付", 2: "已逾期", 3: "已作废", 4: "已核销"}

func userInvoices(ctx context.Context, q UserQuery) ([]Hit, error) {
	rows, err := db().Query(ctx, `
		SELECT id, invoice_no, status, total_amount::text, created_at FROM invoices
		 WHERE tenant_id = $1 AND (invoice_no = $2 OR invoice_no ILIKE $3 ESCAPE '\')
		 ORDER BY (invoice_no = $2) DESC, id DESC LIMIT $4`, q.TenantID, q.Keyword, q.Like, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	for rows.Next() {
		var (
			id      int64
			no, amt string
			st      int16
			created time.Time
		)
		if rows.Scan(&id, &no, &st, &amt, &created) != nil {
			continue
		}
		out = append(out, Hit{Id: id, Title: no, Subtitle: joinNonEmpty(" · ", money.Normalize(amt)+" 元", invoiceStatus[st], fmtDate(created)),
			Extra: map[string]any{"invoice_id": id, "invoice_no": no, "status": st}})
	}
	return out, rows.Err()
}

var ticketStatus = map[int16]string{1: "待处理", 2: "处理中", 3: "已回复", 4: "已关闭"}

func searchTickets(ctx context.Context, tenantID, userID int64, kw, like string, limit int, withTenant bool) ([]Hit, error) {
	cond, args := "", []any{kw, like, limit}
	if tenantID > 0 {
		args = append(args, tenantID)
		cond += " AND k.tenant_id = $" + strconv.Itoa(len(args))
	}
	if userID > 0 {
		args = append(args, userID)
		cond += " AND k.user_id = $" + strconv.Itoa(len(args))
	}
	if !withTenant { // 客户搜：平台内部单不给看
		cond += " AND " + repo.CustomerTicketSQL("k.related_type")
	}
	rows, err := db().Query(ctx, `
		SELECT k.id, k.ticket_no, k.title, k.status, k.created_at, k.tenant_id, COALESCE(t.name, '')
		  FROM tickets k LEFT JOIN tenants t ON t.id = k.tenant_id
		 WHERE k.deleted_at IS NULL AND (k.ticket_no = $1 OR k.title ILIKE $2 ESCAPE '\' OR k.ticket_no ILIKE $2 ESCAPE '\')`+cond+`
		 ORDER BY (k.ticket_no = $1) DESC, k.id DESC LIMIT $3`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	for rows.Next() {
		var (
			id, tid       int64
			no, title, tn string
			st            int16
			created       time.Time
		)
		if rows.Scan(&id, &no, &title, &st, &created, &tid, &tn) != nil {
			continue
		}
		h := Hit{Id: id, Title: title, Subtitle: joinNonEmpty(" · ", no, ticketStatus[st], fmtDate(created)),
			Extra: map[string]any{"ticket_id": id, "ticket_no": no, "status": st}}
		if withTenant {
			h.Extra["tenant_id"] = tid
			h.Subtitle = joinNonEmpty(" · ", h.Subtitle, tn)
		}
		out = append(out, h)
	}
	return out, rows.Err()
}

func userTickets(ctx context.Context, q UserQuery) ([]Hit, error) {
	uid := int64(0)
	if !q.SeesWholeTenant {
		uid = q.UserID // 受限子账号只看自己提的工单（与工单列表同一口径）
	}
	return searchTickets(ctx, q.TenantID, uid, q.Keyword, q.Like, q.Limit, false)
}

func adminTickets(ctx context.Context, q AdminQuery) ([]Hit, error) {
	return searchTickets(ctx, 0, 0, q.Keyword, q.Like, q.Limit, true)
}

// kbArticles 帮助文档：只搜已发布的。
func kbArticles(ctx context.Context, q UserQuery) ([]Hit, error) {
	rows, err := db().Query(ctx, `
		SELECT id, title, category FROM kb_articles
		 WHERE status = 1 AND deleted_at IS NULL AND title ILIKE $1 ESCAPE '\'
		 ORDER BY sort_order, id DESC LIMIT $2`, q.Like, q.Limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Hit{}
	for rows.Next() {
		var id int64
		var title, cat string
		if rows.Scan(&id, &title, &cat) != nil {
			continue
		}
		out = append(out, Hit{Id: id, Title: title, Subtitle: cat, Extra: map[string]any{"article_id": id}})
	}
	return out, rows.Err()
}

// adminCustomers 客户：用户名 / 邮箱 / 手机先精确匹配（都有唯一索引），不够再按
// 用户名、昵称、邮箱、手机、客户名称、公司名称模糊补齐。
func adminCustomers(ctx context.Context, q AdminQuery) ([]Hit, error) {
	const cols = `SELECT t.id, t.name, COALESCE(t.company_name, ''), u.id, u.username, COALESCE(u.email, ''),
		       COALESCE(u.phone, ''), COALESCE(u.nickname, ''), t.status
		  FROM tenants t JOIN users u ON u.id = t.user_id
		 WHERE t.deleted_at IS NULL AND u.deleted_at IS NULL`
	out := []Hit{}
	seen := map[int64]bool{}
	scan := func(rows pgx.Rows) error {
		defer rows.Close()
		for rows.Next() {
			var (
				tid, uid                                 int64
				name, company, uname, email, phone, nick string
				st                                       int16
			)
			if rows.Scan(&tid, &name, &company, &uid, &uname, &email, &phone, &nick, &st) != nil || seen[tid] {
				continue
			}
			seen[tid] = true
			title := joinNonEmpty(" / ", name, company)
			if title == "" {
				title = uname
			}
			out = append(out, Hit{Id: tid, Title: title, Subtitle: joinNonEmpty(" · ", uname, phone, email),
				Extra: map[string]any{"tenant_id": tid, "user_id": uid, "status": st}})
		}
		return rows.Err()
	}
	rows, err := db().Query(ctx, cols+` AND (u.username = $1 OR u.email = $1 OR u.phone = $1) ORDER BY t.id DESC LIMIT $2`, q.Keyword, q.Limit)
	if err != nil {
		return nil, err
	}
	if err := scan(rows); err != nil {
		return nil, err
	}
	if len(out) >= q.Limit {
		return out, nil
	}
	rows, err = db().Query(ctx, cols+`
		   AND (u.username ILIKE $1 ESCAPE '\' OR u.nickname ILIKE $1 ESCAPE '\' OR u.email ILIKE $1 ESCAPE '\'
		        OR u.phone LIKE $1 ESCAPE '\' OR t.name ILIKE $1 ESCAPE '\' OR t.company_name ILIKE $1 ESCAPE '\')
		 ORDER BY t.id DESC LIMIT $2`, q.Like, q.Limit)
	if err != nil {
		return out, nil // 精确结果照样返回
	}
	_ = scan(rows)
	if len(out) > q.Limit {
		out = out[:q.Limit]
	}
	return out, nil
}
