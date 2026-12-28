package migrate

// 老魔方财务 3.x（shd_ 前缀，WHMCS 式表结构）的读取器。
// 字段依据：3.7.6 生产库的 CREATE TABLE（docs 里的迁移方案）。

import (
	"sort"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/mysqldump"

	"github.com/bytedance/sonic"
)

type mofang3Source struct{}

func init() { RegisterSource(SystemMofang3, func() Source { return &mofang3Source{} }) }

func (*mofang3Source) System() System { return SystemMofang3 }

func (*mofang3Source) Tables() map[string]bool {
	return setOf(
		"shd_configuration", "shd_currencies",
		"shd_client_groups", "shd_clients", "shd_user",
		"shd_product_first_groups", "shd_product_groups", "shd_zjmf_finance_api", "shd_servers", "shd_products", "shd_pricing",
		"shd_product_config_options", "shd_product_config_options_sub", "shd_product_config_links",
		"shd_customfields", "shd_customfieldsvalues",
		"shd_host", "shd_host_config_options",
		"shd_orders", "shd_invoices", "shd_invoice_items", "shd_credit", "shd_pay_log",
		"shd_ticket_department", "shd_ticket_status", "shd_ticket", "shd_ticket_reply",
		"shd_promo_code", "shd_knowledge_base",
	)
}

