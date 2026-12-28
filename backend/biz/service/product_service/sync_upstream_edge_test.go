package product_service

// 自定价商品同步上游规格的边角情形（接 sync_upstream_keep_prices_test.go）：两次同步撞在一起、写重了的价、
// 读不到价、不封顶的阶梯、下限往下放、范围整个挪走，以及什么都没变时一个价也不动。

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/currency"
	"Printf/backend_template/pkg/plugin"
)

func (k *keepEnv) query(sql string) string {
	k.t.Helper()
	rows, err := globals.DB.Pool.Query(k.ctx, sql, k.pid)
	if err != nil {
		k.t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			k.t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		k.t.Fatal(err)
	}
	return strings.Join(out, "\n")
}

const (
	dumpDuplicates = `SELECT pp.billing_cycle || ' ' || pi.spec_code || ' ×' || COUNT(*) FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
		 WHERE pp.product_id = $1 GROUP BY pp.id, pp.billing_cycle, pi.spec_code HAVING COUNT(*) > 1
		UNION ALL SELECT pp.billing_cycle || ' ' || pi.spec_code || ' 起点' || trim_scale(pt.tier_start) || ' ×' || COUNT(*) FROM pricing_tiers pt JOIN pricing_items pi ON pi.id = pt.pricing_item_id
		  JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 GROUP BY pp.billing_cycle, pi.id, pi.spec_code, pt.tier_start HAVING COUNT(*) > 1 ORDER BY 1`
	// 计价项、阶梯（连 id：没动就是没动）、规格范围、默认值、档位和停用状态
	dumpAll = `SELECT 'P ' || pp.billing_cycle || ' ' || pi.spec_code || ' #' || pi.id || ' ' || pi.price_type || ' ' || trim_scale(pi.unit_price) || ' 最少' || pi.min_quantity
		    || ' #' || COALESCE(pt.id, 0) || ' [' || COALESCE(trim_scale(pt.tier_start)::text,'') || ',' || COALESCE(trim_scale(pt.tier_end)::text,'∞') || ') ' || COALESCE(trim_scale(pt.unit_price)::text,'') || '+' || COALESCE(trim_scale(pt.flat_fee)::text,'')
		  FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id LEFT JOIN pricing_tiers pt ON pi.id = pt.pricing_item_id WHERE pp.product_id = $1
		UNION ALL SELECT 'S ' || st.code || ' ' || st.input_type || ' ' || st.status || ' ' || COALESCE(trim_scale(st.min_value)::text,'') || '-' || COALESCE(trim_scale(st.max_value)::text,'') || ' 默认' || COALESCE(st.default_value,'')
		    || ' ' || COALESCE((SELECT string_agg(value || ':' || status, ',' ORDER BY sort_order) FROM spec_options WHERE template_id = st.id), '')
		  FROM spec_templates st WHERE st.product_id = $1 AND st.deleted_at IS NULL ORDER BY 1`
)

// ipSpec 上游「独立IP」的范围和价（月付、年付一样）。魔方 V10 的最后一段没有上界：End 留空。
func ipSpec(lo, hi float64, tiers ...plugin.UpstreamTier) func(up *plugin.UpstreamProduct) {
	return func(up *plugin.UpstreamProduct) {
		for i := range up.Specs {
			if up.Specs[i].Code == "ipn" {
				up.Specs[i].Min, up.Specs[i].Max, up.Specs[i].Default = lo, hi, fmt.Sprint(lo)
			}
		}
		for i := range up.Prices {
			if up.Prices[i].SpecCode == "ipn" {
				up.Prices[i].Tiers = map[string][]plugin.UpstreamTier{"37": tiers, "40": tiers}
			}
		}
	}
}

func upTier(start, end, unit, flat string) plugin.UpstreamTier {
	return plugin.UpstreamTier{Start: start, End: end, Unit: unit, Flat: flat}
}

// addBackup 上游新增一项收费规格「备份」，每份 20 元，默认不加。
func addBackup(up *plugin.UpstreamProduct) {
	up.Specs = append(up.Specs, plugin.ProductSpec{Code: "bak", Name: "备份", Type: "number", Unit: "份", Min: 0, Max: 10, Step: 1, Default: "0"})
	ts := []plugin.UpstreamTier{upTier("1", "11", "20", "0")}
	up.Prices = append(up.Prices, plugin.UpstreamPrice{SpecCode: "bak", Tiers: map[string][]plugin.UpstreamTier{"37": ts, "40": ts}})
}

func bak(n string) map[string]any { return map[string]any{"cpu": "1", "ipn": "1", "bak": n} }

// ---- 两次同步撞在一起 ----

// atOnce 两条路同时跑：都读完上游，再一起写库。
func (k *keepEnv) atOnce(a, b func() (*SyncUpstreamSpecsResult, error)) {
	k.t.Helper()
	var bar, wg sync.WaitGroup
	bar.Add(2)
	k.change(func(p *keepPlugin) { p.barrier = &bar })
	for _, f := range []func() (*SyncUpstreamSpecsResult, error){a, b} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := f(); err != nil {
				k.t.Errorf("同步：%v", err)
			}
		}()
	}
	wg.Wait()
	k.change(func(p *keepPlugin) { p.barrier = nil })
}

func TestConcurrentSyncWritesPricesOnce(t *testing.T) {
	for _, c := range []struct {
		name  string
		first bool // 第一次同步就点了两下
		batch bool // 一个单个、一个批量
	}{{"单个点两下", false, false}, {"单个和批量撞上", false, true}, {"第一次同步点两下", true, false}} {
		t.Run(c.name, func(t *testing.T) {
			for round := 0; round < 3; round++ {
				k := setupKeep(t, "monthly")
				single := func() (*SyncUpstreamSpecsResult, error) { return SyncUpstreamSpecs(k.ctx, k.pid) }
				other := single
				if c.batch {
					other = func() (*SyncUpstreamSpecsResult, error) { return syncUpstreamSpecsBatch(k.ctx, k.pid) }
				}
				if !c.first {
					k.first()
				}
				k.change(func(p *keepPlugin) { p.max, p.extraCPU = 200, map[string][2]string{"4": {"60.00", "600.00"}} })
				k.atOnce(single, other)
				if d := k.query(dumpDuplicates); d != "" {
					t.Errorf("价写重了：\n%s", d)
				}
				k.want("4 核", k.buy(1, cpu("4")), "115.00")
				k.want("150 个 IP", k.buy(1, ip("150")), "800.00")
				// 站长改的价要生效
				k.setTier("monthly", "ipn", "1", "9", "0")
				k.want("站长改成每个 9 元，10 个 IP", k.buy(1, ip("10")), "140.00")
			}
		})
	}
}

