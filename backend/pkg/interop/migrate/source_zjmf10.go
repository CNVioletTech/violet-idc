package migrate

// 魔方业务管理系统 v10（idcsmart_ 前缀）的读取器。
// 字段依据：ZJMF-CBAP 10.4.6 public/install/idcsmart.sql 与 10.7.2 库的 CREATE TABLE（只多不少）。

import (
	"fmt"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/mysqldump"

	"github.com/bytedance/sonic"
)

func fmtSprintf(f string, a ...any) string { return fmt.Sprintf(f, a...) }

type zjmf10Source struct{}

func init() { RegisterSource(SystemZJMF10, func() Source { return &zjmf10Source{} }) }

func (*zjmf10Source) System() System { return SystemZJMF10 }

func (*zjmf10Source) Tables() map[string]bool {
	return setOf(
		"idcsmart_configuration",
		"idcsmart_client", "idcsmart_client_level", "idcsmart_admin",
		"idcsmart_product_group", "idcsmart_supplier", "idcsmart_server", "idcsmart_product", "idcsmart_upstream_product",
		"idcsmart_config_option", "idcsmart_config_option_sub", "idcsmart_host_config_option",
		"idcsmart_self_defined_field", "idcsmart_self_defined_field_value",
		"idcsmart_host", "idcsmart_host_ip", "idcsmart_upstream_host",
		"idcsmart_module_mf_cloud_host_link", "idcsmart_module_mf_dcim_host_link",
		"idcsmart_module_ctgcloud_host_link", "idcsmart_module_ctgserver_host_link",
		"idcsmart_order", "idcsmart_order_item", "idcsmart_transaction", "idcsmart_client_credit",
		"idcsmart_addon_idcsmart_ticket_type", "idcsmart_addon_idcsmart_ticket_status", "idcsmart_addon_idcsmart_ticket", "idcsmart_addon_idcsmart_ticket_reply",
		"idcsmart_addon_promo_code", "idcsmart_addon_promo_code_product",
		"idcsmart_addon_idcsmart_announcement", "idcsmart_addon_idcsmart_help", "idcsmart_addon_idcsmart_news",
		"idcsmart_addon_idcsmart_renew_auto",
	)
}