func (s *mofang3Source) Build(tables map[string]*mysqldump.Table, rows map[string][]*mysqldump.Record) (*Dataset, error) {
	ds := &Dataset{Meta: map[string]any{}}
	warn := func(f string, a ...any) { ds.Warnings = append(ds.Warnings, sprintf(f, a...)) }
	if len(rows["shd_clients"]) == 0 {
		warn("备份里没有 shd_clients 数据")
	}
	// 版本 / 站点信息
	for _, r := range rows["shd_configuration"] {
		k := strings.ToLower(firstStr(r, "setting", "name", "key"))
		v := firstStr(r, "value")
		if strings.Contains(k, "version") && ds.Version == "" && v != "" {
			ds.Version = v
		}
		if k == "systemurl" || k == "system_url" || k == "site_url" {
			ds.Meta["site_url"] = v
		}
	}
	for _, r := range rows["shd_currencies"] {
		if r.Int("default") == 1 || ds.Meta["currency"] == nil {
			ds.Meta["currency"] = r.Str("code")
		}
	}

	// 客户分组 / 客户 / 管理员
	for _, r := range rows["shd_client_groups"] {
		ds.Groups = append(ds.Groups, &ClientGroup{SrcID: r.Int("id"), Name: r.Str("group_name"), Discount: int(r.Int("discount_percent"))})
	}
	for _, r := range rows["shd_clients"] {
		c := &Client{
			SrcID: r.Int("id"), Username: r.Str("username"), Email: r.Str("email"),
			Phone: r.Str("phonenumber"), PhoneCode: r.Str("phone_code"), Company: r.Str("companyname"),
			Country: r.Str("country"), Province: r.Str("province"), City: r.Str("city"), Address: r.Str("address1"),
			TaxID: r.Str("tax_id"), Notes: r.Str("notes"), Credit: money(r.Str("credit")), CreditLimit: money(r.Str("credit_limit")),
			Status: int(r.Int("status")), Language: r.Str("language"),
			CreatedAt: r.Int("create_time"), LastLoginAt: r.Int("lastlogin"), LastLoginIP: r.Str("lastloginip"),
			GroupSrcID: r.Int("groupid"), SalesAdminSrcID: r.Int("sale_id"),
			AutoRenew: r.Int("initiative_renew") == 1, APIOpen: r.Int("api_open") == 1,
			Raw: pick(r, "uuid", "qq", "postcode", "usertype", "know_us", "is_open_credit_limit", "track_status"),
		}
		c.PasswordHash, c.PasswordScheme = classifyPassword(r.Str("password"))
		ds.Clients = append(ds.Clients, c)
	}
	for _, r := range rows["shd_user"] {
		ds.Admins = append(ds.Admins, &Admin{
			SrcID: r.Int("id"), Username: r.Str("user_login"), Nickname: r.Str("user_nickname"), Email: r.Str("user_email"),
			Phone: r.Str("mobile"), Status: boolInt(r.Int("user_status") == 1), IsSales: r.Int("is_sale") == 1,
		})
	}

	// 分类 / 上游 / 服务器
	// 两级：一级分组在 shd_product_first_groups，商品分组 shd_product_groups.gid 指向它
	// （不是指向同表——早期按同表解析，一级分组整个丢了，还有分组挂错了上级）。
	// headline 是分组名旁边的短标签（国内高防 / BGP高防），tagline 是一句话介绍。
	for _, r := range rows["shd_product_first_groups"] {
		ds.Categories = append(ds.Categories, &Category{SrcID: r.Int("id"), First: true, Name: r.Str("name"), Hidden: r.Int("hidden") == 1, Order: int(r.Int("order"))})
	}
	for _, r := range rows["shd_product_groups"] {
		ds.Categories = append(ds.Categories, &Category{
			SrcID: r.Int("id"), ParentSrcID: r.Int("gid"), ParentIsFirst: true, Name: r.Str("name"),
			Badge: strings.TrimSpace(r.Str("headline")), Description: strings.TrimSpace(r.Str("tagline")),
			Hidden: r.Int("hidden") == 1, Order: int(r.Int("order")),
		})
	}
	for _, r := range rows["shd_zjmf_finance_api"] {
		kind := UpstreamMofangFinance
		if strings.EqualFold(r.Str("type"), "v10") {
			kind = UpstreamZJMF
		}
		secret, unreadable := mfSecret(r.Str("password"))
		ds.Upstreams = append(ds.Upstreams, &Upstream{
			SrcID: r.Int("id"), Name: firstNonEmpty(r.Str("name"), r.Str("hostname")), Kind: kind,
			URL: normalizeURL(r.Str("hostname")), Username: r.Str("username"), Secret: secret, SecretUnreadable: unreadable,
			Status: int(r.Int("status")),
			Extra:  pick(r, "type", "is_resource", "ticket_open", "product_num", "des", "contact_way"),
		})
	}
	for _, r := range rows["shd_servers"] {
		module := firstNonEmpty(r.Str("type"), r.Str("server_type"))
		if strings.EqualFold(r.Str("server_type"), "dcimcloud") && r.Str("type") == "" {
			module = "dcimcloud"
		}
		password, unreadable := mfSecret(r.Str("password"))
		// accesshash 在 3.x 里是模块设置文本（user_prefix:… account_type:admin），不是令牌
		hash := ""
		if LooksLikeToken(r.Str("accesshash")) {
			hash = strings.TrimSpace(r.Str("accesshash"))
		}
		ds.Servers = append(ds.Servers, &Server{
			SrcID: r.Int("id"), Name: r.Str("name"), Module: module, URL: normalizeURL(firstNonEmpty(r.Str("hostname"), r.Str("ip_address"))),
			IP: r.Str("ip_address"), Username: r.Str("username"), Password: password, PasswordUnreadable: unreadable, Hash: hash,
			Port: int(r.Int("port")), Secure: r.Int("secure") == 1, Disabled: r.Int("disabled") == 1, GroupID: r.Int("gid"),
			Raw: pick(r, "server_type", "type", "noc", "max_accounts", "link_status"),
		})
	}

	// 价格：type=product → relid=商品；type=configoptions → relid=子项
	productPrices := map[int64][]Price{}
	subPrices := map[int64][]Price{}
	for _, r := range rows["shd_pricing"] {
		prices := pricesFromColumns(r)
		switch r.Str("type") {
		case "product":
			productPrices[r.Int("relid")] = append(productPrices[r.Int("relid")], prices...)
		case "configoptions":
			subPrices[r.Int("relid")] = append(subPrices[r.Int("relid")], prices...)
		}
	}
	// 可配置项：shd_product_config_options.gid 是**配置组 id**（不是商品 id！），
	// 商品与配置组之间隔着 shd_product_config_links(gid, pid)——一个组可以挂多个商品。
	// 早期版本把 gid 当商品 id 用，导致规格全串到别的商品上。
	// 子项、配置项都按魔方的显示顺序（sort_order / order，再按 id）排：购买页默认选第一个，
	// 按 id 排时「备份数量」第一个是「2个」（收费）而魔方里是「无」，客户不动就多付钱。
	subsByConfig := map[int64][]ConfigSubOption{}
	subName := map[int64]string{}
	for _, r := range sortedRows(rows["shd_product_config_options_sub"], "sort_order") {
		sub := ConfigSubOption{SrcID: r.Int("id"), Name: r.Str("option_name"), Prices: subPrices[r.Int("id")], Hidden: r.Int("hidden") == 1,
			QtyMin: r.Int("qty_minimum"), QtyMax: r.Int("qty_maximum")}
		subsByConfig[r.Int("config_id")] = append(subsByConfig[r.Int("config_id")], sub)
		subName[r.Int("id")] = sub.Name
	}
	optsByGroup := map[int64][]ConfigOption{}
	optName := map[int64]string{}
	optType := map[int64]string{}
	for _, r := range sortedRows(rows["shd_product_config_options"], "order") {
		// 1 下拉 / 2 单选 / 3 是否 / 4 数量；5(系统) 6(CPU/带宽/IP) 8(内存) 10(带宽) 12(区域) 13(数据盘)
		// 这些模块型的也都是「从子项里选一个」，按下拉处理即可
		typ := map[int64]string{1: "dropdown", 2: "radio", 3: "yesno", 4: "quantity"}[r.Int("option_type")]
		if typ == "" {
			typ = "dropdown"
		}
		// 7/9/11/14（数量拖动）、15/18/19（阶梯）这些模块型的是拖动条：有 qty 范围，
		// 子项是数量区间不是可选值，实例里存的是 qty。按下拉读会只剩「数据盘」「默认/增加」这种选项
		if r.Int("qty_maximum") > 0 {
			typ = "quantity"
		}
		co := ConfigOption{SrcID: r.Int("id"), Name: r.Str("option_name"), Type: typ, Options: subsByConfig[r.Int("id")], Hidden: r.Int("hidden") == 1,
			QtyMin: r.Int("qty_minimum"), QtyMax: r.Int("qty_maximum"), Unit: strings.TrimSpace(r.Str("unit"))}
		optsByGroup[r.Int("gid")] = append(optsByGroup[r.Int("gid")], co)
		optName[r.Int("id")] = co.Name
		optType[r.Int("id")] = typ
	}
	optsByProduct := map[int64][]ConfigOption{}
	for _, r := range rows["shd_product_config_links"] {
		if opts := optsByGroup[r.Int("gid")]; len(opts) > 0 {
			optsByProduct[r.Int("pid")] = append(optsByProduct[r.Int("pid")], opts...)
		}
	}
	fieldsByProduct := map[int64][]CustomField{}
	fieldName := map[int64]string{}
	for _, r := range rows["shd_customfields"] {
		cf := CustomField{SrcID: r.Int("id"), Name: r.Str("fieldname"), Type: r.Str("fieldtype"), Description: UnescapeHTMLText(r.Str("description")), Required: r.Int("required") == 1, Options: r.Str("fieldoptions")}
		fieldName[cf.SrcID] = cf.Name
		if r.Str("type") == "product" {
			fieldsByProduct[r.Int("relid")] = append(fieldsByProduct[r.Int("relid")], cf)
		}
	}
	serverByID := map[int64]*Server{}
	for _, sv := range ds.Servers {
		serverByID[sv.SrcID] = sv
	}
	// 商品
	productByID := map[int64]*Product{}
	for _, r := range rows["shd_products"] {
		p := &Product{
			SrcID: r.Int("id"), CategorySrcID: r.Int("gid"), Name: r.Str("name"), Description: UnescapeHTMLText(r.Str("description")),
			Hidden: r.Int("hidden") == 1, Retired: r.Int("retired") == 1, AutoSetup: r.Str("auto_setup") != "",
			StockControl: r.Int("stock_control") == 1, Stock: int(r.Int("qty")), Type: r.Str("type"), Order: int(r.Int("order")),
			ServerGroupID: r.Int("server_group"), Prices: productPrices[r.Int("id")],
			ConfigOptions: optsByProduct[r.Int("id")], CustomFields: fieldsByProduct[r.Int("id")],
			Raw: pick(r, "api_type", "server_type", "upstream_price_type", "upstream_price_value", "rate", "clientscount", "is_truename", "cancel_control", "upstream_price", "upstream_cycle"),
		}
		p.PayType = payTypeFromJSON(r.Str("pay_type"))
		if r.Str("api_type") == "zjmf_api" && r.Int("zjmf_api_id") > 0 {
			p.UpstreamSrcID = r.Int("zjmf_api_id")
			p.UpstreamPID = r.Int("upstream_pid")
		} else if p.ServerGroupID > 0 {
			// 自有服务器组：取组里第一台没禁用的服务器的模块名
			for _, sv := range ds.Servers {
				if sv.GroupID == p.ServerGroupID && !sv.Disabled {
					p.Module, p.ServerSrcID = sv.Module, sv.SrcID
					break
				}
			}
		}
		productByID[p.SrcID] = p
		ds.Products = append(ds.Products, p)
	}

	// 实例
	hostOptions := map[int64]map[string]any{}
	hostOptionIDs := map[int64]map[string]int64{}
	for _, r := range rows["shd_host_config_options"] {
		hid := r.Int("relid")
		if hostOptions[hid] == nil {
			hostOptions[hid] = map[string]any{}
		}
		// 键用配置项的字段名（area|区域 → area），值用子项的机器值（2048|2G → 2048），
		// 与迁移建出来的规格模板 code / spec_options.value 对得上
		code, display := SplitLabel(optName[r.Int("configid")])
		name := code
		if name == "" {
			name = display
		}
		if name == "" {
			name = "option_" + strconv.FormatInt(r.Int("configid"), 10)
		}
		if optType[r.Int("configid")] == "quantity" {
			hostOptions[hid][name] = r.Int("qty")
		} else if sn, ok := subName[r.Int("optionid")]; ok {
			value, sdisplay := SplitLabel(sn)
			if value == "" {
				value = sdisplay
			}
			hostOptions[hid][name] = value
			if hostOptionIDs[hid] == nil {
				hostOptionIDs[hid] = map[string]int64{}
			}
			hostOptionIDs[hid][name] = r.Int("optionid")
		} else {
			hostOptions[hid][name] = r.Int("optionid")
		}
	}
	hostFields := map[int64]map[string]string{}
	for _, r := range rows["shd_customfieldsvalues"] {
		name := fieldName[r.Int("fieldid")]
		if name == "" {
			continue
		}
		hid := r.Int("relid")
		if hostFields[hid] == nil {
			hostFields[hid] = map[string]string{}
		}
		hostFields[hid][name] = r.Str("value")
	}
	for _, r := range rows["shd_host"] {
		h := &Host{
			SrcID: r.Int("id"), ClientSrcID: r.Int("uid"), OrderSrcID: r.Int("orderid"), ProductSrcID: r.Int("productid"), ServerSrcID: r.Int("serverid"),
			Name: r.Str("domain"), Status: normalizeHostStatus(r.Str("domainstatus")), BillingCycle: CycleFromWord(r.Str("billingcycle")),
			FirstPayment: money(r.Str("firstpaymentamount")), RenewAmount: money(r.Str("amount")),
			CreatedAt: r.Int("create_time"), ActiveAt: r.Int("regdate"), DueAt: r.Int("nextduedate"), TerminatedAt: r.Int("termination_date"),
			SuspendedAt: r.Int("suspend_time"), SuspendReason: r.Str("suspendreason"),
			MainIP: firstIP(r.Str("dedicatedip")), ExtraIPs: splitIPList(r.Str("assignedips")), Username: r.Str("username"),
			OS: r.Str("os"), Port: int(r.Int("port")), AutoRenew: r.Int("initiative_renew") == 1,
			Specs: hostOptions[r.Int("id")], SpecOptionIDs: hostOptionIDs[r.Int("id")], CustomFields: hostFields[r.Int("id")],
			Notes: r.Str("notes"), ClientNotes: r.Str("remark"),
			Raw: pick(r, "payment", "dcimid", "dcim_os", "os_url", "percent_value", "agent_client", "upstream_cost", "reinstall_info", "diskusage", "bwusage", "bwlimit"),
		}
		if pw := r.Str("password"); pw != "" {
			if plain, err := DecryptMofangPassword(pw); err == nil {
				h.Password = plain
			} else {
				h.Raw["password_enc_legacy"] = pw // 认不出的加密格式：原样保留，接管后从渠道拉
			}
		}
		if p := productByID[h.ProductSrcID]; p != nil && p.UpstreamSrcID > 0 {
			h.UpstreamSrcID = p.UpstreamSrcID
			h.UpstreamHostID = r.Int("dcimid") // 3.7.6 把上游那边的主机 id 放在 dcimid 里（实测 71/107 台有值）
			if si := r.Str("stream_info"); si != "" {
				var m map[string]any
				if sonic.Unmarshal([]byte(si), &m) == nil {
					if tok, _ := m["token"].(string); tok != "" {
						h.UpstreamToken = tok
					}
				}
			}
		} else if sv := serverByID[h.ServerSrcID]; sv != nil && sv.Module == "dcimcloud" && r.Int("dcimid") > 0 {
			// 自家魔方云：dcimid 就是云主机 id
			h.Raw["cloud_instance_id"] = r.Int("dcimid")
		}
		ds.Hosts = append(ds.Hosts, h)
	}

	// 订单 / 账单 / 余额流水 / 支付流水
	invoiceItems := map[int64][]InvoiceItem{}
	for _, r := range rows["shd_invoice_items"] {
		invoiceItems[r.Int("invoice_id")] = append(invoiceItems[r.Int("invoice_id")], InvoiceItem{
			SrcID: r.Int("id"), HostSrcID: r.Int("rel_id"), Type: r.Str("type"), Description: firstNonEmpty(r.Str("description"), r.Str("description2")), Amount: money(r.Str("amount")),
		})
	}
	invoiceByID := map[int64]*Invoice{}
	for _, r := range rows["shd_invoices"] {
		inv := &Invoice{
			SrcID: r.Int("id"), ClientSrcID: r.Int("uid"), No: r.Str("invoice_num"), Type: r.Str("type"), Status: r.Str("status"),
			Subtotal: money(r.Str("subtotal")), Credit: money(r.Str("credit")), Tax: money(r.Str("tax")), Total: money(r.Str("total")),
			Gateway: r.Str("payment"), CreatedAt: r.Int("create_time"), DueAt: r.Int("due_time"), PaidAt: r.Int("paid_time"), Notes: r.Str("notes"),
			Items: invoiceItems[r.Int("id")],
		}
		invoiceByID[inv.SrcID] = inv
		ds.Invoices = append(ds.Invoices, inv)
	}
	for _, r := range rows["shd_orders"] {
		o := &Order{
			SrcID: r.Int("id"), ClientSrcID: r.Int("uid"), No: r.Str("ordernum"), Amount: money(r.Str("amount")), Gateway: r.Str("payment"),
			PromoCode: r.Str("promo_code"), CreatedAt: r.Int("create_time"), PaidAt: r.Int("pay_time"), Notes: r.Str("notes"),
			Raw: pick(r, "promo_type", "promo_value", "invoiceid"),
		}
		inv := invoiceByID[r.Int("invoiceid")]
		o.Status, o.PaidAt = mofang3OrderState(r.Str("status"), r.Int("pay_time"), inv)
		o.Type = "new"
		if inv != nil {
			switch inv.Type {
			case "renew":
				o.Type = "renew"
			case "upgrade":
				o.Type = "upgrade"
			case "recharge":
				o.Type = "recharge"
			}
			for _, it := range inv.Items {
				o.Items = append(o.Items, OrderItem{SrcID: it.SrcID, HostSrcID: it.HostSrcID, Type: it.Type, Description: it.Description, Amount: it.Amount})
			}
		}
		ds.Orders = append(ds.Orders, o)
	}
	for _, r := range rows["shd_credit"] {
		ds.CreditLogs = append(ds.CreditLogs, &CreditLog{
			SrcID: r.Int("id"), ClientSrcID: r.Int("uid"), Amount: money(r.Str("amount")), Balance: money(r.Str("balance")),
			Description: UnescapeHTMLText(r.Str("description")), RelSrcID: r.Int("relid"), CreatedAt: r.Int("create_time"),
		})
	}
	for _, r := range rows["shd_pay_log"] {
		t := &Transaction{SrcID: r.Int("id"), InvoiceSrcID: r.Int("invoice_id"), Gateway: r.Str("payment"), Amount: money(r.Str("amount")), TransNo: r.Str("trans_id"), CreatedAt: r.Int("create_time")}
		if inv := invoiceByID[t.InvoiceSrcID]; inv != nil {
			t.ClientSrcID = inv.ClientSrcID
		}
		ds.Transactions = append(ds.Transactions, t)
	}

	// 工单
	statusTitle := map[int64]string{}
	for _, r := range rows["shd_ticket_status"] {
		statusTitle[r.Int("id")] = r.Str("title")
	}
	for _, r := range rows["shd_ticket_department"] {
		ds.TicketDepts = append(ds.TicketDepts, &TicketDept{SrcID: r.Int("id"), Name: r.Str("name"), Hidden: r.Int("hidden") == 1})
	}
	replies := map[int64][]TicketReply{}
	for _, r := range rows["shd_ticket_reply"] {
		replies[r.Int("tid")] = append(replies[r.Int("tid")], TicketReply{
			SrcID: r.Int("id"), ByAdmin: r.Int("admin_id") > 0 || r.Str("admin") != "", AdminSrcID: r.Int("admin_id"), AdminName: r.Str("admin"),
			Content: r.Str("content"), Attachments: splitAttachments(r.Str("attachment")), CreatedAt: r.Int("create_time"),
		})
	}
	for _, r := range rows["shd_ticket"] {
		t := &Ticket{
			SrcID: r.Int("id"), ClientSrcID: r.Int("uid"), HostSrcID: r.Int("host_id"), DeptSrcID: r.Int("dptid"), No: r.Str("tid"),
			Title: r.Str("title"), Content: UnescapeHTMLText(r.Str("content")), Priority: r.Str("priority"), AdminSrcID: r.Int("admin_id"), Rating: int(r.Int("star")),
			CreatedAt: r.Int("create_time"), LastReplyAt: r.Int("last_reply_time"), Attachments: splitAttachments(r.Str("attachment")),
			Replies: replies[r.Int("id")],
		}
		t.Status = ticketStatusFromTitle(statusTitle[r.Int("status")])
		ds.Tickets = append(ds.Tickets, t)
	}

	// 优惠码 / 知识库
	for _, r := range rows["shd_promo_code"] {
		pc := &PromoCode{
			SrcID: r.Int("id"), Code: r.Str("code"), Type: r.Str("type"), Value: money(r.Str("value")), Recurring: r.Int("recurring") == 1,
			StartAt: r.Int("start_time"), EndAt: r.Int("expiration_time"), MaxUses: int(r.Int("max_times")), Used: int(r.Int("used")), Notes: r.Str("notes"),
			Enabled: r.Int("expiration_time") == 0 || r.Int("expiration_time") > 0,
		}
		for _, s := range strings.Split(r.Str("appliesto"), ",") {
			if n, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64); err == nil && n > 0 {
				pc.Products = append(pc.Products, n)
			}
		}
		ds.PromoCodes = append(ds.PromoCodes, pc)
	}
	for _, r := range rows["shd_knowledge_base"] {
		ds.Articles = append(ds.Articles, &Article{SrcID: r.Int("id"), Kind: "kb", Title: r.Str("title"), Content: UnescapeHTMLText(r.Str("article")), Hidden: r.Int("hidden") == 1, CreatedAt: r.Int("create_time")})
	}
	sortDataset(ds)
	return ds, nil
}

