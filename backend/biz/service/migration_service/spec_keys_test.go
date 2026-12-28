package migration_service

// 实例快照里的规格键要和规格模板的编码对得上：没有字段名的配置项、V10 没拆开的整串名字都要翻译过去。
// 从备份原文读起，来源读取器和规格方案两头的写法一起验。

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/pkg/interop/migrate"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"google.golang.org/protobuf/types/known/structpb"
)

// optionDump 一个商品（月付 10 元）带 cpu 和 ipName 两个配置项，一台机器：2 核、3 个 IP。
func optionDump(base int64, tag, ipName string, due int64) string {
	id := func(n int64) int64 { return base + n }
	return strings.Join([]string{
		"CREATE TABLE `shd_clients` (`id` int(11), `username` varchar(50), `email` varchar(100), `credit` decimal(10,2), `status` tinyint(1), `create_time` int(11));",
		fmt.Sprintf("INSERT INTO `shd_clients` VALUES (%d,'%s','%s@example.com',0.00,1,1700000000);", id(1), tag, tag),
		"CREATE TABLE `shd_product_groups` (`id` int(11), `name` varchar(100));",
		fmt.Sprintf("INSERT INTO `shd_product_groups` VALUES (%d,'分组 %s');", id(1), tag),
		"CREATE TABLE `shd_products` (`id` int(11), `type` varchar(20), `gid` int(11), `name` varchar(100), `pay_type` text);",
		fmt.Sprintf("INSERT INTO `shd_products` VALUES (%d,'cloud',%d,'云 %s','{\\\"pay_type\\\":\\\"recurring\\\"}');", id(5), id(1), tag),
		"CREATE TABLE `shd_product_config_groups` (`id` int(11), `name` varchar(50));",
		fmt.Sprintf("INSERT INTO `shd_product_config_groups` VALUES (%d,'g');", id(1)),
		"CREATE TABLE `shd_product_config_links` (`id` int(11), `gid` int(11), `pid` int(11));",
		fmt.Sprintf("INSERT INTO `shd_product_config_links` VALUES (%d,%d,%d);", id(1), id(1), id(5)),
		"CREATE TABLE `shd_product_config_options` (`id` int(11), `gid` int(11), `option_name` varchar(50), `option_type` tinyint(1), `hidden` tinyint(1), `qty_minimum` int(11), `qty_maximum` int(11), `unit` varchar(20));",
		fmt.Sprintf("INSERT INTO `shd_product_config_options` VALUES (%d,%d,'cpu|核心',1,0,0,0,''),(%d,%d,'%s',7,0,0,10,'个');", id(10), id(1), id(11), id(1), ipName),
		"CREATE TABLE `shd_product_config_options_sub` (`id` int(11), `config_id` int(11), `option_name` varchar(50), `hidden` tinyint(1), `qty_minimum` int(11), `qty_maximum` int(11));",
		fmt.Sprintf("INSERT INTO `shd_product_config_options_sub` VALUES (%d,%d,'2|2核',0,0,0),(%d,%d,'8|8核',0,0,0),(%d,%d,'1|1个',0,0,10);", id(21), id(10), id(22), id(10), id(23), id(11)),
		"CREATE TABLE `shd_pricing` (`id` int(11), `type` enum('product','configoptions'), `currency` int(11), `relid` int(11), `monthly` decimal(10,2));",
		fmt.Sprintf("INSERT INTO `shd_pricing` VALUES (%d,'product',1,%d,10.00),(%d,'configoptions',1,%d,20.00),(%d,'configoptions',1,%d,200.00),(%d,'configoptions',1,%d,30.00);",
			id(1), id(5), id(2), id(21), id(3), id(22), id(4), id(23)),
		"CREATE TABLE `shd_host` (`id` int(11), `uid` int(11), `productid` int(11), `domain` varchar(100), `amount` decimal(10,2), `billingcycle` text, `nextduedate` int(11), `domainstatus` varchar(20), `create_time` int(11));",
		fmt.Sprintf("INSERT INTO `shd_host` VALUES (%d,%d,%d,'srv',120.00,'monthly',%d,'Active',1700000000);", id(3), id(1), id(5), due),
		"CREATE TABLE `shd_host_config_options` (`id` int(11), `relid` int(11), `configid` int(11), `optionid` int(11), `qty` int(11));",
		fmt.Sprintf("INSERT INTO `shd_host_config_options` VALUES (1,%d,%d,%d,0),(2,%d,%d,%d,3);", id(3), id(10), id(21), id(3), id(11), id(23)),
	}, "\n") + "\n"
}