// 跟随上游的商品也一样：「同步上游」和改加价规则点到一起，方案和计价项各一份。
func TestConcurrentFollowResyncWritesPricesOnce(t *testing.T) {
	e, ctx := setupBatchTest(t)
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return e.fake, nil
	}
	t.Cleanup(func() { resolveCatalog = old })
	k := &keepEnv{batchTestEnv: e, t: t, ctx: ctx, pid: batchImportOne(t, ctx, e, "u1", nil, 2)}
	resync := func() error { _, err := ResyncUpstreamProduct(ctx, k.pid, true); return err }
	markup := func() error {
		_, err := SetFollowMarkup(ctx, k.pid, map[string]any{"type": "percent", "value": "10", "rounding": "cent"})
		return err
	}
	for name, pair := range map[string][2]func() error{"两次同步": {resync, resync}, "两次改加价": {markup, markup}, "一次同步一次改加价": {resync, markup}} {
		// 先占住计价项，让两边都走到写价那一步再一起放行
		hold, err := globals.DB.Pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := hold.Exec(ctx, `SELECT 1 FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1) FOR UPDATE`, k.pid); err != nil {
			t.Fatal(err)
		}
		var wg sync.WaitGroup
		for _, f := range pair {
			wg.Add(1)
			go func() {
				defer wg.Done()
				if err := f(); err != nil {
					t.Errorf("%s：%v", name, err)
				}
			}()
		}
		time.Sleep(200 * time.Millisecond)
		_ = hold.Rollback(ctx)
		wg.Wait()
		if d := k.query(`SELECT billing_cycle || ' ×' || COUNT(*) FROM pricing_plans WHERE product_id = $1 AND deleted_at IS NULL AND status = 1 GROUP BY billing_cycle HAVING COUNT(*) > 1`); d != "" {
			t.Errorf("%s：方案建重了：%s", name, d)
		}
		if d := k.query(dumpDuplicates); d != "" {
			t.Errorf("%s：价写重了：\n%s", name, d)
		}
	}
}

// ---- 已经写重的 ----

// dupItem 把一项计价项连同阶梯原样再写一份（和两次同步撞上写出来的一样）。
func (k *keepEnv) dupItem(cycle, spec string) {
	k.t.Helper()
	k.exec(`WITH src AS (SELECT pi.* FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pp.billing_cycle = $2 AND pi.spec_code = $3 ORDER BY pi.id LIMIT 1),
		ins AS (INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata)
			SELECT plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, unit, sort_order, metadata FROM src RETURNING id)
		INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
		SELECT ins.id, pt.tier_start, pt.tier_end, pt.unit_price, pt.flat_fee FROM ins, src JOIN pricing_tiers pt ON pt.pricing_item_id = src.id`, k.pid, cycle, spec)
}

// editItem 站长在计价页改写重的那几条里的一条（order = ASC 改早写的，DESC 改晚写的）。
func (k *keepEnv) editItem(order, spec, start, unit, flat string) {
	k.t.Helper()
	k.exec(`UPDATE pricing_tiers SET unit_price = $4::numeric, flat_fee = $5::numeric WHERE tier_start = $3::numeric AND pricing_item_id =
		(SELECT pi.id FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = $2 ORDER BY pi.id `+order+` LIMIT 1)`,
		k.pid, spec, start, unit, flat)
}

func TestSyncMergesDuplicateItems(t *testing.T) {
	for _, s := range keepSyncers {
		for _, c := range []struct {
			name string
			edit func(k *keepEnv)
			want string // 10 个 IP
			tell []string
		}{
			{"两条一样", func(k *keepEnv) {}, "100.00", []string{"独立IP", "合成一条", "monthly"}},
			{"站长改了早写的那条", func(k *keepEnv) { k.editItem("ASC", "ipn", "1", "9", "0") }, "140.00", []string{"独立IP", "你改过", "9.0000/个", "5.0000/个"}},
			{"站长改了晚写的那条", func(k *keepEnv) { k.editItem("DESC", "ipn", "1", "9", "0") }, "140.00", []string{"独立IP", "你改过", "9.0000/个"}},
			{"改完以后上游也调了价", func(k *keepEnv) {
				k.editItem("ASC", "ipn", "1", "9", "0")
				k.change(func(p *keepPlugin) { p.mod = ipSpec(1, 100, upTier("1", "101", "6", "0")) })
			}, "140.00", []string{"独立IP", "你改过", "9.0000/个", "5.0000/个"}},
		} {
			t.Run(s.name+"/"+c.name, func(t *testing.T) {
				k := setupKeep(t, "monthly")
				k.first()
				k.dupItem("monthly", "ipn")
				c.edit(k)
				out := s.run(k)
				if d := k.query(dumpDuplicates); d != "" {
					t.Errorf("应收成一条，还剩：\n%s", d)
				}
				k.want("10 个 IP", k.buy(1, ip("10")), c.want)
				k.mustMention(s.name, out, c.tell...)
				before := k.query(dumpAll)
				if out := s.run(k); strings.Contains(out, "duplicates") || k.query(dumpAll) != before {
					t.Errorf("收过以后再同步不该再动、再提：%s", out)
				}
			})
		}
	}
}