// pricesFromColumns WHMCS 式按周期列的价格行 → []Price（-1 表示该周期未启用）。
func pricesFromColumns(r *mysqldump.Record) []Price {
	cols := []struct{ col, setup, cycle string }{
		{"monthly", "msetupfee", "monthly"}, {"quarterly", "qsetupfee", "quarterly"}, {"semiannually", "ssetupfee", "semiannually"},
		{"annually", "asetupfee", "annually"}, {"biennially", "bsetupfee", "biennially"}, {"triennially", "tsetupfee", "triennially"},
		{"hour", "hsetupfee", "hourly"}, {"day", "dsetupfee", "daily"}, {"onetime", "osetupfee", "onetime"}, {"ontrial", "ontrialfee", "ontrial"},
	}
	var out []Price
	for _, c := range cols {
		v, ok := r.Get(c.col)
		if !ok {
			continue
		}
		f, err := strconv.ParseFloat(strings.TrimSpace(v), 64)
		if err != nil || f < 0 {
			continue
		}
		out = append(out, Price{Cycle: c.cycle, Price: money(v), SetupFee: money(r.Str(c.setup))})
	}
	return out
}

// payTypeFromJSON shd_products.pay_type 是 JSON：{"pay_type":"recurring|onetime|free", ...}
func payTypeFromJSON(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return "recurring"
	}
	var m map[string]any
	if sonic.Unmarshal([]byte(s), &m) == nil {
		if v, _ := m["pay_type"].(string); v != "" {
			switch v {
			case "recurring", "recurring_prepayment", "recurring_postpaid":
				return "recurring"
			case "onetime", "free":
				return v
			case "ontrial":
				return "trial"
			}
			return v
		}
	}
	switch s {
	case "recurring", "onetime", "free":
		return s
	}
	return "recurring"
}