func (s *zjmf10Source) Build(tables map[string]*mysqldump.Table, rows map[string][]*mysqldump.Record) (*Dataset, error) {
	ds := &Dataset{Meta: map[string]any{}}
	warn := func(f string, a ...any) { ds.Warnings = append(ds.Warnings, sprintf(f, a...)) }
	if len(rows["idcsmart_client"]) == 0 {
		warn("备份里没有 idcsmart_client 数据")
	}
	for _, r := range rows["idcsmart_configuration"] {
		switch r.Str("setting") {
		case "system_version":
			ds.Version = r.Str("value")
		case "website_url":
			ds.Meta["site_url"] = r.Str("value")
		case "website_name":
			ds.Meta["site_name"] = r.Str("value")
		case "currency_code":
			ds.Meta["currency"] = r.Str("value")
		}
	}
	if ds.Meta["currency"] == nil {
		ds.Meta["currency"] = "CNY"
	}

	for _, r := range rows["idcsmart_client_level"] {
		ds.Groups = append(ds.Groups, &ClientGroup{SrcID: r.Int("id"), Name: r.Str("name"), Discount: int(r.Int("discount"))})
	}
	autoRenew := map[int64]bool{}
	for _, r := range rows["idcsmart_addon_idcsmart_renew_auto"] {
		autoRenew[r.Int("host_id")] = r.Int("status") == 1
	}
	for _, r := range rows["idcsmart_client"] {
		c := &Client{
			SrcID: r.Int("id"), Username: r.Str("username"), Email: r.Str("email"), Phone: r.Str("phone"), PhoneCode: r.Str("phone_code"),
			Company: r.Str("company"), Country: r.Str("country"), Address: r.Str("address"), Notes: r.Str("notes"),
			Credit: money(r.Str("credit")), Status: int(r.Int("status")), Language: r.Str("language"),
			CreatedAt: r.Int("create_time"), LastLoginAt: r.Int("last_login_time"), LastLoginIP: r.Str("last_login_ip"),
			Raw: pick(r, "client_notes", "notice_open", "notice_method", "country_id", "freeze_credit"),
		}
		if c.Username == "" {
			c.Username = firstNonEmpty(c.Email, c.Phone)
		}
		c.PasswordHash, c.PasswordScheme = classifyPassword(r.Str("password"))
		ds.Clients = append(ds.Clients, c)
	}
	for _, r := range rows["idcsmart_admin"] {
		ds.Admins = append(ds.Admins, &Admin{
			SrcID: r.Int("id"), Username: r.Str("name"), Nickname: r.Str("nickname"), Email: r.Str("email"), Phone: r.Str("phone"),
			Status: boolInt(r.Int("status") == 1),
		})
	}
	for _, r := range rows["idcsmart_product_group"] {
		ds.Categories = append(ds.Categories, &Category{
			SrcID: r.Int("id"), ParentSrcID: r.Int("parent_id"), Name: r.Str("name"),
			Description: strings.TrimSpace(htmlToText(r.Str("description"))),
			Hidden:      r.Int("hidden") == 1, Order: int(r.Int("order")),
		})
	}
	for _, r := range rows["idcsmart_supplier"] {
		kind := UpstreamZJMF
		switch strings.ToLower(r.Str("type")) {
		case "finance":
			kind = UpstreamMofangFinance
		case "whmcs":
			kind = "whmcs"
		}
		secret, unreadable := mfSecret(r.Str("token"))
		ds.Upstreams = append(ds.Upstreams, &Upstream{
			SrcID: r.Int("id"), Name: r.Str("name"), Kind: kind, URL: normalizeURL(r.Str("url")), Username: r.Str("username"),
			Secret: secret, SecretUnreadable: unreadable, Status: 1,
			Extra: pick(r, "type", "currency_code", "rate", "contact", "notes"),
		})
	}
	serverByID := map[int64]*Server{}
	for _, r := range rows["idcsmart_server"] {
		password, unreadable := mfSecret(r.Str("password"))
		sv := &Server{
			SrcID: r.Int("id"), Name: r.Str("name"), Module: r.Str("module"), URL: normalizeURL(r.Str("url")), Username: r.Str("username"),
			Password: password, PasswordUnreadable: unreadable, Hash: r.Str("hash"), Disabled: r.Int("status") == 0, GroupID: r.Int("server_group_id"),
			Raw: pick(r, "upstream_use", "dcim_type"),
		}
		serverByID[sv.SrcID] = sv
		ds.Servers = append(ds.Servers, sv)
	}
	upstreamProduct := map[int64]*mysqldump.Record{}
	for _, r := range rows["idcsmart_upstream_product"] {
		upstreamProduct[r.Int("product_id")] = r
	}
	// 可配置项
	subsByConfig := map[int64][]ConfigSubOption{}
	subName := map[int64]string{}
	for _, r := range rows["idcsmart_config_option_sub"] {
		sub := ConfigSubOption{SrcID: r.Int("id"), Name: firstStr(r, "option_name", "name"), Hidden: r.Int("hidden") == 1}
		subsByConfig[r.Int("config_option_id")] = append(subsByConfig[r.Int("config_option_id")], sub)
		subName[sub.SrcID] = sub.Name
	}
	optsByProduct := map[int64][]ConfigOption{}
	optName := map[int64]string{}
	for _, r := range rows["idcsmart_config_option"] {
		co := ConfigOption{SrcID: r.Int("id"), Name: firstNonEmpty(r.Str("name"), r.Str("field")), Type: "dropdown", Options: subsByConfig[r.Int("id")]}
		optsByProduct[r.Int("product_id")] = append(optsByProduct[r.Int("product_id")], co)
		optName[co.SrcID] = co.Name
	}
	fieldsByProduct := map[int64][]CustomField{}
	fieldName := map[int64]string{}
	for _, r := range rows["idcsmart_self_defined_field"] {
		cf := CustomField{SrcID: r.Int("id"), Name: firstStr(r, "field_name", "name"), Type: r.Str("field_type"), Description: UnescapeHTMLText(r.Str("description")), Required: r.Int("is_required") == 1, Options: r.Str("field_option")}
		fieldName[cf.SrcID] = cf.Name
		if pid := r.Int("product_id"); pid > 0 {
			fieldsByProduct[pid] = append(fieldsByProduct[pid], cf)
		}
	}
	productByID := map[int64]*Product{}
	for _, r := range rows["idcsmart_product"] {
		p := &Product{
			SrcID: r.Int("id"), CategorySrcID: r.Int("product_group_id"), Name: r.Str("name"), Description: UnescapeHTMLText(r.Str("description")),
			Hidden: r.Int("hidden") == 1, AutoSetup: r.Int("auto_setup") == 1, StockControl: r.Int("stock_control") == 1, Stock: int(r.Int("qty")),
			Type: r.Str("type"), Order: int(r.Int("order")), ConfigOptions: optsByProduct[r.Int("id")], CustomFields: fieldsByProduct[r.Int("id")],
			Raw: pick(r, "agentable", "rel_id", "price", "cycle", "product_id", "custom_host_name"),
		}
		switch r.Str("pay_type") {
		case "free", "onetime":
			p.PayType = r.Str("pay_type")
		default:
			p.PayType = "recurring"
		}
		if up := upstreamProduct[p.SrcID]; up != nil {
			p.UpstreamSrcID = up.Int("supplier_id")
			p.UpstreamPID = up.Int("upstream_product_id")
		} else if r.Str("type") == "server" {
			if sv := serverByID[r.Int("rel_id")]; sv != nil {
				p.Module, p.ServerSrcID = sv.Module, sv.SrcID
			}
		} else if r.Str("type") == "server_group" {
			p.ServerGroupID = r.Int("rel_id")
			for _, sv := range ds.Servers {
				if sv.GroupID == p.ServerGroupID && !sv.Disabled {
					p.Module, p.ServerSrcID = sv.Module, sv.SrcID
					break
				}
			}
		}
		// v10 商品价按模块各自建表，这里只取展示价 + 周期名
		if price := r.Str("price"); price != "" {
			cycle := CycleFromChinese(r.Str("cycle"))
			if cycle == "" {
				cycle = CycleFromWord(r.Str("cycle"))
			}
			if cycle == "" {
				cycle = "monthly"
			}
			p.Prices = []Price{{Cycle: cycle, Price: money(price), SetupFee: "0"}}
		}
		productByID[p.SrcID] = p
		ds.Products = append(ds.Products, p)
	}

	// 实例
	hostIP := map[int64]*mysqldump.Record{}
	for _, r := range rows["idcsmart_host_ip"] {
		hostIP[r.Int("host_id")] = r
	}
	upstreamHost := map[int64]*mysqldump.Record{}
	for _, r := range rows["idcsmart_upstream_host"] {
		upstreamHost[r.Int("host_id")] = r
	}
	type link struct {
		module string
		rec    *mysqldump.Record
	}
	links := map[int64]link{}
	for _, tb := range []struct{ table, module string }{
		{"idcsmart_module_mf_cloud_host_link", "mf_cloud"}, {"idcsmart_module_mf_dcim_host_link", "mf_dcim"},
		{"idcsmart_module_ctgcloud_host_link", "ctgcloud"}, {"idcsmart_module_ctgserver_host_link", "ctgserver"},
	} {
		for _, r := range rows[tb.table] {
			links[r.Int("host_id")] = link{tb.module, r}
		}
	}
	hostOptions := map[int64]map[string]any{}
	for _, r := range rows["idcsmart_host_config_option"] {
		hid := r.Int("host_id")
		if hostOptions[hid] == nil {
			hostOptions[hid] = map[string]any{}
		}
		name := optName[r.Int("config_option_id")]
		if name == "" {
			name = "option_" + strconv.FormatInt(r.Int("config_option_id"), 10)
		}
		if sn, ok := subName[r.Int("config_option_sub_id")]; ok && sn != "" {
			hostOptions[hid][name] = sn
		} else if d := r.Str("data"); d != "" {
			hostOptions[hid][name] = d
		}
	}
	hostFields := map[int64]map[string]string{}
	for _, r := range rows["idcsmart_self_defined_field_value"] {
		name := fieldName[r.Int("self_defined_field_id")]
		if name == "" {
			continue
		}
		hid := r.Int("relid")
		if hostFields[hid] == nil {
			hostFields[hid] = map[string]string{}
		}
		hostFields[hid][name] = r.Str("value")
	}
	for _, r := range rows["idcsmart_host"] {
		if r.Int("is_delete") == 1 {
			continue
		}
		h := &Host{
			SrcID: r.Int("id"), ClientSrcID: r.Int("client_id"), OrderSrcID: r.Int("order_id"), ProductSrcID: r.Int("product_id"), ServerSrcID: r.Int("server_id"),
			Name: r.Str("name"), Status: normalizeHostStatus(r.Str("status")),
			FirstPayment: money(r.Str("first_payment_amount")), RenewAmount: money(r.Str("renew_amount")),
			CreatedAt: r.Int("create_time"), ActiveAt: r.Int("active_time"), DueAt: r.Int("due_time"), TerminatedAt: r.Int("termination_time"),
			SuspendedAt: r.Int("suspend_time"), SuspendType: r.Str("suspend_type"), SuspendReason: r.Str("suspend_reason"),
			AutoRenew: autoRenew[r.Int("id")], Specs: hostOptions[r.Int("id")], CustomFields: hostFields[r.Int("id")],
			Notes: r.Str("notes"), ClientNotes: r.Str("client_notes"),
			Raw: pick(r, "gateway", "billing_cycle", "billing_cycle_name", "billing_cycle_time", "base_price", "downstream_host_id", "is_ontrial"),
		}
		h.BillingCycle = CycleFromSeconds(r.Int("billing_cycle_time"))
		if h.BillingCycle == "" {
			h.BillingCycle = CycleFromChinese(r.Str("billing_cycle_name"))
		}
		if h.BillingCycle == "" {
			switch r.Str("billing_cycle") {
			case "free", "onetime":
				h.BillingCycle = r.Str("billing_cycle")
			default:
				h.BillingCycle = "monthly"
			}
		}
		if ip := hostIP[h.SrcID]; ip != nil {
			h.MainIP = firstIP(ip.Str("dedicate_ip"))
			h.ExtraIPs = splitIPList(ip.Str("assign_ip"))
		}
		if l, ok := links[h.SrcID]; ok {
			if v := l.rec.Str("ip"); v != "" && h.MainIP == "" {
				h.MainIP = firstIP(v)
			}
			if pw := l.rec.Str("password"); pw != "" {
				if plain, err := DecryptMofangPassword(pw); err == nil {
					h.Password = plain
					h.Username = "root"
				}
			}
			if v := l.rec.Str("power_status"); v != "" {
				h.Raw["power_status"] = v
			}
			if rel := l.rec.Int("rel_id"); rel > 0 {
				h.Raw["cloud_instance_id"] = rel
				h.Raw["module"] = l.module
			}
		}
		if up := upstreamHost[h.SrcID]; up != nil {
			h.UpstreamSrcID = up.Int("supplier_id")
			h.UpstreamHostID = up.Int("upstream_host_id")
			if info := up.Str("upstream_info"); info != "" {
				var m map[string]any
				if sonic.Unmarshal([]byte(info), &m) == nil {
					if tok, _ := m["token"].(string); tok != "" {
						h.UpstreamToken = tok
					}
				}
			}
		} else if p := productByID[h.ProductSrcID]; p != nil && p.UpstreamSrcID > 0 {
			h.UpstreamSrcID = p.UpstreamSrcID
		}
		ds.Hosts = append(ds.Hosts, h)
	}

	// 订单 / 流水
	orderItems := map[int64][]OrderItem{}
	for _, r := range rows["idcsmart_order_item"] {
		orderItems[r.Int("order_id")] = append(orderItems[r.Int("order_id")], OrderItem{
			SrcID: r.Int("id"), HostSrcID: r.Int("host_id"), ProductSrcID: r.Int("product_id"), Type: r.Str("type"), Description: UnescapeHTMLText(r.Str("description")), Amount: money(r.Str("amount")),
		})
	}
	// 订单上没有付款时间的，取它最后一笔收款流水的时间
	paidByOrder := map[int64]int64{}
	for _, r := range rows["idcsmart_transaction"] {
		if oid, at := r.Int("order_id"), r.Int("create_time"); at > paidByOrder[oid] && !strings.HasPrefix(r.Str("amount"), "-") {
			paidByOrder[oid] = at
		}
	}
	for _, r := range rows["idcsmart_order"] {
		if r.Int("is_recycle") == 1 {
			continue
		}
		o := &Order{
			SrcID: r.Int("id"), ClientSrcID: r.Int("client_id"), No: strconv.FormatInt(r.Int("id"), 10), Type: r.Str("type"), Amount: money(r.Str("amount")),
			Gateway: firstNonEmpty(r.Str("gateway_name"), r.Str("gateway")), CreatedAt: r.Int("create_time"), PaidAt: r.Int("pay_time"), Notes: r.Str("notes"),
			Items: orderItems[r.Int("id")], Raw: pick(r, "credit", "amount_unpaid", "refund_amount", "admin_id"),
		}
		switch r.Str("status") {
		case "Paid":
			o.Status = "Paid"
		case "Refunded":
			o.Status = "Refunded"
		case "Unpaid", "WaitUpload", "WaitReview", "ReviewFail": // 后三个是线下转账等凭证、等审核、审核没过
			o.Status = "Unpaid"
		default:
			o.Status = "Cancelled"
		}
		if o.PaidAt <= 0 && (o.Status == "Paid" || o.Status == "Refunded") {
			o.PaidAt = paidByOrder[o.SrcID]
		}
		if o.Type == "" {
			o.Type = "new"
		}
		ds.Orders = append(ds.Orders, o)
	}
	for _, r := range rows["idcsmart_transaction"] {
		ds.Transactions = append(ds.Transactions, &Transaction{
			SrcID: r.Int("id"), ClientSrcID: r.Int("client_id"), OrderSrcID: r.Int("order_id"), Gateway: firstNonEmpty(r.Str("gateway_name"), r.Str("gateway")),
			Amount: money(r.Str("amount")), TransNo: r.Str("transaction_number"), CreatedAt: r.Int("create_time"),
		})
	}
	for _, r := range rows["idcsmart_client_credit"] {
		ds.CreditLogs = append(ds.CreditLogs, &CreditLog{
			SrcID: r.Int("id"), ClientSrcID: r.Int("client_id"), Type: r.Str("type"), Amount: money(r.Str("amount")), Balance: money(r.Str("credit")),
			Description: r.Str("notes"), RelSrcID: r.Int("order_id"), AdminSrcID: r.Int("admin_id"), CreatedAt: r.Int("create_time"),
		})
	}

	// 工单
	statusName := map[int64]string{}
	for _, r := range rows["idcsmart_addon_idcsmart_ticket_status"] {
		statusName[r.Int("id")] = firstStr(r, "name", "title")
	}
	for _, r := range rows["idcsmart_addon_idcsmart_ticket_type"] {
		ds.TicketDepts = append(ds.TicketDepts, &TicketDept{SrcID: r.Int("id"), Name: r.Str("name")})
	}
	replies := map[int64][]TicketReply{}
	for _, r := range rows["idcsmart_addon_idcsmart_ticket_reply"] {
		byAdmin := strings.EqualFold(r.Str("type"), "Admin")
		rep := TicketReply{SrcID: r.Int("id"), ByAdmin: byAdmin, Content: UnescapeHTMLText(r.Str("content")), Attachments: splitAttachments(r.Str("attachment")), CreatedAt: r.Int("create_time")}
		if byAdmin {
			rep.AdminSrcID = r.Int("rel_id")
		}
		replies[r.Int("ticket_id")] = append(replies[r.Int("ticket_id")], rep)
	}
	for _, r := range rows["idcsmart_addon_idcsmart_ticket"] {
		t := &Ticket{
			SrcID: r.Int("id"), ClientSrcID: r.Int("client_id"), DeptSrcID: r.Int("ticket_type_id"), No: r.Str("ticket_num"), Title: r.Str("title"), Content: UnescapeHTMLText(r.Str("content")),
			AdminSrcID: r.Int("admin_id"), CreatedAt: r.Int("create_time"), LastReplyAt: r.Int("last_reply_time"), Attachments: splitAttachments(r.Str("attachment")),
			Replies: replies[r.Int("id")],
		}
		t.Status = ticketStatusFromTitle(statusName[r.Int("status")])
		ds.Tickets = append(ds.Tickets, t)
	}

	// 优惠码 / 内容
	promoProducts := map[int64][]int64{}
	for _, r := range rows["idcsmart_addon_promo_code_product"] {
		promoProducts[r.Int("promo_code_id")] = append(promoProducts[r.Int("promo_code_id")], r.Int("product_id"))
	}
	for _, r := range rows["idcsmart_addon_promo_code"] {
		if r.Int("delete_time") > 0 {
			continue
		}
		typ := r.Str("type")
		switch typ {
		case "fixed_amount":
			typ = "fixed"
		case "replace_price":
			typ = "override"
		}
		ds.PromoCodes = append(ds.PromoCodes, &PromoCode{
			SrcID: r.Int("id"), Code: r.Str("code"), Type: typ, Value: money(r.Str("value")), Recurring: r.Int("loop") == 1,
			StartAt: r.Int("start_time"), EndAt: r.Int("end_time"), MaxUses: int(r.Int("max_times")), Used: int(r.Int("used")),
			Products: promoProducts[r.Int("id")], Notes: r.Str("notes"), Enabled: r.Int("status") == 1,
		})
	}
	for _, r := range rows["idcsmart_addon_idcsmart_announcement"] {
		ds.Articles = append(ds.Articles, &Article{SrcID: r.Int("id"), Kind: "announcement", Title: r.Str("title"), Content: firstStr(r, "content", "description"), Hidden: r.Int("status") == 0, CreatedAt: r.Int("create_time")})
	}
	for _, r := range rows["idcsmart_addon_idcsmart_help"] {
		ds.Articles = append(ds.Articles, &Article{SrcID: r.Int("id"), Kind: "kb", Title: r.Str("title"), Content: UnescapeHTMLText(r.Str("content")), Hidden: r.Int("status") == 0, CreatedAt: r.Int("create_time")})
	}
	for _, r := range rows["idcsmart_addon_idcsmart_news"] {
		ds.Articles = append(ds.Articles, &Article{SrcID: r.Int("id"), Kind: "news", Title: r.Str("title"), Content: UnescapeHTMLText(r.Str("content")), Hidden: r.Int("status") == 0, CreatedAt: r.Int("create_time")})
	}
	sortDataset(ds)
	return ds, nil
}