// 站长把早写的那条改成「每核 30 元、不封顶」：这是他自己的公式，合并时不能把另一条的档位插进去切碎。
func TestSyncMergeKeepsOwnerFormula(t *testing.T) {
	const first = `(SELECT MIN(pi.id) FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = 'cpu')`
	for _, s := range keepSyncers {
		k := setupKeep(t, "monthly")
		k.first()
		k.dupItem("monthly", "cpu")
		k.exec(`DELETE FROM pricing_tiers WHERE tier_start = 2 AND pricing_item_id = `+first, k.pid)
		k.exec(`UPDATE pricing_tiers SET unit_price = 30, flat_fee = 0, tier_end = NULL WHERE pricing_item_id = `+first, k.pid)
		k.mustMention(s.name, s.run(k), "CPU", "你改过", "30.0000/核")
		k.want(s.name+" 1 核（50+30+5）", k.buy(1, map[string]any{"cpu": "1", "ipn": "1"}), "85.00")
		k.want(s.name+" 2 核（50+60+5）", k.buy(1, map[string]any{"cpu": "2", "ipn": "1"}), "115.00")
	}
}

// 写重以后又同步过一次：新档位只补进了引擎正在用的那条，站长改的是另一条。收的时候两边都要有。
func TestSyncMergeKeepsTiersOnlyOneCopyHas(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.dupItem("monthly", "cpu")
	k.dupItem("monthly", "ipn")
	k.editItem("ASC", "cpu", "2", "0", "25")
	k.editItem("ASC", "ipn", "1", "9", "0")
	// 老版本只往后写的那条里补：4 核 60 元、101-200 个 IP 每个 5 元
	k.exec(`UPDATE pricing_tiers pt SET tier_end = 4 WHERE tier_start = 2 AND pricing_item_id = (SELECT MAX(pi.id) FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = 'cpu')`, k.pid)
	k.exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
		SELECT MAX(pi.id), 4, NULL::numeric, 0, 60 FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = 'cpu'
		UNION ALL SELECT MAX(pi.id), 101, 201, 5, 0 FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = 'ipn'`, k.pid)
	k.exec(`INSERT INTO spec_options (template_id, label, value, sort_order, status) SELECT id, '4核', '4', 2, 1 FROM spec_templates WHERE product_id = $1 AND code = 'cpu' AND deleted_at IS NULL`, k.pid)
	k.exec(`UPDATE spec_templates SET max_value = 200 WHERE product_id = $1 AND code = 'ipn'`, k.pid)
	k.change(func(p *keepPlugin) { p.max, p.extraCPU = 200, map[string][2]string{"4": {"60.00", "600.00"}} })
	keepSyncers[0].run(k)
	if d := k.query(dumpDuplicates); d != "" {
		t.Errorf("应收成一条，还剩：\n%s", d)
	}
	k.want("2 核按站长改的价", k.buy(1, cpu("2")), "84.00") // 50 + 25 + 1 个 IP 9 元
	k.want("4 核不能落回 2 核的价", k.buy(1, cpu("4")), "119.00")
	k.want("100 个 IP 按站长改的价", k.buy(1, ip("100")), "950.00")
	k.want("150 个 IP", k.buy(1, ip("150")), "800.00")
}

// 站长在计价页另加了一条同名的计价项（引擎用的就是它）：留他那条，他没单独写的档位也还是现在的价。
func TestSyncMergeKeepsPricesInUse(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.exec(`WITH i AS (INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order)
		SELECT id, 'cpu', 'CPU', 'tiered', 0, 0, 1, 9 FROM pricing_plans WHERE product_id = $1 RETURNING id)
		INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) SELECT id, 1, NULL::numeric, 0, 12 FROM i`, k.pid)
	one, two := k.buy(1, cpu("1")), k.buy(1, cpu("2"))
	keepSyncers[0].run(k)
	if d := k.query(dumpDuplicates); d != "" {
		t.Errorf("应收成一条，还剩：\n%s", d)
	}
	k.want("1 核", k.buy(1, cpu("1")), one)
	k.want("2 核", k.buy(1, cpu("2")), two)
	k.want("2 核", two, "67.00")
}

// 两条都不是同步写的那个价：分不出哪条是站长定的，一条不删，点名让站长自己定。
func TestSyncNamesAmbiguousDuplicates(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly")
			k.first()
			k.dupItem("monthly", "ipn")
			k.editItem("ASC", "ipn", "1", "9", "0")
			k.editItem("DESC", "ipn", "1", "8", "0")
			k.exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
				SELECT pi.id, 2, NULL, 0, 30 FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = 'cpu'`, k.pid)
			k.exec(`UPDATE pricing_tiers pt SET flat_fee = 25 FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id
				WHERE pi.id = pt.pricing_item_id AND pp.product_id = $1 AND pi.spec_code = 'cpu' AND pt.flat_fee = 18`, k.pid)
			before, paid := k.query(dumpAll), k.buy(1, ip("10"))
			out := s.run(k)
			if after := k.query(dumpAll); after != before {
				t.Errorf("分不出来的不该动：\n%s\n变成\n%s", before, after)
			}
			k.want("10 个 IP 还是原来的价", k.buy(1, ip("10")), paid)
			k.mustMention(s.name, out, "独立IP", "分不出", "9.0000/个", "8.0000/个", "CPU", "2核", "25.00", "30.00", `"resolved":false`)
		})
	}
}

// 同一项里同一档写了两遍（两次同步各补了一次 4 核、101-200 个 IP）。
func TestSyncMergesDuplicateTiers(t *testing.T) {
	for _, s := range keepSyncers {
		for _, order := range []string{"ASC", "DESC"} {
			t.Run(s.name+"/"+order, func(t *testing.T) {
				k := setupKeep(t, "monthly")
				k.first()
				k.change(func(p *keepPlugin) { p.max, p.extraCPU = 200, map[string][2]string{"4": {"60.00", "600.00"}} })
				k.first()
				k.exec(`INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee)
					SELECT pt.pricing_item_id, pt.tier_start, pt.tier_end, pt.unit_price, pt.flat_fee FROM pricing_tiers pt JOIN pricing_items pi ON pi.id = pt.pricing_item_id
					  JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND ((pi.spec_code = 'cpu' AND pt.tier_start = 4) OR (pi.spec_code = 'ipn' AND pt.tier_start = 101))`, k.pid)
				k.exec(`UPDATE pricing_tiers SET flat_fee = 99 WHERE id = (SELECT pt.id FROM pricing_tiers pt JOIN pricing_items pi ON pi.id = pt.pricing_item_id JOIN pricing_plans pp ON pp.id = pi.plan_id
					WHERE pp.product_id = $1 AND pi.spec_code = 'cpu' AND pt.tier_start = 4 ORDER BY pt.id `+order+` LIMIT 1)`, k.pid)
				out := s.run(k)
				if d := k.query(dumpDuplicates); d != "" {
					t.Errorf("应收成一条，还剩：\n%s", d)
				}
				k.want("4 核按站长改的 99 元", k.buy(1, cpu("4")), "154.00")
				k.want("150 个 IP", k.buy(1, ip("150")), "800.00")
				k.mustMention(s.name, out, "4核", "99.00", "60.00", "你改过", "101-200个")
			})
		}
	}
}