func normalizeHostStatus(s string) string {
	switch strings.TrimSpace(s) {
	case "Active":
		return HostActive
	case "Suspended":
		return HostSuspended
	case "Pending":
		return HostPending
	case "Unpaid":
		return HostUnpaid
	case "Deleted", "Terminated":
		return HostDeleted
	case "Cancelled", "Fraud":
		return HostCancelled
	case "Failed":
		return HostFailed
	}
	return strings.TrimSpace(s)
}

func ticketStatusFromTitle(t string) string {
	switch {
	case strings.Contains(t, "关闭"), strings.Contains(t, "完成"), strings.Contains(t, "已解决"), strings.EqualFold(t, "closed"):
		return "closed"
	case strings.Contains(t, "等待"), strings.Contains(t, "待"), strings.EqualFold(t, "pending"):
		return "pending"
	case t == "":
		return "closed"
	}
	return "open"
}

// classifyPassword 认哈希格式。
func classifyPassword(h string) (string, PasswordScheme) {
	h = strings.TrimSpace(h)
	switch {
	case h == "":
		return "", PasswordUnknown
	case strings.HasPrefix(h, "###") && len(h) == 35:
		return h, PasswordZJMF
	case len(h) == 32 && isHex(h):
		return h, PasswordZJMFPlain
	case strings.HasPrefix(h, "$2y$"), strings.HasPrefix(h, "$2a$"), strings.HasPrefix(h, "$2b$"):
		return h, PasswordBcrypt
	}
	return h, PasswordUnknown
}

