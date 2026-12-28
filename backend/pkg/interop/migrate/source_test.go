package migrate

import (
	"encoding/base64"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// 合成一段最小的 3.x 备份：客户 / 商品(含定价) / 上游 / 服务器 / 实例 / 订单+账单 / 工单
var miniMofang3 = "CREATE TABLE `shd_configuration` (`id` int(11), `setting` varchar(50), `value` text);\n" +
	"INSERT INTO `shd_configuration` VALUES (1,'SystemVersion','3.7.6'),(2,'SystemURL','https://old.example.com');\n" +
	"CREATE TABLE `shd_clients` (`id` int(11), `username` varchar(50), `email` varchar(100), `phonenumber` varchar(20), `phone_code` int(11), `companyname` varchar(100), `password` varchar(64), `credit` decimal(10,2), `status` tinyint(1), `create_time` int(11), `sale_id` int(11), `groupid` int(11), `initiative_renew` tinyint(1), `api_open` tinyint(1));\n" +
	"INSERT INTO `shd_clients` VALUES (1,'alice','a@x.com','13800000000',86,'ACME','###" + strings.Repeat("a", 32) + "',12.50,1,1700000000,3,2,1,0),(2,'bob','','','86','','" + strings.Repeat("b", 32) + "',-3.00,0,1700000001,0,0,0,1);\n" +
	"CREATE TABLE `shd_zjmf_finance_api` (`id` int(11), `hostname` varchar(255), `username` varchar(50), `password` varchar(255), `status` tinyint(1), `name` varchar(50), `type` varchar(20));\n" +
	"INSERT INTO `shd_zjmf_finance_api` VALUES (7,'up.example.com','agent','plainpw',1,'上游A','zjmf_api'),(8,'https://v10.example.com/','agent2','x',1,'上游B','v10');\n" +
	"CREATE TABLE `shd_servers` (`id` int(11), `gid` int(11), `name` varchar(50), `ip_address` varchar(50), `hostname` varchar(100), `username` varchar(50), `password` varchar(100), `accesshash` varchar(100), `port` int(11), `secure` tinyint(1), `disabled` tinyint(1), `server_type` varchar(20), `type` varchar(20));\n" +
	"INSERT INTO `shd_servers` VALUES (16,14,'魔方云','','mfy.example.com/abc','root','" + EncryptMofangPassword("cloudpw") + "','tok',0,1,0,'dcimcloud',''),(5,1,'宝塔','1.1.1.1','','bt','pw','',8888,0,0,'normal','baota');\n" +
	// 两级分组：一级在 shd_product_first_groups，shd_product_groups.gid 指向它。
	// 商品分组 1 与一级分组 1 编号相同——分组 2 的 gid=1 是「大陆 | 云服务器」，不是商品分组「云服务器」
	"CREATE TABLE `shd_product_first_groups` (`id` int(10), `name` varchar(100), `hidden` tinyint(1), `order` int(11));\n" +
	"INSERT INTO `shd_product_first_groups` VALUES (1,'大陆 | 云服务器',0,-16),(2,'海外 | 云服务器',1,-23);\n" +
	"CREATE TABLE `shd_product_groups` (`id` int(11), `name` varchar(50), `headline` varchar(100), `tagline` varchar(100), `hidden` tinyint(1), `order` int(11), `gid` int(11));\n" +
	"INSERT INTO `shd_product_groups` VALUES (1,'云服务器','','',0,1,0),(2,'十堰',' 国内高防 ','武当云谷大数据中心，提供300GB DDoS防护',0,2,1);\n" +
	"CREATE TABLE `shd_products` (`id` int(11), `type` varchar(20), `gid` int(11), `name` varchar(100), `description` text, `hidden` tinyint(1), `stock_control` tinyint(1), `qty` int(11), `pay_type` text, `auto_setup` varchar(20), `server_group` int(11), `order` int(11), `retired` tinyint(1), `api_type` varchar(20), `zjmf_api_id` int(11), `upstream_pid` int(11));\n" +
	"INSERT INTO `shd_products` VALUES (67,'dcimcloud',2,'十堰电信 - A','desc',0,0,0,'{\"pay_type\":\"recurring\"}','payment',14,1,0,'normal',0,0),(68,'dcim',2,'转售机','',0,0,0,'{\"pay_type\":\"recurring\"}','payment',0,2,0,'zjmf_api',7,99);\n" +
	"CREATE TABLE `shd_pricing` (`id` int(11), `type` enum('product','configoptions'), `currency` int(11), `relid` int(11), `msetupfee` decimal(10,2), `monthly` decimal(10,2), `quarterly` decimal(10,2), `annually` decimal(10,2), `onetime` decimal(10,2), `hour` decimal(10,2));\n" +
	"INSERT INTO `shd_pricing` VALUES (1,'product',1,67,0.00,49.00,-1.00,500.00,-1.00,-1.00),(2,'configoptions',1,501,0.00,5.00,-1.00,-1.00,-1.00,-1.00);\n" +
	"CREATE TABLE `shd_product_config_options` (`id` int(11), `gid` int(11), `option_name` varchar(50), `option_type` tinyint(1), `hidden` tinyint(1));\n" +
	"INSERT INTO `shd_product_config_options` VALUES (50,121,'memory|内存',1,0),(51,121,'IP数量',4,0);\n" +
	// gid 是配置组 id，商品与配置组之间隔着 links 表（真 3.7.6 就是这个结构）
	"CREATE TABLE `shd_product_config_links` (`id` int(11), `gid` int(11), `pid` int(11));\n" +
	"INSERT INTO `shd_product_config_links` VALUES (1,121,67);\n" +
	"CREATE TABLE `shd_product_config_options_sub` (`id` int(11), `config_id` int(11), `option_name` varchar(50), `hidden` tinyint(1));\n" +
	"INSERT INTO `shd_product_config_options_sub` VALUES (501,50,'2048|2G',0),(502,50,'4096|4G',0);\n" +
	"CREATE TABLE `shd_host` (`id` int(11), `uid` int(11), `orderid` int(11), `productid` int(11), `serverid` int(11), `regdate` int(11), `domain` varchar(100), `firstpaymentamount` decimal(10,2), `amount` decimal(10,2), `billingcycle` text, `nextduedate` int(11), `termination_date` int(11), `domainstatus` enum('Pending','Active','Suspended','Terminated','Cancelled','Fraud','Deleted'), `username` varchar(50), `password` varchar(100), `dedicatedip` text, `assignedips` text, `create_time` int(11), `suspend_time` int(11), `suspendreason` text, `os` varchar(50), `port` int(11), `initiative_renew` tinyint(1), `dcimid` int(11), `stream_info` varchar(255), `notes` text, `remark` text);\n" +
	"INSERT INTO `shd_host` VALUES (100,1,10,67,16,1700000000,'vm-a',49.00,49.00,'monthly',1800000000,0,'Active','root','','1.2.3.4','5.6.7.8,9.9.9.9',1700000000,0,'','Debian 12',22,1,777,'','',''),(101,1,11,68,0,1700000000,'up-b',240.00,240.00,'annually',1800000000,0,'Suspended','','','','',1700000000,1700500000,'欠费','',0,0,3294,'{\"token\":\"tok123\"}','',''),(102,2,12,67,16,0,'old',0,0,'free',0,1600000000,'Deleted','','','','',1590000000,0,'','',0,0,0,'','','');\n" +
	"CREATE TABLE `shd_host_config_options` (`id` int(11), `relid` int(11), `configid` int(11), `optionid` int(11), `qty` int(11));\n" +
	"INSERT INTO `shd_host_config_options` VALUES (1,100,50,502,0),(2,100,51,0,3);\n" +
	"CREATE TABLE `shd_orders` (`id` int(11), `uid` int(11), `ordernum` varchar(50), `status` varchar(20), `pay_time` int(11), `create_time` int(11), `amount` decimal(10,2), `payment` varchar(50), `promo_code` varchar(50), `invoiceid` int(11), `notes` varchar(255));\n" +
	"INSERT INTO `shd_orders` VALUES (10,1,'ORD10','Active',1700000100,1700000000,49.00,'AliPay','',900,''),(11,1,'ORD11','Pending',0,1700000000,240.00,'','',901,'');\n" +
	"CREATE TABLE `shd_invoices` (`id` int(11), `uid` int(11), `invoice_num` text, `create_time` int(11), `due_time` int(11), `paid_time` int(11), `subtotal` decimal(10,2), `credit` decimal(10,2), `tax` decimal(10,2), `total` decimal(10,2), `status` text, `payment` varchar(50), `notes` text, `type` varchar(20));\n" +
	"INSERT INTO `shd_invoices` VALUES (900,1,'INV900',1700000000,1700100000,1700000100,49.00,0,0,49.00,'Paid','AliPay','','product'),(901,1,'INV901',1700000000,1700100000,0,240.00,0,0,240.00,'Unpaid','','','upgrade');\n" +
	"CREATE TABLE `shd_invoice_items` (`id` int(11), `invoice_id` int(11), `uid` int(11), `type` varchar(20), `rel_id` int(11), `description` text, `amount` decimal(10,2));\n" +
	"INSERT INTO `shd_invoice_items` VALUES (1,900,1,'host',100,'十堰电信 - A (2024-01-01 - 2024-02-01)',49.00),(2,901,1,'upgrade',101,'升级',240.00);\n" +
	"CREATE TABLE `shd_credit` (`id` int(11), `uid` int(11), `create_time` int(11), `description` text, `amount` decimal(10,2), `relid` int(11), `balance` decimal(10,2));\n" +
	"INSERT INTO `shd_credit` VALUES (1,1,1700000000,'充值',100.00,0,100.00);\n" +
	"CREATE TABLE `shd_ticket_department` (`id` int(11), `name` varchar(50), `hidden` tinyint(1));\n" +
	"INSERT INTO `shd_ticket_department` VALUES (1,'技术支持',0);\n" +
	"CREATE TABLE `shd_ticket_status` (`id` int(11), `title` varchar(50));\n" +
	"INSERT INTO `shd_ticket_status` VALUES (1,'打开'),(4,'已关闭');\n" +
	"CREATE TABLE `shd_ticket` (`id` int(11), `tid` varchar(20), `dptid` int(11), `uid` int(11), `host_id` int(11), `title` varchar(100), `content` text, `status` int(11), `priority` varchar(20), `admin_id` tinyint(1), `attachment` text, `last_reply_time` int(11), `create_time` int(11), `star` tinyint(1));\n" +
	"INSERT INTO `shd_ticket` VALUES (5,'T5',1,1,100,'机器打不开','help',4,'high',3,'',1700000500,1700000400,5);\n" +
	"CREATE TABLE `shd_ticket_reply` (`id` int(11), `tid` int(11), `uid` int(11), `create_time` int(11), `content` text, `admin` varchar(50), `admin_id` int(11), `attachment` text);\n" +
	"INSERT INTO `shd_ticket_reply` VALUES (1,5,1,1700000450,'已处理','admin',3,'[\"a.png\"]');\n" +
	"CREATE TABLE `shd_user` (`id` bigint(20), `user_status` tinyint(1), `user_login` varchar(50), `user_pass` varchar(64), `user_nickname` varchar(50), `user_email` varchar(100), `mobile` varchar(20), `is_sale` tinyint(1));\n" +
	"INSERT INTO `shd_user` VALUES (3,1,'admin','###x','管理员','ad@x.com','',1);\n"

func TestMofang3Source(t *testing.T) {
	if Detect([]string{"shd_clients", "shd_host"}) != SystemMofang3 || Detect([]string{"idcsmart_client", "idcsmart_host"}) != SystemZJMF10 || Detect([]string{"x"}) != "" {
		t.Fatal("Detect")
	}
	src, err := NewSource(SystemMofang3)
	if err != nil {
		t.Fatal(err)
	}
	ds, err := Load(strings.NewReader(miniMofang3), src)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if ds.System != SystemMofang3 || ds.Version != "3.7.6" || ds.Meta["site_url"] != "https://old.example.com" {
		t.Fatalf("meta = %s %s %v", ds.System, ds.Version, ds.Meta)
	}
	// 客户
	if len(ds.Clients) != 2 {
		t.Fatalf("clients = %d", len(ds.Clients))
	}
	a := ds.Clients[0]
	if a.Username != "alice" || a.Email != "a@x.com" || a.Company != "ACME" || a.Credit != "12.50" || a.Status != 1 || a.PasswordScheme != PasswordZJMF || a.SalesAdminSrcID != 3 || a.GroupSrcID != 2 || !a.AutoRenew {
		t.Fatalf("alice = %+v", a)
	}
	if ds.Clients[1].PasswordScheme != PasswordZJMFPlain || ds.Clients[1].Credit != "-3.00" || ds.Clients[1].Status != 0 {
		t.Fatalf("bob = %+v", ds.Clients[1])
	}
	// 上游 / 服务器
	if len(ds.Upstreams) != 2 || ds.Upstreams[0].Kind != UpstreamMofangFinance || ds.Upstreams[0].URL != "https://up.example.com" || ds.Upstreams[0].Secret != "plainpw" || ds.Upstreams[1].Kind != UpstreamZJMF || ds.Upstreams[1].URL != "https://v10.example.com" {
		t.Fatalf("upstreams = %+v %+v", ds.Upstreams[0], ds.Upstreams[1])
	}
	var cloud *Server
	for _, s := range ds.Servers {
		if s.SrcID == 16 {
			cloud = s
		}
	}
	if cloud == nil || cloud.Module != "dcimcloud" || cloud.Password != "cloudpw" || cloud.URL != "https://mfy.example.com/abc" || !cloud.Secure {
		t.Fatalf("cloud server = %+v", cloud)
	}
	// 分类：一级分组单独标出来，商品分组挂到一级分组上；headline → 角标，tagline → 描述
	if len(ds.Categories) != 4 {
		t.Fatalf("categories = %d", len(ds.Categories))
	}
	f1, f2, g1, g2 := ds.Categories[0], ds.Categories[1], ds.Categories[2], ds.Categories[3]
	if !f1.First || f1.SrcID != 1 || f1.Name != "大陆 | 云服务器" || f1.Hidden || f1.Order != -16 || !f2.First || !f2.Hidden {
		t.Fatalf("first groups = %+v %+v", f1, f2)
	}
	if g1.First || g1.ParentSrcID != 0 || g1.Badge != "" {
		t.Fatalf("group 1 = %+v", g1)
	}
	if g2.First || g2.ParentSrcID != 1 || !g2.ParentIsFirst || g2.Badge != "国内高防" || g2.Description != "武当云谷大数据中心，提供300GB DDoS防护" {
		t.Fatalf("group 2 = %+v", g2)
	}
	// 商品：定价按周期列（-1 跳过）、配置项、开通路由
	if len(ds.Products) != 2 {
		t.Fatalf("products = %d", len(ds.Products))
	}
	p := ds.Products[0]
	if p.Name != "十堰电信 - A" || p.PayType != "recurring" || !p.AutoSetup || p.Module != "dcimcloud" || p.ServerSrcID != 16 || p.CategorySrcID != 2 {
		t.Fatalf("product 67 = %+v", p)
	}
	if len(p.Prices) != 2 || p.Prices[0].Cycle != "monthly" || p.Prices[0].Price != "49.00" || p.Prices[1].Cycle != "annually" || p.Prices[1].Price != "500.00" {
		t.Fatalf("prices = %+v", p.Prices)
	}
	// 配置项经 shd_product_config_links 从配置组挂到商品；名字与子项保持来源原样（「字段|显示名」），
	// 拆分在写入层做（migration_service.writeProductSpecs）
	if len(p.ConfigOptions) != 2 || p.ConfigOptions[0].Name != "memory|内存" || p.ConfigOptions[0].Type != "dropdown" ||
		len(p.ConfigOptions[0].Options) != 2 || p.ConfigOptions[0].Options[0].Name != "2048|2G" ||
		p.ConfigOptions[0].Options[0].Prices[0].Price != "5.00" || p.ConfigOptions[1].Type != "quantity" {
		t.Fatalf("config options = %+v", p.ConfigOptions)
	}
	up := ds.Products[1]
	if up.UpstreamSrcID != 7 || up.UpstreamPID != 99 || up.Module != "" {
		t.Fatalf("upstream product = %+v", up)
	}
	// 实例
	if len(ds.Hosts) != 3 {
		t.Fatalf("hosts = %d", len(ds.Hosts))
	}
	h := ds.Hosts[0]
	if h.Status != HostActive || h.BillingCycle != "monthly" || h.MainIP != "1.2.3.4" || len(h.ExtraIPs) != 2 || h.OS != "Debian 12" || h.Port != 22 || !h.AutoRenew || h.RenewAmount != "49.00" {
		t.Fatalf("host 100 = %+v", h)
	}
	// 键用字段名、值用机器值（与迁移建出来的规格模板对应）
	if h.Specs["memory"] != "4096" || h.Specs["IP数量"] != int64(3) || h.Raw["cloud_instance_id"] != int64(777) {
		t.Fatalf("host 100 specs/raw = %v %v", h.Specs, h.Raw)
	}
	h2 := ds.Hosts[1]
	if h2.Status != HostSuspended || h2.UpstreamSrcID != 7 || h2.UpstreamHostID != 3294 || h2.UpstreamToken != "tok123" || h2.BillingCycle != "annually" || h2.SuspendReason != "欠费" {
		t.Fatalf("host 101 = %+v", h2)
	}
	if ds.Hosts[2].Status != HostDeleted || ds.Hosts[2].BillingCycle != "free" {
		t.Fatalf("host 102 = %+v", ds.Hosts[2])
	}
	// 订单：状态、类型来自账单、明细来自账单项
	if len(ds.Orders) != 2 || ds.Orders[0].Status != "Paid" || ds.Orders[0].Type != "new" || len(ds.Orders[0].Items) != 1 || ds.Orders[0].Items[0].HostSrcID != 100 || ds.Orders[1].Status != "Unpaid" || ds.Orders[1].Type != "upgrade" {
		t.Fatalf("orders = %+v %+v", ds.Orders[0], ds.Orders[1])
	}
	if len(ds.Invoices) != 2 || len(ds.CreditLogs) != 1 || ds.CreditLogs[0].Balance != "100.00" {
		t.Fatalf("history = %d %d", len(ds.Invoices), len(ds.CreditLogs))
	}
	// 工单
	if len(ds.Tickets) != 1 || ds.Tickets[0].Status != "closed" || ds.Tickets[0].Rating != 5 || len(ds.Tickets[0].Replies) != 1 || !ds.Tickets[0].Replies[0].ByAdmin || ds.Tickets[0].Replies[0].Attachments[0] != "a.png" || ds.Tickets[0].HostSrcID != 100 {
		t.Fatalf("tickets = %+v", ds.Tickets[0])
	}
	if len(ds.TicketDepts) != 1 || len(ds.Admins) != 1 || !ds.Admins[0].IsSales {
		t.Fatalf("depts/admins")
	}
	// 探测
	probe, err := ProbeDump(strings.NewReader(miniMofang3))
	if err != nil || probe.System != SystemMofang3 || probe.TotalRows == 0 {
		t.Fatalf("probe = %+v err=%v", probe, err)
	}
}

// 魔方的拖动条（7 附加IP、14 数据盘、15/18/19 阶梯…）有 qty 范围：按数量型读，带上范围、单位、
// 各子项的数量区间；实例里存的是数量。原先按下拉读，只剩一个「1个」选项、客户默认就被加价。
func TestMofang3Source_RangeOption(t *testing.T) {
	dump := strings.Replace(miniMofang3,
		"CREATE TABLE `shd_product_config_options` (`id` int(11), `gid` int(11), `option_name` varchar(50), `option_type` tinyint(1), `hidden` tinyint(1));\n"+
			"INSERT INTO `shd_product_config_options` VALUES (50,121,'memory|内存',1,0),(51,121,'IP数量',4,0);\n",
		"CREATE TABLE `shd_product_config_options` (`id` int(11), `gid` int(11), `option_name` varchar(50), `option_type` tinyint(1), `hidden` tinyint(1), `qty_minimum` int(11), `qty_maximum` int(11), `unit` varchar(20));\n"+
			"INSERT INTO `shd_product_config_options` VALUES (50,121,'memory|内存',1,0,0,0,''),(51,121,'ip_num|附加IP数量',7,0,0,256,' 个 ');\n", 1)
	dump = strings.Replace(dump,
		"CREATE TABLE `shd_product_config_options_sub` (`id` int(11), `config_id` int(11), `option_name` varchar(50), `hidden` tinyint(1));\n"+
			"INSERT INTO `shd_product_config_options_sub` VALUES (501,50,'2048|2G',0),(502,50,'4096|4G',0);\n",
		"CREATE TABLE `shd_product_config_options_sub` (`id` int(11), `config_id` int(11), `option_name` varchar(50), `hidden` tinyint(1), `qty_minimum` int(11), `qty_maximum` int(11));\n"+
			"INSERT INTO `shd_product_config_options_sub` VALUES (501,50,'2048|2G',0,0,0),(502,50,'4096|4G',0,0,0),(503,51,'1|1个',0,0,256);\n", 1)
	if !strings.Contains(dump, "`qty_maximum`") {
		t.Fatal("夹具没替换上")
	}
	src, _ := NewSource(SystemMofang3)
	ds, err := Load(strings.NewReader(dump), src)
	if err != nil {
		t.Fatal(err)
	}
	ip := ds.Products[0].ConfigOptions[1]
	if ip.Type != "quantity" || ip.QtyMin != 0 || ip.QtyMax != 256 || ip.Unit != "个" || len(ip.Options) != 1 || ip.Options[0].QtyMax != 256 {
		t.Fatalf("附加IP = %+v", ip)
	}
	if mem := ds.Products[0].ConfigOptions[0]; mem.Type != "dropdown" || mem.QtyMax != 0 {
		t.Fatalf("没有范围的照旧是下拉：%+v", mem)
	}
	for _, h := range ds.Hosts {
		if h.SrcID == 100 && h.Specs["ip_num"] != int64(3) {
			t.Fatalf("实例里存数量：%v", h.Specs)
		}
	}
}

// 配置项与子项按魔方的显示顺序（order / sort_order，再按 id）读：购买页默认选第一个子项，
// 3.7.6 备份里「备份数量」按 id 第一个是「2个」（收费），魔方显示的第一个是「无」。
func TestMofang3Source_DisplayOrder(t *testing.T) {
	dump := strings.Replace(miniMofang3,
		"CREATE TABLE `shd_product_config_options` (`id` int(11), `gid` int(11), `option_name` varchar(50), `option_type` tinyint(1), `hidden` tinyint(1));\n"+
			"INSERT INTO `shd_product_config_options` VALUES (50,121,'memory|内存',1,0),(51,121,'IP数量',4,0);\n",
		"CREATE TABLE `shd_product_config_options` (`id` int(11), `gid` int(11), `option_name` varchar(50), `option_type` tinyint(1), `hidden` tinyint(1), `order` int(11));\n"+
			"INSERT INTO `shd_product_config_options` VALUES (50,121,'memory|内存',1,0,3),(51,121,'IP数量',4,0,1),(52,121,'backup_num|备份数量',1,0,3);\n", 1)
	dump = strings.Replace(dump,
		"CREATE TABLE `shd_product_config_options_sub` (`id` int(11), `config_id` int(11), `option_name` varchar(50), `hidden` tinyint(1));\n"+
			"INSERT INTO `shd_product_config_options_sub` VALUES (501,50,'2048|2G',0),(502,50,'4096|4G',0);\n",
		"CREATE TABLE `shd_product_config_options_sub` (`id` int(11), `config_id` int(11), `option_name` varchar(50), `hidden` tinyint(1), `sort_order` int(11));\n"+
			"INSERT INTO `shd_product_config_options_sub` VALUES (501,50,'2048|2G',0,0),(502,50,'4096|4G',0,0),(503,52,'2|2个',0,2),(504,52,'-1|无',0,0);\n", 1)
	if !strings.Contains(dump, "`sort_order`") || !strings.Contains(dump, "`order`") {
		t.Fatal("夹具没替换上")
	}
	src, _ := NewSource(SystemMofang3)
	ds, err := Load(strings.NewReader(dump), src)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	var backup *ConfigOption
	for i, co := range ds.Products[0].ConfigOptions {
		names = append(names, co.Name)
		if co.SrcID == 52 {
			backup = &ds.Products[0].ConfigOptions[i]
		}
	}
	// order 1 在前；order 相同按 id
	if strings.Join(names, ",") != "IP数量,memory|内存,backup_num|备份数量" {
		t.Fatalf("配置项顺序 %v", names)
	}
	if backup == nil || len(backup.Options) != 2 || backup.Options[0].Name != "-1|无" {
		t.Fatalf("备份数量子项顺序 %+v", backup)
	}
	if mem := ds.Products[0].ConfigOptions[1]; mem.Options[0].Name != "2048|2G" {
		t.Fatalf("sort_order 相同按 id：%+v", mem.Options)
	}
}

var miniZJMF10 = "CREATE TABLE `idcsmart_configuration` (`id` int(11), `setting` varchar(50), `value` text);\n" +
	"INSERT INTO `idcsmart_configuration` VALUES (1,'system_version','10.7.2'),(2,'website_url','http://v10.example.com');\n" +
	"CREATE TABLE `idcsmart_client` (`id` int(11), `username` varchar(50), `status` tinyint(1), `email` varchar(100), `phone_code` int(11), `phone` varchar(20), `password` varchar(100), `credit` decimal(10,2), `company` varchar(100), `create_time` int(11), `language` varchar(20));\n" +
	"INSERT INTO `idcsmart_client` VALUES (1,'','1','c@x.com',86,'139','###" + strings.Repeat("c", 32) + "',9.00,'',1700000000,'zh-cn');\n" +
	"CREATE TABLE `idcsmart_server` (`id` int(11), `server_group_id` int(11), `name` varchar(50), `module` varchar(50), `url` varchar(255), `username` varchar(50), `password` varchar(255), `hash` text, `status` tinyint(1));\n" +
	"INSERT INTO `idcsmart_server` VALUES (2,0,'云','mf_cloud','https://mfy.example.com/x','u','" + EncryptMofangPassword("srvpw") + "','',1);\n" +
	"CREATE TABLE `idcsmart_product_group` (`id` int(10), `name` varchar(100), `hidden` tinyint(1), `order` int(11), `parent_id` int(10), `description` text);\n" +
	"INSERT INTO `idcsmart_product_group` VALUES (3,'云产品',0,1,0,''),(4,'香港',0,2,3,'&lt;p&gt;CN2 GIA&lt;br&gt;低延迟&lt;/p&gt;');\n" +
	"CREATE TABLE `idcsmart_product` (`id` int(11), `name` varchar(100), `product_group_id` int(11), `description` text, `hidden` tinyint(1), `stock_control` tinyint(1), `qty` int(11), `pay_type` varchar(30), `auto_setup` tinyint(1), `type` varchar(20), `rel_id` int(11), `order` int(11), `price` decimal(10,2), `cycle` varchar(20), `agentable` tinyint(1));\n" +
	"INSERT INTO `idcsmart_product` VALUES (6,'Test VPS',4,'',0,0,0,'recurring_prepayment',1,'server',2,1,1.00,'月付',1);\n" +
	"CREATE TABLE `idcsmart_host` (`id` int(11), `client_id` int(11), `order_id` int(11), `product_id` int(11), `server_id` int(11), `name` varchar(100), `status` varchar(20), `suspend_type` varchar(20), `suspend_reason` varchar(255), `suspend_time` int(11), `first_payment_amount` decimal(10,2), `renew_amount` decimal(10,2), `billing_cycle` varchar(30), `billing_cycle_name` varchar(20), `billing_cycle_time` int(11), `notes` varchar(255), `client_notes` varchar(255), `active_time` int(11), `due_time` int(11), `termination_time` int(11), `create_time` int(11), `is_delete` tinyint(1));\n" +
	"INSERT INTO `idcsmart_host` VALUES (18,1,18,6,2,'ser6022','Active','','',0,1.00,1.00,'recurring_prepayment','月付',2592000,'','smart:INS1',1700000000,1800000000,0,1700000000,0),(19,1,19,6,2,'gone','Deleted','','',0,1.00,1.00,'recurring_prepayment','季付',7776000,'','',1700000000,1800000000,0,1700000000,1);\n" +
	"CREATE TABLE `idcsmart_host_ip` (`id` int(11), `host_id` int(11), `dedicate_ip` varchar(50), `assign_ip` text, `ip_num` int(11));\n" +
	"INSERT INTO `idcsmart_host_ip` VALUES (1,18,'10.0.0.1','10.0.0.2',2);\n" +
	"CREATE TABLE `idcsmart_module_mf_cloud_host_link` (`id` int(11), `host_id` int(11), `rel_id` int(11), `ip` varchar(50), `password` varchar(255), `power_status` varchar(20));\n" +
	"INSERT INTO `idcsmart_module_mf_cloud_host_link` VALUES (1,18,2019,'10.0.0.1','" + EncryptMofangPassword("vmpw") + "','on');\n" +
	"CREATE TABLE `idcsmart_order` (`id` int(11), `client_id` int(11), `type` varchar(20), `status` varchar(20), `amount` decimal(10,2), `gateway` varchar(50), `gateway_name` varchar(50), `notes` varchar(255), `pay_time` int(11), `create_time` int(11), `is_recycle` tinyint(1));\n" +
	"INSERT INTO `idcsmart_order` VALUES (18,1,'new','Paid',1.00,'credit','余额','',1700000100,1700000000,0);\n" +
	"CREATE TABLE `idcsmart_order_item` (`id` int(11), `order_id` int(11), `client_id` int(11), `host_id` int(11), `product_id` int(11), `type` varchar(20), `description` varchar(255), `amount` decimal(10,2));\n" +
	"INSERT INTO `idcsmart_order_item` VALUES (1,18,1,18,6,'host','Test VPS',1.00);\n"

func TestZJMF10Source(t *testing.T) {
	src, _ := NewSource(SystemZJMF10)
	ds, err := Load(strings.NewReader(miniZJMF10), src)
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if ds.Version != "10.7.2" || len(ds.Clients) != 1 || ds.Clients[0].Username != "c@x.com" || ds.Clients[0].PasswordScheme != PasswordZJMF {
		t.Fatalf("clients = %+v version=%s", ds.Clients, ds.Version)
	}
	if len(ds.Servers) != 1 || ds.Servers[0].Module != "mf_cloud" || ds.Servers[0].Password != "srvpw" {
		t.Fatalf("servers = %+v", ds.Servers[0])
	}
	// V10 一张表 parent_id 自引用；描述是转义过的 HTML，取纯文本
	if len(ds.Categories) != 2 || ds.Categories[1].ParentSrcID != 3 || ds.Categories[1].ParentIsFirst || ds.Categories[1].First ||
		ds.Categories[1].Description != "CN2 GIA 低延迟" || ds.Categories[0].Description != "" {
		t.Fatalf("categories = %+v %+v", ds.Categories[0], ds.Categories[1])
	}
	if len(ds.Products) != 1 || ds.Products[0].Module != "mf_cloud" || ds.Products[0].ServerSrcID != 2 || ds.Products[0].Prices[0].Cycle != "monthly" || ds.Products[0].Prices[0].Price != "1.00" {
		t.Fatalf("products = %+v", ds.Products[0])
	}
	// is_delete=1 的实例不导
	if len(ds.Hosts) != 1 {
		t.Fatalf("hosts = %d", len(ds.Hosts))
	}
	h := ds.Hosts[0]
	if h.Status != HostActive || h.BillingCycle != "monthly" || h.MainIP != "10.0.0.1" || len(h.ExtraIPs) != 1 || h.Password != "vmpw" || h.Username != "root" || h.Raw["cloud_instance_id"] != int64(2019) || h.Raw["power_status"] != "on" || h.ClientNotes != "smart:INS1" {
		t.Fatalf("host = %+v raw=%v", h, h.Raw)
	}
	if len(ds.Orders) != 1 || ds.Orders[0].Status != "Paid" || ds.Orders[0].Gateway != "余额" || len(ds.Orders[0].Items) != 1 || ds.Orders[0].Items[0].HostSrcID != 18 {
		t.Fatalf("orders = %+v", ds.Orders[0])
	}
}

func TestCyclesAndCrypt(t *testing.T) {
	if CycleFromSeconds(2592000) != "monthly" || CycleFromSeconds(7776000) != "quarterly" || CycleFromSeconds(31536000) != "annually" || CycleFromSeconds(3600) != "hourly" || CycleFromSeconds(0) != "" {
		t.Fatal("CycleFromSeconds")
	}
	if CycleFromChinese("月付") != "monthly" || CycleFromChinese("季") != "quarterly" || CycleFromChinese("半年") != "semiannually" || CycleFromChinese("x") != "" {
		t.Fatal("CycleFromChinese")
	}
	if CycleFromWord("hour") != "hourly" || CycleFromWord("day") != "daily" || CycleFromWord("Monthly") != "monthly" {
		t.Fatal("CycleFromWord")
	}
	for _, s := range []string{"a", "12345678", "密码pw!", "0123456789abcdef0123456789abcdef01234"} {
		enc := EncryptMofangPassword(s)
		got, err := DecryptMofangPassword(enc)
		if err != nil || got != s {
			t.Fatalf("roundtrip %q: %q %v", s, got, err)
		}
	}
	// 本地 v10 测试站实测：aes_password_encode('test') == VN7sPN772eg=
	if got, err := DecryptMofangPassword("VN7sPN772eg="); err != nil || got != "test" {
		t.Fatalf("known ciphertext: %q %v", got, err)
	}
	if _, err := DecryptMofangPassword("not-base64!!"); err == nil {
		t.Fatal("非密文应报错")
	}
	if _, err := DecryptMofangPassword("YWJj"); err == nil {
		t.Fatal("长度不对应报错")
	}
	if mfPassword("plain") != "plain" {
		t.Fatal("解不开的当明文")
	}
	h, s := classifyPassword("$2y$10$abcdefghijklmnopqrstuv")
	if s != PasswordBcrypt || h == "" {
		t.Fatal("bcrypt classify")
	}
	if _, s := classifyPassword(""); s != PasswordUnknown {
		t.Fatal("empty classify")
	}
}

// 魔方的「字段|显示名」编码：商品配置项前半段是字段名，子项前半段是上游真正用的值
func TestSplitLabel(t *testing.T) {
	cases := map[string][2]string{
		"area|区域":                          {"area", "区域"},
		"内存":                               {"", "内存"},
		"2048|2G":                          {"2048", "2G"},
		"3|CN^十堰":                          {"3", "CN^十堰"},
		"normal|经典网络":                      {"normal", "经典网络"},
		"windows|Windows^Windows-2019-x64": {"windows", "Windows^Windows-2019-x64"},
	}
	for in, want := range cases {
		gotCode, gotName := SplitLabel(in)
		if gotCode != want[0] || gotName != want[1] {
			t.Errorf("%q → (%q,%q), want (%q,%q)", in, gotCode, gotName, want[0], want[1])
		}
	}
	if DisplayLabel("CN^十堰") != "十堰" || DisplayLabel("2G") != "2G" {
		t.Fatal("DisplayLabel")
	}
}

// 魔方把商品描述按 HTML 实体存库，迁移时要还原，否则前端只能显示一串源码
func TestUnescapeHTMLText(t *testing.T) {
	cases := map[string]string{
		"&lt;h6&gt;CPU：2核&lt;br&gt;&lt;/h6&gt;": "<h6>CPU：2核<br></h6>",
		"纯文本":                     "纯文本",
		"A &amp;amp; B":           "A &amp; B", // 二次转义只解一层，不把 &amp;lt; 解成 <
		"&quot;引号&quot; &nbsp;空格": `"引号"  空格`,
		"":                        "",
	}
	for in, want := range cases {
		if got := UnescapeHTMLText(in); got != want {
			t.Errorf("%q → %q, want %q", in, got, want)
		}
	}
}

// 3.x 的接口凭据解不开时不能把密文当密码交出去（2026-11 真实迁移：10 个接入点全登录失败）。
func TestMfSecret(t *testing.T) {
	if p, bad := mfSecret(EncryptMofangPassword("abc123")); p != "abc123" || bad {
		t.Fatalf("v10 密文应解开: %q %v", p, bad)
	}
	if p, bad := mfSecret("XjR5ZS5tECuq"); p != "XjR5ZS5tECuq" || bad {
		t.Fatalf("明文应原样: %q %v", p, bad)
	}
	if p, bad := mfSecret(""); p != "" || bad {
		t.Fatal("空值不算解不开")
	}
	// 一段 16 字节、不是 v10 方案的密文
	found := false
	for i := 0; i < 64 && !found; i++ {
		raw := make([]byte, 16)
		for j := range raw {
			raw[j] = byte(i*31 + j*7 + 3)
		}
		enc := base64.StdEncoding.EncodeToString(raw)
		if _, err := DecryptMofangPassword(enc); err == nil {
			continue
		}
		found = true
		if p, bad := mfSecret(enc); p != "" || !bad {
			t.Fatalf("解不开的密文应留空并标记: %q %v", p, bad)
		}
	}
	if !found {
		t.Fatal("没构造出解不开的密文")
	}
}

func TestLooksLikeToken(t *testing.T) {
	if LooksLikeToken("user_prefix:\naccount_type:admin") {
		t.Fatal("3.x 的 accesshash 是设置文本，不是令牌")
	}
	if !LooksLikeToken("X3tQLs97m4x2zcMTJTDJyEZaoAbCdEf") {
		t.Fatal("长串无空白应认作令牌")
	}
	if LooksLikeToken("short") {
		t.Fatal("太短不算")
	}
}

// 老财务的订单付没付、什么时候付的，要看关联账单：订单状态只说开没开通，付款时间整列都可能是空的。
func TestMofang3OrderState(t *testing.T) {
	inv := func(status string, paidAt int64) *Invoice { return &Invoice{Status: status, PaidAt: paidAt} }
	for _, c := range []struct {
		name    string
		status  string
		payTime int64
		inv     *Invoice
		want    string
		paidAt  int64
	}{
		{"开通了，付款时间在账单上", "Active", 0, inv("Paid", 1700000100), "Paid", 1700000100},
		{"订单自己有付款时间就用自己的", "Completed", 1700000050, inv("Paid", 1700000100), "Paid", 1700000050},
		{"付了还没开通", "Pending", 0, inv("Paid", 1700000100), "Paid", 1700000100},
		{"没收钱就开通了", "Active", 0, inv("Unpaid", 0), "Unpaid", 0},
		{"没付", "Pending", 0, inv("Unpaid", 0), "Unpaid", 0},
		{"没有关联账单，按订单自己的算", "Active", 0, nil, "Paid", 0},
		{"没有关联账单、待处理", "Pending", 0, nil, "Unpaid", 0},
		{"退款了", "Active", 1700000050, inv("Refunded", 1700000100), "Refunded", 1700000050},
		{"取消后退款", "Cancelled", 0, inv("Refunded", 1700000100), "Refunded", 1700000100},
		{"取消", "Cancelled", 0, inv("Cancelled", 0), "Cancelled", 0},
		{"欺诈", "Fraud", 0, inv("Unpaid", 0), "Cancelled", 0},
	} {
		if got, at := mofang3OrderState(c.status, c.payTime, c.inv); got != c.want || at != c.paidAt {
			t.Errorf("%s：得到 %s %d，想要 %s %d", c.name, got, at, c.want, c.paidAt)
		}
	}
	// 从备份读：Pending 的 901 账单没付、Active 的 900 已付
	src, _ := NewSource(SystemMofang3)
	ds, err := Load(strings.NewReader(miniMofang3), src)
	if err != nil {
		t.Fatal(err)
	}
	if ds.Orders[0].Status != "Paid" || ds.Orders[0].PaidAt != 1700000100 || ds.Orders[1].Status != "Unpaid" {
		t.Errorf("orders = %+v %+v", ds.Orders[0], ds.Orders[1])
	}
}

func TestZJMF10OrderState(t *testing.T) {
	src, _ := NewSource(SystemZJMF10)
	ds, err := Load(strings.NewReader(miniZJMF10+
		"INSERT INTO `idcsmart_order` VALUES (19,1,'renew','Refunded',5.00,'x','微信','',1700000200,1700000000,0),(20,1,'renew','Paid',6.00,'x','微信','',0,1700000000,0),"+
		"(21,1,'new','WaitReview',7.00,'x','线下','',0,1700000000,0),(22,1,'new','Cancelled',8.00,'x','微信','',0,1700000000,0);\n"+
		"CREATE TABLE `idcsmart_transaction` (`id` int(11), `order_id` int(11), `client_id` int(11), `amount` decimal(10,2), `gateway` varchar(50), `gateway_name` varchar(50), `transaction_number` varchar(50), `create_time` int(11));\n"+
		"INSERT INTO `idcsmart_transaction` VALUES (1,20,1,3.00,'x','微信','T1',1700000300),(2,20,1,3.00,'x','微信','T2',1700000400),(3,20,1,-1.00,'x','微信','T3',1700000500),(4,22,1,8.00,'x','微信','T4',1700000600);\n"), src)
	if err != nil {
		t.Fatal(err)
	}
	got := map[int64]string{}
	for _, o := range ds.Orders {
		got[o.SrcID] = fmt.Sprintf("%s %d", o.Status, o.PaidAt)
	}
	want := map[int64]string{18: "Paid 1700000100", 19: "Refunded 1700000200", 20: "Paid 1700000400", 21: "Unpaid 0", 22: "Cancelled 0"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("订单 %v，想要 %v", got, want)
	}
}