// ---- 读不到价 ----

// 读价失败的那次，本地没有的一律先不放开并点名；上游恢复后再同步，当新增的补上价。
func TestSyncHoldsEverythingNewWhenPricesUnreadable(t *testing.T) {
	for _, s := range keepSyncers {
		for _, c := range []struct {
			name   string
			flat   bool // 一口价方案：一条计价项都没有
			outage func(p *keepPlugin)
			tell   string
		}{
			{"读价失败", false, func(p *keepPlugin) { p.catErr = errors.New("上游超时") }, "上游超时"},
			{"读价失败、一口价方案", true, func(p *keepPlugin) { p.catErr = errors.New("上游超时") }, "上游超时"},
			{"上游的币种没有汇率", false, func(p *keepPlugin) {
				m := p.mod
				p.mod = func(up *plugin.UpstreamProduct) { m(up); up.Currency = "XTS" }
			}, "没有可用汇率"},
		} {
			t.Run(s.name+"/"+c.name, func(t *testing.T) {
				k := setupKeep(t, "monthly")
				k.first()
				k.setTier("monthly", "ipn", "1", "9", "0")
				if c.flat {
					k.exec(`DELETE FROM pricing_items USING pricing_plans pp WHERE pp.id = plan_id AND pp.product_id = $1`, k.pid)
				}
				old := k.buy(1, ip("100"))
				k.change(func(p *keepPlugin) {
					p.mod, p.max, p.extraCPU = addBackup, 200, map[string][2]string{"4": {"60.00", "600.00"}}
					c.outage(p)
				})
				out := s.run(k)
				if n := k.query(`SELECT code FROM spec_templates WHERE product_id = $1 AND code = 'bak' AND deleted_at IS NULL`); n != "" {
					t.Errorf("没读到价，「备份」应先不加")
				}
				if _, ok := k.option("cpu", "4"); ok {
					t.Errorf("没读到价，4 核应先不加")
				}
				k.want("上限", k.maxOf("ipn"), "100")
				k.want("原来的照旧卖", k.buy(1, ip("100")), old)
				k.mustMention(s.name, out, "备份", "4核", "101-200个", "held", "先没放开", c.tell)
				// 渠道的规格映射里已经有「备份」了，自己拼请求硬带上也下不了单，不会按 0 元开出来
				if rc := service_instance_service.ValidatePurchaseSpecs(k.ctx, k.pid, nil, bak("10")); rc != code.InvalidSpecs {
					t.Errorf("先没放开的「备份」下单应被拒，得到 rc=%d", rc)
				}

				k.change(func(p *keepPlugin) { p.catErr, p.mod = nil, addBackup })
				out = keepSyncers[1].run(k)                                      // 恢复以后批量也要能补上
				base := map[bool]string{false: "259.00", true: "250.00"}[c.flat] // 1 个 IP 按站长的 9 元；一口价方案不另收
				k.want("恢复以后 10 份备份", k.buy(1, bak("10")), base)
				if rc := service_instance_service.ValidatePurchaseSpecs(k.ctx, k.pid, nil, bak("10")); rc != code.Success {
					t.Errorf("恢复以后「备份」应能下单，得到 rc=%d", rc)
				}
				k.want("恢复以后 150 个 IP", k.buy(1, ip("150")), "800.00")
				k.want("原来的还是原来的价", k.buy(1, ip("100")), old)
				k.mustMention("批量更新", out, "备份", "4核", "101-200个", "成本价")
			})
		}
	}
}

// 没读到价，但站长已经自己给新档位、新范围配好了价：不用等上游，放开按他的价卖。
func TestSyncReleasesOwnerPricedWhenPricesUnreadable(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.change(func(p *keepPlugin) {
		p.catErr, p.max, p.extraCPU = errors.New("上游超时"), 200, map[string][2]string{"4": {"60.00", "600.00"}}
	})
	k.addTier("monthly", "cpu", "4", nil, "0", "70")
	k.addTier("monthly", "ipn", "101", "201", "8", "0")
	k.first()
	k.want("4 核", k.buy(1, cpu("4")), "125.00")
	k.want("2 核照旧", k.buy(1, cpu("2")), "73.00")
	k.want("150 个 IP", k.buy(1, ip("150")), "1250.00")
}

// 没读到价时下限往下放、范围整个挪走，也先不放开；上游恢复后补上。
func TestSyncHoldsLoweredMinimumWhenPricesUnreadable(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.change(func(p *keepPlugin) { p.mod = ipSpec(10, 100, upTier("10", "", "5", "0")) })
	k.first()
	k.change(func(p *keepPlugin) {
		p.catErr = errors.New("上游超时")
		p.mod = ipSpec(1, 100, upTier("1", "", "5", "0"))
	})
	out := keepSyncers[0].run(k)
	k.want("3 个 IP", k.buy(1, ip("3")), "买不了")
	k.mustMention("单个同步", out, "1-9个", "先没放开")
	k.change(func(p *keepPlugin) { p.mod = ipSpec(150, 500, upTier("150", "", "5", "0")) })
	if _, err := SyncUpstreamSpecs(k.ctx, k.pid); err == nil || !strings.Contains(err.Error(), "没有保存") || !strings.Contains(err.Error(), "上游超时") {
		t.Errorf("范围整个挪走又没读到价，应不保存：%v", err)
	}
	k.change(func(p *keepPlugin) { p.catErr = nil; p.mod = ipSpec(1, 100, upTier("1", "", "5", "0")) })
	k.first()
	k.want("恢复以后 3 个 IP", k.buy(1, ip("3")), "65.00")
}