func isHex(s string) bool {
	for _, c := range s {
		if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}

func splitAttachments(s string) []string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	if strings.HasPrefix(s, "[") {
		var arr []any
		if sonic.Unmarshal([]byte(s), &arr) == nil {
			var out []string
			for _, a := range arr {
				switch v := a.(type) {
				case string:
					out = append(out, v)
				case map[string]any:
					for _, k := range []string{"url", "path", "file", "name"} {
						if sv, _ := v[k].(string); sv != "" {
							out = append(out, sv)
							break
						}
					}
				}
			}
			return out
		}
	}
	return strings.Split(s, ",")
}

func splitIPList(s string) []string {
	var out []string
	for _, p := range strings.FieldsFunc(s, func(r rune) bool { return r == ',' || r == '\n' || r == ' ' || r == ';' }) {
		if p = strings.TrimSpace(p); p != "" {
			out = append(out, p)
		}
	}
	return out
}

func firstIP(s string) string {
	l := splitIPList(s)
	if len(l) == 0 {
		return ""
	}
	return l[0]
}

func normalizeURL(u string) string {
	u = strings.TrimSpace(u)
	if u == "" {
		return ""
	}
	if !strings.HasPrefix(u, "http://") && !strings.HasPrefix(u, "https://") {
		u = "https://" + u
	}
	return strings.TrimRight(u, "/")
}