func TestHostSpecKeysMatchTemplates_Mofang3(t *testing.T) {
	for _, name := range []string{"ip_num|独立IP", "独立IP(100G)", "独立IP", "12|独立IP"} {
		src, _ := migrate.NewSource(migrate.SystemMofang3)
		ds, err := migrate.Load(strings.NewReader(optionDump(0, "k", name, 1900000000)), src)
		if err != nil {
			t.Fatal(err)
		}
		p, h := ds.Products[0], ds.Hosts[0]
		if len(p.ConfigOptions) != 2 || len(h.Specs) != 2 {
			t.Fatalf("前提不成立：配置项 %+v 快照 %v", p.ConfigOptions, h.Specs)
		}
		pl := buildSpecPlan(p, false)
		got := translateHostSpecs(h.Specs, h.SpecOptionIDs, pl)
		want := map[string]any{"cpu": "2", pl.Specs[1].Code: int64(3)}
		if !reflect.DeepEqual(got, want) {
			t.Errorf("配置项「%s」：机器规格 %v，想要 %v", name, got, want)
		}
		if again := translateHostSpecs(got, h.SpecOptionIDs, pl); !reflect.DeepEqual(again, want) {
			t.Errorf("配置项「%s」再翻一次变成 %v", name, again)
		}
	}
}

// V10 的读取器原样写整串「字段|显示名」和「机器值|显示名」。
func TestHostSpecKeysMatchTemplates_ZJMF10(t *testing.T) {
	src, _ := migrate.NewSource(migrate.SystemZJMF10)
	ds, err := migrate.Load(strings.NewReader(
		"CREATE TABLE `idcsmart_client` (`id` int(11), `username` varchar(50));\nINSERT INTO `idcsmart_client` VALUES (1,'c');\n"+
			"CREATE TABLE `idcsmart_product` (`id` int(11), `name` varchar(50), `price` decimal(10,2), `cycle` varchar(20));\nINSERT INTO `idcsmart_product` VALUES (5,'云',10.00,'月付');\n"+
			"CREATE TABLE `idcsmart_config_option` (`id` int(11), `product_id` int(11), `name` varchar(50));\nINSERT INTO `idcsmart_config_option` VALUES (10,5,'cpu|核心'),(11,5,'线路'),(12,5,'memory|内存');\n"+
			"CREATE TABLE `idcsmart_config_option_sub` (`id` int(11), `config_option_id` int(11), `option_name` varchar(50));\n"+
			"INSERT INTO `idcsmart_config_option_sub` VALUES (21,10,'2|2核'),(22,10,'8|8核'),(23,11,'1|电信'),(24,11,'1|联通'),(25,12,'2048|2G');\n"+
			"CREATE TABLE `idcsmart_host` (`id` int(11), `client_id` int(11), `product_id` int(11), `name` varchar(50), `status` varchar(20));\nINSERT INTO `idcsmart_host` VALUES (3,1,5,'h','Active');\n"+
			"CREATE TABLE `idcsmart_host_config_option` (`id` int(11), `host_id` int(11), `config_option_id` int(11), `config_option_sub_id` int(11), `data` varchar(50));\n"+
			"INSERT INTO `idcsmart_host_config_option` VALUES (1,3,10,22,''),(2,3,11,24,''),(3,3,12,25,'');\n"), src)
	if err != nil {
		t.Fatal(err)
	}
	h := ds.Hosts[0]
	if h.Specs["cpu|核心"] != "8|8核" {
		t.Fatalf("前提变了：读取器写的快照是 %v", h.Specs)
	}
	for _, c := range []struct {
		mofang bool
		want   map[string]any
	}{
		{false, map[string]any{"cpu": "8", "opt11": "24", "memory": "2048"}}, // 线路两个子项的机器值都是 1，按子项编号取值
		{true, map[string]any{"cpu": "8", "opt11": "24", "memory_gb": "2"}},
	} {
		pl := buildSpecPlan(ds.Products[0], c.mofang)
		got := translateHostSpecs(h.Specs, h.SpecOptionIDs, pl)
		if !reflect.DeepEqual(got, c.want) {
			t.Errorf("mofang=%v：得到 %v，想要 %v", c.mofang, got, c.want)
		}
		if again := translateHostSpecs(got, nil, pl); !reflect.DeepEqual(again, c.want) {
			t.Errorf("mofang=%v 再翻一次变成 %v", c.mofang, again)
		}
	}
}