// 报价没拿全时，那一项可能连一条价都没有：不能当成「上游不收钱」放开。
func TestSyncHoldsNewSpecMissingFromIncompletePrices(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.change(func(p *keepPlugin) {
		p.mod = func(up *plugin.UpstreamProduct) {
			addBackup(up)
			up.Prices = up.Prices[:len(up.Prices)-1]
			up.PriceErrors = []string{"「备份」算价超时"}
		}
	})
	out := keepSyncers[0].run(k)
	k.want("10 份备份", k.query(`SELECT code FROM spec_templates WHERE product_id = $1 AND code = 'bak' AND deleted_at IS NULL`), "")
	k.mustMention("单个同步", out, "备份", "先没放开")
	k.change(func(p *keepPlugin) { p.mod = addBackup })
	k.first()
	k.want("恢复以后 10 份备份", k.buy(1, bak("10")), "255.00")
}

// 第一次同步就没读到价：整个不保存（全是「本地没有的」）；停用方案的话照样能只同步规格，由站长自己配价。
func TestFirstSyncWithoutPrices(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.change(func(p *keepPlugin) { p.catErr = errors.New("上游超时") })
	_, err := SyncUpstreamSpecs(k.ctx, k.pid)
	if err == nil || !strings.Contains(err.Error(), "没有保存") || !strings.Contains(err.Error(), "上游超时") {
		t.Errorf("应不保存并说明原因：%v", err)
	}
	k.want("规格", k.query(`SELECT code FROM spec_templates WHERE product_id = $1 AND deleted_at IS NULL`), "")
	k.exec(`UPDATE pricing_plans SET status = 2 WHERE product_id = $1`, k.pid)
	k.first()
	if _, ok := k.option("cpu", "2"); !ok {
		t.Errorf("没有启用的方案，应只同步规格")
	}
}

// 上游这类商品本来就没有接口读档位价（不是临时读不到）：照旧只同步规格，不然永远同步不了。
func TestSyncWithoutPriceInterfaceStillSyncsSpecs(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.change(func(p *keepPlugin) { p.catErr = fmt.Errorf("这类商品的%w", plugin.ErrCatalogUnsupported) })
	k.first()
	if _, ok := k.option("cpu", "2"); !ok {
		t.Errorf("规格应同步下来")
	}
	// 站长手填了 CPU 的价；上游新增一整项，点名说没有价
	k.exec(`WITH i AS (INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order)
		SELECT id, 'cpu', 'CPU', 'per_unit', 30, 0, 1, 1 FROM pricing_plans WHERE product_id = $1 RETURNING id) SELECT 1`, k.pid)
	k.change(func(p *keepPlugin) { p.mod = addBackup })
	out := keepSyncers[0].run(k)
	k.mustMention("单个同步", out, "备份", "monthly", "不另收钱")
}

// ---- 不封顶的阶梯（魔方 V10） ----

func TestSyncPricesGrownOpenEndedTier(t *testing.T) {
	five := upTier("1", "", "5", "0")
	dearer := []plugin.UpstreamTier{upTier("1", "101", "5", "0"), upTier("101", "", "9", "-400")} // 100 个以后每个 9 元
	single := upTier("100", "", "0", "50")                                                        // 只有「100」一个取值：整段一口价
	perUnit := upTier("100", "", "0.5", "0")
	for _, s := range keepSyncers {
		for _, c := range []struct {
			name         string
			lo           float64
			before       plugin.UpstreamTier
			after        []plugin.UpstreamTier
			unit, flat   string // 站长改过的价；空 = 没改
			untagged     bool   // 站长自己手工加的计价项
			prices       map[string]string
			priced, cost bool // 点名补了成本价 / 点名低于成本
		}{
			{name: "多出来的更贵", lo: 1, before: five, after: dearer, priced: true,
				prices: map[string]string{"100": "550.00", "101": "559.00", "200": "1450.00", "500": "4150.00"}},
			{name: "多出来的一样价", lo: 1, before: five, after: []plugin.UpstreamTier{five},
				prices: map[string]string{"100": "550.00", "200": "1050.00", "500": "2550.00"}},
			{name: "原来只有一个取值", lo: 100, before: single, after: []plugin.UpstreamTier{perUnit}, priced: true,
				prices: map[string]string{"100": "100.00", "200": "150.00", "500": "300.00"}},
			{name: "原来只有一个取值、站长改过价", lo: 100, before: single, after: []plugin.UpstreamTier{perUnit}, unit: "0", flat: "80", priced: true,
				prices: map[string]string{"100": "130.00", "500": "300.00"}},
			{name: "站长写的单价够本", lo: 1, before: five, after: dearer, unit: "9", flat: "0",
				prices: map[string]string{"100": "950.00", "200": "1850.00", "500": "4550.00"}},
			{name: "站长写的单价低于成本", lo: 1, before: five, after: dearer, unit: "6", flat: "0", cost: true,
				prices: map[string]string{"100": "650.00", "200": "1250.00", "500": "3050.00"}},
			{name: "站长手工加的计价项低于成本", lo: 1, before: five, after: dearer, unit: "5", flat: "1", untagged: true, cost: true,
				prices: map[string]string{"100": "551.00", "200": "1051.00"}},
		} {
			t.Run(s.name+"/"+c.name, func(t *testing.T) {
				k := setupKeep(t, "monthly")
				hi := 100.0
				k.change(func(p *keepPlugin) { p.mod = ipSpec(c.lo, hi, c.before) })
				k.first()
				if c.unit != "" {
					k.setTier("monthly", "ipn", c.before.Start, c.unit, c.flat)
				}
				if c.untagged {
					k.exec(`UPDATE pricing_items pi SET metadata = NULL FROM pricing_plans pp WHERE pp.id = pi.plan_id AND pp.product_id = $1 AND pi.spec_code = 'ipn'`, k.pid)
				}
				k.change(func(p *keepPlugin) { p.mod = ipSpec(c.lo, 500, c.after...) })
				out := s.run(k)
				k.want("上限", k.maxOf("ipn"), "500")
				for q, want := range c.prices {
					k.want(q+" 个 IP", k.buy(1, ip(q)), want)
				}
				if got := strings.Contains(out, "cost_priced"); got != c.priced {
					t.Errorf("点名补了成本价 = %v，应 %v：%s", got, c.priced, out)
				}
				if got := strings.Contains(out, "below_cost"); got != c.cost {
					t.Errorf("点名低于成本 = %v，应 %v：%s", got, c.cost, out)
				}
				if c.priced || c.cost {
					k.mustMention(s.name, out, "独立IP", "101-500个", "monthly")
				}
				before := k.query(dumpAll)
				s.run(k)
				if after := k.query(dumpAll); after != before {
					t.Errorf("再同步一次不该再动：\n%s\n变成\n%s", before, after)
				}
			})
		}
	}
}