// mofang3OrderState 订单付没付、什么时候付的。
//
// 订单自己的状态说的是开没开通（Pending 待处理 / Active / Completed / Cancelled / Fraud），钱收没收看关联账单：
// 客户付了、还没开通的单是 Pending；管理员没收钱就开通的单是 Active，账单还挂着未付。
// pay_time 很多站整列是空的，付款时间也在账单上。没有关联账单时只能按订单自己的状态算。
func mofang3OrderState(status string, payTime int64, inv *Invoice) (string, int64) {
	invStatus := ""
	if inv != nil {
		invStatus = strings.ToLower(inv.Status)
		if payTime <= 0 {
			payTime = inv.PaidAt
		}
	}
	switch {
	case status == "Refunded" || invStatus == "refunded":
		return "Refunded", payTime
	case status == "Cancelled" || status == "Fraud" || status == "":
		return "Cancelled", payTime
	case payTime > 0 || invStatus == "paid":
		return "Paid", payTime
	case inv == nil && (status == "Active" || status == "Completed" || status == "Paid"):
		return "Paid", 0
	case status == "Pending" || status == "Unpaid" || inv != nil:
		return "Unpaid", 0
	}
	return "Cancelled", 0
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if strings.TrimSpace(v) != "" {
			return v
		}
	}
	return ""
}