func TestSpecAliasRules(t *testing.T) {
	opt := func(id int64, name string) migrate.ConfigOption {
		return migrate.ConfigOption{SrcID: id, Name: name, Type: "quantity", QtyMax: 10}
	}
	// 显示名和另一项的真字段名相同：真字段名优先
	pl := buildSpecPlan(&migrate.Product{ConfigOptions: []migrate.ConfigOption{opt(1, "disk"), opt(2, "disk|数据盘")}}, false)
	if got := pl.Translate["disk"].Code; got != pl.Specs[1].Code {
		t.Errorf("disk 应当指向有字段名的那一项，得到 %s", got)
	}
	// 两项同名又都没有字段名：分不清，不猜，要提醒
	pl = buildSpecPlan(&migrate.Product{ConfigOptions: []migrate.ConfigOption{opt(1, "独立IP"), opt(2, "独立IP")}}, false)
	if _, ok := pl.Translate["独立IP"]; ok || !strings.Contains(strings.Join(pl.Warnings, "\n"), "2 个配置项都叫「独立IP」") {
		t.Errorf("同名的应当提醒、不翻译：%v %v", pl.Translate, pl.Warnings)
	}
	// 新旧两个键都在：新键是空的或 0 才用旧键；一样就去掉旧键；都有值又不一样的两个都不动
	pl = buildSpecPlan(&migrate.Product{ConfigOptions: []migrate.ConfigOption{opt(1, "独立IP(100G)")}}, false)
	for _, c := range []struct {
		name     string
		old, cur any
		want     map[string]any
		conflict bool
	}{
		{"新键是 0", 3, 0, map[string]any{"ip100g": 3}, false},
		{"新键是空串", 3, "", map[string]any{"ip100g": 3}, false},
		{"新键是 null", 3, nil, map[string]any{"ip100g": 3}, false},
		{"两边一样", 3, "3", map[string]any{"ip100g": "3"}, false},
		{"旧键是 0", 0, 5, map[string]any{"ip100g": 5}, false},
		{"新键更大", 3, 5, map[string]any{"ip100g": 5, "独立IP(100G)": 3}, true},
		{"新键更小", 3, 1, map[string]any{"ip100g": 1, "独立IP(100G)": 3}, true},
	} {
		for i := 0; i < 5; i++ { // map 顺序是随机的，多跑几次
			cur := map[string]any{"独立IP(100G)": c.old, "ip100g": c.cur}
			got, notes := rebuildHostSpecs(cur, map[string]any{}, nil, pl, false, nil)
			if !reflect.DeepEqual(got, c.want) {
				t.Fatalf("%s：得到 %v，想要 %v", c.name, got, c.want)
			}
			if c.conflict && (len(notes) != 1 || !strings.Contains(notes[0], fmt.Sprintf("ip100g 是 %v", c.cur)) || !strings.Contains(notes[0], "「独立IP(100G)」是 3")) {
				t.Fatalf("%s：不一样的要写进报告、写明两个数，得到 %v", c.name, notes)
			}
			// 后台手改规格不留记录，看不出变配过：不一样的也不能按备份改回去
			if again, _ := rebuildHostSpecs(got, map[string]any{"独立IP(100G)": 3}, nil, pl, false, nil); c.conflict && !reflect.DeepEqual(again, c.want) {
				t.Fatalf("%s：按备份改成了 %v", c.name, again)
			}
		}
	}
}