// 上游停卖年付、又放大了上限：年付那条不封顶的老价比不出够不够本，先不放开；站长在计价页补一段就放开。
// 站长没去改前一段的「结束数量」也要按他补的价收，不能还落在前一段里。
func TestSyncHoldsGrownOpenEndedTierWithoutCost(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually")
			k.change(func(p *keepPlugin) { p.mod = ipSpec(1, 100, upTier("1", "", "5", "0")) })
			k.first()
			k.change(func(p *keepPlugin) {
				p.dropYear, p.extraCPU = true, map[string][2]string{"4": {"60.00", "600.00"}, "8": {"90.00", "900.00"}}
				p.mod = ipSpec(1, 200, upTier("1", "", "5", "0"))
			})
			out := s.run(k)
			k.want("上限先不放大", k.maxOf("ipn"), "100")
			k.mustMention(s.name, out, "101-200个", "4核", "8核", "annually", "held")

			k.addTier("annually", "ipn", "101", nil, "40", "0")
			k.addTier("annually", "cpu", "4", nil, "0", "700")
			k.addTier("annually", "cpu", "8", nil, "0", "950")
			s.run(k)
			k.want("补价后上限放开", k.maxOf("ipn"), "200")
			k.want("年付 150 个 IP 按站长补的价", k.buy(4, ip("150")), "6050.00")
			k.want("年付 100 个 IP 照旧", k.buy(4, ip("100")), "550.00")
			k.want("年付 2 核照旧", k.buy(4, cpu("2")), "235.00")
			k.want("年付 4 核按站长补的价", k.buy(4, cpu("4")), "755.00")
			k.want("年付 8 核按站长补的价", k.buy(4, cpu("8")), "1005.00")
			k.want("月付 4 核按成本价", k.buy(1, cpu("4")), "115.00")
		})
	}
}

// ---- 开头不要钱的那几个 ----

// 上游把下限往下放（10 起 → 1 起）：前面多出来的一段按成本价补上并点名，不能白送。
func TestSyncPricesLoweredMinimum(t *testing.T) {
	for _, s := range keepSyncers {
		for _, open := range []string{"", "101"} { // V10 不封顶 / 老财务有上界
			t.Run(s.name+"/上界"+open, func(t *testing.T) {
				k := setupKeep(t, "monthly", "annually")
				k.change(func(p *keepPlugin) { p.mod = ipSpec(10, 100, upTier("10", open, "5", "0")) })
				k.first()
				k.setTier("monthly", "ipn", "10", "9", "0")
				k.change(func(p *keepPlugin) { p.mod = ipSpec(1, 100, upTier("1", open, "5", "0")) })
				out := s.run(k)
				k.want("3 个 IP 按成本价", k.buy(1, ip("3")), "65.00")
				k.want("9 个 IP 按成本价", k.buy(1, ip("9")), "95.00")
				k.want("10 个 IP 还是站长的价", k.buy(1, ip("10")), "140.00")
				k.want("年付 3 个 IP 按成本价", k.buy(4, ip("3")), "65.00")
				k.mustMention(s.name, out, "独立IP", "1-9个", "成本价", "cost_priced")
			})
		}
	}
}

// 同上，但有方案定不了价：下限先不放，点名。
func TestSyncHoldsLoweredMinimumWithoutCost(t *testing.T) {
	k := setupKeep(t, "monthly", "annually")
	k.change(func(p *keepPlugin) { p.mod = ipSpec(10, 100, upTier("10", "", "5", "0")) })
	k.first()
	k.change(func(p *keepPlugin) { p.dropYear = true; p.mod = ipSpec(1, 100, upTier("1", "", "5", "0")) })
	out := keepSyncers[0].run(k)
	k.want("年付 3 个 IP", k.buy(4, ip("3")), "买不了")
	k.want("月付 3 个 IP", k.buy(1, ip("3")), "买不了")
	k.want("年付 10 个 IP 照旧", k.buy(4, ip("10")), "100.00")
	k.mustMention("单个同步", out, "1-9个", "annually", "held")
}

// 上游前几个本来就不要钱（1 起，价从第 2 个写起）：一直按 0 元卖，不用提示；上游开始收了才点名，价不替站长改。
func TestSyncFreeHeadQuantity(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly")
			k.change(func(p *keepPlugin) { p.mod = ipSpec(1, 100, upTier("2", "101", "5", "-5")) })
			k.first()
			k.want("第 1 个不要钱", k.buy(1, ip("1")), "50.00")
			k.want("3 个", k.buy(1, ip("3")), "60.00")
			if out := s.run(k); strings.Contains(out, "没有配置价格") || strings.Contains(out, "按 0 元") {
				t.Errorf("上游这几个也不收钱，不用提示：%s", out)
			}
			k.change(func(p *keepPlugin) { p.mod = ipSpec(1, 100, upTier("1", "101", "5", "0")) })
			out := s.run(k)
			k.want("上游开始收了，已有的价还是不动", k.buy(1, ip("1")), "50.00")
			k.mustMention(s.name, out, "独立IP", "1个", "按 0 元卖")
		})
	}
}

// ---- 提示和拒绝 ----