// sortedRows 按 (col, id) 升序的副本（不动原切片）。
func sortedRows(rs []*mysqldump.Record, col string) []*mysqldump.Record {
	out := append([]*mysqldump.Record(nil), rs...)
	sort.SliceStable(out, func(i, j int) bool {
		a, b := out[i].Int(col), out[j].Int(col)
		if a != b {
			return a < b
		}
		return out[i].Int("id") < out[j].Int("id")
	})
	return out
}

func firstStr(r *mysqldump.Record, cols ...string) string {
	for _, c := range cols {
		if v, ok := r.Get(c); ok && v != "" {
			return v
		}
	}
	return ""
}

// pick 把若干原始列收进 Raw（存在且非空的才收）。
func pick(r *mysqldump.Record, cols ...string) map[string]any {
	m := map[string]any{}
	for _, c := range cols {
		if v, ok := r.Get(c); ok && v != "" {
			m[c] = v
		}
	}
	return m
}

func boolInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

func setOf(names ...string) map[string]bool {
	m := make(map[string]bool, len(names))
	for _, n := range names {
		m[n] = true
	}
	return m
}

func sprintf(f string, a ...any) string {
	return strings.TrimSpace(fmtSprintf(f, a...))
}

// sortDataset 各切片按来源 id 升序，写入顺序稳定。
func sortDataset(ds *Dataset) {
	sort.Slice(ds.Groups, func(i, j int) bool { return ds.Groups[i].SrcID < ds.Groups[j].SrcID })
	sort.Slice(ds.Clients, func(i, j int) bool { return ds.Clients[i].SrcID < ds.Clients[j].SrcID })
	sort.Slice(ds.Admins, func(i, j int) bool { return ds.Admins[i].SrcID < ds.Admins[j].SrcID })
	// 一级分组与商品分组各自编号，按 id 排之前先按「是不是一级」分开，不然两张表的行会交错
	sort.Slice(ds.Categories, func(i, j int) bool {
		a, b := ds.Categories[i], ds.Categories[j]
		if a.First != b.First {
			return a.First
		}
		return a.SrcID < b.SrcID
	})
	sort.Slice(ds.Upstreams, func(i, j int) bool { return ds.Upstreams[i].SrcID < ds.Upstreams[j].SrcID })
	sort.Slice(ds.Servers, func(i, j int) bool { return ds.Servers[i].SrcID < ds.Servers[j].SrcID })
	sort.Slice(ds.Products, func(i, j int) bool { return ds.Products[i].SrcID < ds.Products[j].SrcID })
	sort.Slice(ds.Hosts, func(i, j int) bool { return ds.Hosts[i].SrcID < ds.Hosts[j].SrcID })
	sort.Slice(ds.Orders, func(i, j int) bool { return ds.Orders[i].SrcID < ds.Orders[j].SrcID })
	sort.Slice(ds.Invoices, func(i, j int) bool { return ds.Invoices[i].SrcID < ds.Invoices[j].SrcID })
	sort.Slice(ds.CreditLogs, func(i, j int) bool { return ds.CreditLogs[i].SrcID < ds.CreditLogs[j].SrcID })
	sort.Slice(ds.Transactions, func(i, j int) bool { return ds.Transactions[i].SrcID < ds.Transactions[j].SrcID })
	sort.Slice(ds.TicketDepts, func(i, j int) bool { return ds.TicketDepts[i].SrcID < ds.TicketDepts[j].SrcID })
	sort.Slice(ds.Tickets, func(i, j int) bool { return ds.Tickets[i].SrcID < ds.Tickets[j].SrcID })
	sort.Slice(ds.PromoCodes, func(i, j int) bool { return ds.PromoCodes[i].SrcID < ds.PromoCodes[j].SrcID })
	sort.Slice(ds.Articles, func(i, j int) bool { return ds.Articles[i].SrcID < ds.Articles[j].SrcID })
	for _, t := range ds.Tickets {
		sort.Slice(t.Replies, func(i, j int) bool { return t.Replies[i].SrcID < t.Replies[j].SrcID })
	}
}