// 旧版导入（键还是中文名）的机器，客户在本平台升过配、付了款，再打开「重建规格」重跑：付过钱的不能被改回去。
func TestRebuildKeepsPlatformUpgrade(t *testing.T) {
	for _, c := range []struct {
		name, ip string
		change   map[string]any
		noted    bool
	}{
		{"只升 CPU，独立 IP 还是 3", "3", map[string]any{"cpu": "8"}, false},
		{"独立 IP 加到 5", "5", map[string]any{"ip100g": 5}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			fx := newJobFx(t)
			src, _ := migrate.NewSource(migrate.SystemMofang3)
			ds, err := migrate.Load(strings.NewReader(optionDump(fx.base, fx.tag, "独立IP(100G)", time.Now().AddDate(0, 1, 0).Unix())), src)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Run(fx.ctx, ds, DefaultOptions()); err != nil {
				t.Fatal(err)
			}
			host, tenant := fx.link("host", 3), fx.link("client", 1)
			fx.exec(`UPDATE service_instances SET specs = specs - 'ip100g' || '{"独立IP(100G)": 3}' WHERE id = $1`, host)
			want, _ := structpb.NewStruct(c.change)
			q, rc := pricing_service.Get().QuoteChange(fx.ctx, app.NewContext(0), repo.NewServiceInstanceRepo().GetServiceInstance(fx.ctx, host, tenant), want)
			if q == nil {
				t.Fatalf("报价失败 %d", rc)
			}
			snap, _ := sonic.Marshal(q.Specs.AsMap())
			var oid int64
			fx.one(&oid, `INSERT INTO orders (tenant_id, order_no, type, status, paid_at) VALUES ($1, $2, 'upgrade', 1, NOW()) RETURNING id`, tenant, "UP"+fx.tag)
			fx.exec(`INSERT INTO order_items (order_id, service_instance_id, product_id, product_name, specs_snapshot, pricing_snapshot, unit_price, amount, type, billing_type)
				SELECT $1, id, product_id, '云', $3::jsonb, '{}', 1, 1, 'upgrade', 'prepaid' FROM service_instances WHERE id = $2`, oid, host, string(snap))
			fx.exec(`UPDATE service_instances SET specs = specs || $2::jsonb WHERE id = $1`, host, string(snap))
			opt := DefaultOptions()
			opt.RebuildProductSpecs = true
			for i := 0; i < 2; i++ { // 跑两遍，结果要一样
				rep, err := Run(fx.ctx, ds, opt)
				if err != nil {
					t.Fatal(err)
				}
				var ip string
				fx.one(&ip, `SELECT COALESCE(specs->>'ip100g', '（没有）') FROM service_instances WHERE id = $1`, host)
				if ip != c.ip {
					t.Errorf("第 %d 遍重建后独立 IP 是 %s，应当是 %s", i+1, ip, c.ip)
				}
				noted := false
				for _, is := range rep.Issues {
					noted = noted || is.Entity == "hosts" && strings.Contains(is.Message, "「独立IP(100G)」是 3")
				}
				if noted != c.noted {
					t.Errorf("第 %d 遍：两个数不一样要写进报告=%v，得到 %v：%+v", i+1, c.noted, noted, rep.Issues)
				}
			}
		})
	}
}

// 老客户只升 CPU，原来买的 3 个独立 IP 的钱要还在：10 + 200 + 90 = 300。有没有英文字段名都一样。
func TestUpgradeKeepsChineseNamedOptionPrice(t *testing.T) {
	for _, name := range []string{"ip_num|独立IP", "独立IP(100G)"} {
		t.Run(name, func(t *testing.T) {
			fx := newJobFx(t)
			src, _ := migrate.NewSource(migrate.SystemMofang3)
			ds, err := migrate.Load(strings.NewReader(optionDump(fx.base, fx.tag, name, time.Now().AddDate(0, 1, 0).Unix())), src)
			if err != nil {
				t.Fatal(err)
			}
			if _, err := Run(fx.ctx, ds, DefaultOptions()); err != nil {
				t.Fatal(err)
			}
			quote := func(when string) {
				si := repo.NewServiceInstanceRepo().GetServiceInstance(fx.ctx, fx.link("host", 3), fx.link("client", 1))
				if si == nil {
					t.Fatal("机器没导进来")
				}
				want, _ := structpb.NewStruct(map[string]any{"cpu": "8"})
				q, rc := pricing_service.Get().QuoteChange(fx.ctx, app.NewContext(0), si, want)
				if q == nil {
					t.Fatalf("报价失败 %d", rc)
				}
				if q.Price.String() != "300" {
					t.Errorf("%s：升到 8 核应报 300，得到 %s", when, q.Price)
				}
			}
			quote("新导入")
			// 早先导入、键还是显示名的机器：打开「重建规格」重跑能改过来
			key := name[strings.Index(name, "|")+1:]
			code := "ip_num"
			if key == name {
				code = "ip100g"
			}
			fx.exec(`UPDATE service_instances SET specs = specs - $2::text || jsonb_build_object($3::text, 3) WHERE id = $1`, fx.link("host", 3), code, map[bool]string{true: key, false: code}[key == name])
			opt := DefaultOptions()
			opt.RebuildProductSpecs = true
			if _, err := Run(fx.ctx, ds, opt); err != nil {
				t.Fatal(err)
			}
			quote("重建以后")
		})
	}
}