// 上游把范围整个挪走（1–100 → 150–500），又有方案定不了新范围的价：扣下以后一个数量都不剩，整个不保存。
func TestSyncRefusesDisjointRange(t *testing.T) {
	for _, r := range [][2]float64{{150, 500}, {150, 0}} {
		k := setupKeep(t, "monthly", "annually")
		k.first()
		before := k.query(dumpAll)
		k.change(func(p *keepPlugin) { p.dropYear = true; p.mod = ipSpec(r[0], r[1], upTier("150", "", "5", "0")) })
		_, err := SyncUpstreamSpecs(k.ctx, k.pid)
		if err == nil || !strings.Contains(err.Error(), "没有保存") || !strings.Contains(err.Error(), "独立IP") || !strings.Contains(err.Error(), "annually") {
			t.Errorf("应不保存，说明是哪一项、哪个方案：%v", err)
		}
		if after := k.query(dumpAll); after != before {
			t.Errorf("没保存的同步不该改东西：\n%s\n变成\n%s", before, after)
		}
		k.want("100 个 IP 照旧能买", k.buy(1, ip("100")), "550.00")
	}
	// 往下挪也一样（100–500 → 1–50）
	k := setupKeep(t, "monthly", "annually")
	k.change(func(p *keepPlugin) { p.mod = ipSpec(100, 500, upTier("100", "", "5", "0")) })
	k.first()
	k.change(func(p *keepPlugin) { p.dropYear = true; p.mod = ipSpec(1, 50, upTier("1", "", "5", "0")) })
	if _, err := SyncUpstreamSpecs(k.ctx, k.pid); err == nil || !strings.Contains(err.Error(), "没有保存") {
		t.Errorf("往下挪也应不保存：%v", err)
	}
}

// 付费镜像按提示手填了价，上游新增一个镜像：先没放开时要说清楚填哪个取值，照着填就放开。
func TestHeldOptionTellsValueToFill(t *testing.T) {
	k := setupKeep(t, "monthly")
	imgs := []plugin.ProductSpecOption{{Label: "CentOS 7", Value: "262"}, {Label: "Windows 2019", Value: "263"}}
	k.change(func(p *keepPlugin) {
		p.mod = func(up *plugin.UpstreamProduct) {
			up.Specs = append(up.Specs, plugin.ProductSpec{Code: "image_id", Name: "镜像", Type: "select", Options: imgs, Default: "262"})
			up.MarkManualPrice("image_id", "上游有付费镜像（Windows 2019）")
		}
	})
	k.first()
	k.exec(`WITH i AS (INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order)
		SELECT id, 'image_id', '镜像', 'tiered', 0, 0, 1, 9 FROM pricing_plans WHERE product_id = $1 RETURNING id)
		INSERT INTO pricing_tiers (pricing_item_id, tier_start, tier_end, unit_price, flat_fee) SELECT id, 262, 263, 0, 0 FROM i UNION ALL SELECT id, 263, NULL, 0, 30 FROM i`, k.pid)
	img := func(v string) map[string]any { return map[string]any{"cpu": "1", "ipn": "1", "image_id": v} }
	imgs = append(imgs, plugin.ProductSpecOption{Label: "Debian 13", Value: "480"})
	k.change(func(p *keepPlugin) { p.max = 200; p.dropYear = true })
	out := keepSyncers[0].run(k)
	k.mustMention("单个同步", out, "Debian 13", "填 480", `"value":"480"`)
	// 站长在计价页加一档：起始 480，结束留空
	k.addTier("monthly", "image_id", "480", nil, "0", "0")
	k.first()
	k.want("Debian 13 不要钱", k.buy(1, img("480")), "55.00")
	k.want("Windows 照旧", k.buy(1, img("263")), "85.00")
	k.want("CentOS 照旧", k.buy(1, img("262")), "55.00")
}

// 新档位夹在两个老档位中间，站长照着加了一档但结束留空：放开以后更大的老档位还是原来的价。
func TestOwnerPricedMiddleOptionKeepsLargerOnes(t *testing.T) {
	k := setupKeep(t, "monthly", "annually")
	k.change(func(p *keepPlugin) { p.extraCPU = map[string][2]string{"8": {"90.00", "900.00"}} })
	k.first()
	k.setTier("annually", "cpu", "8", "0", "333")
	k.change(func(p *keepPlugin) {
		p.dropYear, p.extraCPU = true, map[string][2]string{"4": {"60.00", "600.00"}, "8": {"90.00", "900.00"}}
	})
	out := keepSyncers[0].run(k)
	k.mustMention("单个同步", out, "4核", "起始数量填 4", "结束数量填 8", `"value_end":"8"`)
	k.addTier("annually", "cpu", "4", nil, "0", "222")
	k.want("还没再同步，8 核", k.buy(4, cpu("8")), "277.00") // 站长结束留空，引擎先命中 [4,∞)：他保存的那一刻就这样了
	k.exec(`UPDATE pricing_tiers SET tier_end = 8 WHERE tier_start = 4 AND pricing_item_id IN (SELECT pi.id FROM pricing_items pi JOIN pricing_plans pp ON pp.id = pi.plan_id WHERE pp.product_id = $1 AND pi.spec_code = 'cpu')`, k.pid)
	k.first()
	k.want("年付 2 核照旧", k.buy(4, cpu("2")), "235.00")
	k.want("年付 4 核按站长补的价", k.buy(4, cpu("4")), "277.00")
	k.want("年付 8 核照旧", k.buy(4, cpu("8")), "388.00")
	k.want("月付 8 核照旧", k.buy(1, cpu("8")), "145.00")
}

// 数量范围先没放开时，写明起始和结束各填多少。
func TestHeldRangeTellsValueToFill(t *testing.T) {
	k := setupKeep(t, "monthly", "annually")
	k.first()
	k.change(func(p *keepPlugin) { p.max, p.dropYear = 200, true })
	out := keepSyncers[0].run(k)
	k.mustMention("单个同步", out, "101-200个", "填 101", "填 201", `"value":"101"`, `"value_end":"201"`)
}

// 旧版插件写的价整项重写：原来是多少要列出来，站长好照着改回去。
func TestRewrittenItemListsOldPrices(t *testing.T) {
	k := setupKeep(t, "monthly")
	k.first()
	k.setTier("monthly", "cpu", "2", "0", "25")
	k.setTier("monthly", "ipn", "1", "9", "0")
	old := customResyncRequiredSince[k.plug]
	customResyncRequiredSince[k.plug] = "1.0.4"
	t.Cleanup(func() {
		if old == "" {
			delete(customResyncRequiredSince, k.plug)
		} else {
			customResyncRequiredSince[k.plug] = old
		}
	})
	k.exec(`UPDATE products SET extra = jsonb_set(COALESCE(extra, '{}'), '{upstream_specs_sync}', '{"plugin":"x","plugin_version":"1.0.3"}') WHERE id = $1`, k.pid)
	out := keepSyncers[0].run(k)
	k.want("重写成成本价", k.buy(1, ip("10")), "100.00")
	k.mustMention("单个同步", out, "rewritten", "old_price", "2核 25.00", "1-100个 9.0000/个", "原来的价")
}

// ---- 什么都没变 ----

// 老商品什么都没变，连续同步两次：价格和可买的数量一个不动。各种写法放在一个商品里一起看。
func TestSyncTwiceWithoutChangesTouchesNothing(t *testing.T) {
	for _, s := range keepSyncers {
		t.Run(s.name, func(t *testing.T) {
			k := setupKeep(t, "monthly", "annually", "quarterly")
			num := func(code, name string, lo, hi float64, ts ...plugin.UpstreamTier) func(up *plugin.UpstreamProduct) {
				return func(up *plugin.UpstreamProduct) {
					up.Specs = append(up.Specs, plugin.ProductSpec{Code: code, Name: name, Type: "number", Unit: "个", Min: lo, Max: hi, Step: 1, Default: fmt.Sprint(lo)})
					up.Prices = append(up.Prices, plugin.UpstreamPrice{SpecCode: code, Tiers: map[string][]plugin.UpstreamTier{"37": ts, "40": ts}})
				}
			}
			k.change(func(p *keepPlugin) {
				p.extraCPU = map[string][2]string{"4": {"60.00", "600.00"}, "8": {"90.00", "900.00"}}
				p.mod = func(up *plugin.UpstreamProduct) {
					num("open", "不封顶", 1, 100, upTier("1", "", "5", "0"))(up)
					num("steps", "分段", 1, 100, upTier("1", "11", "5", "0"), upTier("11", "", "9", "-40"))(up)
					num("free", "前几个免费", 1, 50, upTier("3", "51", "5", "-10"))(up)
					num("one", "只有一个取值", 100, 100, upTier("100", "", "0", "50"))(up)
				}
			})
			k.first()
			// 站长各处改过
			k.setTier("monthly", "cpu", "2", "0", "10") // 低于成本是他的事
			k.setTier("monthly", "open", "1", "3", "0")
			k.setTier("annually", "steps", "11", "1", "0")
			k.exec(`UPDATE spec_options so SET status = 2 FROM spec_templates st WHERE st.id = so.template_id AND st.product_id = $1 AND st.code = 'cpu' AND so.value = '8'`, k.pid)
			k.exec(`UPDATE spec_templates SET status = 0 WHERE product_id = $1 AND code = 'bw'`, k.pid)
			k.exec(`DELETE FROM pricing_items pi USING pricing_plans pp WHERE pp.id = pi.plan_id AND pp.product_id = $1 AND pp.billing_cycle = 'annually' AND pi.spec_code = 'one'`, k.pid)
			// 以前的版本留下的：101-200 个没配价
			k.exec(`INSERT INTO pricing_items (plan_id, spec_code, spec_value, price_type, unit_price, setup_fee, min_quantity, sort_order)
				SELECT id, 'ipn', '独立IP', 'per_unit', 7, 0, 1, 9 FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'quarterly'`, k.pid)
			matrix := func() string {
				var b strings.Builder
				for _, cy := range []int32{1, 2, 4} {
					for code, vs := range map[string][]string{"cpu": {"1", "2", "4", "8", "16"}, "ipn": {"0", "1", "50", "100", "101"}, "open": {"1", "100", "101"},
						"steps": {"1", "10", "11", "100"}, "free": {"1", "2", "3", "50", "51"}, "one": {"99", "100", "101"}, "data_disk_size": {"0", "10", "500", "510"}} {
						for _, v := range vs {
							m := map[string]any{"cpu": "1", "ipn": "1"}
							m[code] = v
							fmt.Fprintf(&b, "%d %s=%s %s|", cy, code, v, k.buy(cy, m))
						}
					}
				}
				parts := strings.Split(b.String(), "|")
				sort.Strings(parts)
				return strings.Join(parts, "\n")
			}
			rows, prices := k.query(dumpAll), matrix()
			for i := 1; i <= 2; i++ {
				out := s.run(k)
				if got := k.query(dumpAll); got != rows {
					t.Fatalf("第 %d 次同步以后变了：\n%s\n变成\n%s", i, rows, got)
				}
				if got := matrix(); got != prices {
					t.Fatalf("第 %d 次同步以后客户付的价变了：\n%s\n变成\n%s", i, prices, got)
				}
				for _, w := range []string{"cost_priced", "held", "below_cost", "duplicates"} {
					if strings.Contains(out, w) {
						t.Errorf("第 %d 次：什么都没变，不该有 %s：%s", i, w, out)
					}
				}
			}
		})
	}
}

// 同步在事务里做，占着一条连接：读外币方案的汇率也要用这一条，不能再从池里另取。
func TestSyncUpstreamSpecs_OneConnection(t *testing.T) {
	k := setupKeep(t, "monthly", "annually")
	currency.Invalidate() // 汇率有缓存，清掉才会真的去查
	t.Cleanup(currency.Invalidate)
	k.exec(`UPDATE pricing_plans SET currency = 'XTS' WHERE product_id = $1 AND billing_cycle = 'annually'`, k.pid)
	testsupport.OneConn(t)
	for _, step := range []string{"第一次", "上游没变再同步"} {
		if _, err := SyncUpstreamSpecs(k.ctx, k.pid); err != nil {
			t.Errorf("%s：%v", step, err)
		}
		currency.Invalidate()
	}
}
