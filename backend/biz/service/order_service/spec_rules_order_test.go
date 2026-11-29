package order_service

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/biz/model/hertz/order"
	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/specrule"

	"google.golang.org/protobuf/types/known/structpb"
)

// seedRuleSpecs 给商品建客户反馈里那套规格（线路 / CPU / 内存 / 按线路的带宽）与上游同款规则：
// 2 核只能 2/4G，4 核只能 4/8G；8 核起带宽只能 200M / 1000M（线路 58 只有 100M → 死路）。
func seedRuleSpecs(ctx context.Context, t *testing.T, productID int64) {
	t.Helper()
	pool := globals.DB.Pool
	tpl := func(code, name, unit, when string, sort int, opts ...string) {
		var id int64
		var dep any
		if when != "" {
			dep = when
		}
		if err := pool.QueryRow(ctx, `
			INSERT INTO spec_templates (product_id, name, code, input_type, unit, required, default_value, depends_on, sort_order, status)
			VALUES ($1, $2, $3, 'select', $4, false, $5, $6::jsonb, $7, 1) RETURNING id`,
			productID, name, code, unit, opts[0], dep, sort).Scan(&id); err != nil {
			t.Fatalf("seed spec %s: %v", code, err)
		}
		for i, v := range opts {
			if _, err := pool.Exec(ctx, `INSERT INTO spec_options (template_id, label, value, price_factor, sort_order, status)
				VALUES ($1, $2, $3, 1, $4, 1)`, id, v+unit, v, i); err != nil {
				t.Fatalf("seed option: %v", err)
			}
		}
	}
	tpl("line_id", "线路", "", "", 0, "57", "58")
	tpl("cpu", "CPU", "核", "", 1, "2", "4", "8")
	tpl("memory", "内存", "GB", "", 2, "2", "4", "8", "16")
	tpl("bw", "带宽", "Mbps", `{"line_id":"57"}`, 3, "1000")
	tpl("bw_l58", "带宽", "Mbps", `{"line_id":"58"}`, 4, "100")
	f := func(v float64) *float64 { return &v }
	bwThen := func(vals ...float64) []specrule.Clause {
		var out []specrule.Clause
		for _, code := range []string{"bw", "bw_l58"} {
			for _, v := range vals {
				out = append(out, specrule.Clause{Code: code, Op: specrule.OpIn, Min: f(v), Max: f(v)})
			}
		}
		return out
	}
	rules := []specrule.Rule{
		{Ref: "155", When: []specrule.Clause{{Code: "cpu", Op: specrule.OpIn, Values: []string{"2"}}},
			Then: append([]specrule.Clause{{Code: "memory", Op: specrule.OpIn, Values: []string{"2", "4"}}}, bwThen(100, 1000)...)},
		{Ref: "156", When: []specrule.Clause{{Code: "cpu", Op: specrule.OpIn, Values: []string{"4"}}},
			Then: append([]specrule.Clause{{Code: "memory", Op: specrule.OpIn, Values: []string{"4", "8"}}}, bwThen(100, 1000)...)},
		{Ref: "157", When: []specrule.Clause{{Code: "cpu", Op: specrule.OpIn, Values: []string{"8"}}},
			Then: append([]specrule.Clause{{Code: "memory", Op: specrule.OpIn, Values: []string{"8", "16"}}}, bwThen(200, 1000)...)},
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if err := specrules.ReplaceUpstream(ctx, tx, productID, rules); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
}

func cleanupRuleSpecs(ctx context.Context, productID int64) {
	pool := globals.DB.Pool
	_, _ = pool.Exec(ctx, `DELETE FROM spec_rules WHERE product_id = $1`, productID)
	_, _ = pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, productID)
	_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, productID)
}

// 代客下单与客户下单走同一个建单内核：违反组合规则的配置被拒，报错里写明冲突；合法组合照常成交。
func TestCreateOrder_SpecComboRules(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()
	seedRuleSpecs(ctx, t, f.productID)
	defer cleanupRuleSpecs(ctx, f.productID)

	create := func(specs map[string]any) (*order.OrderInfo, int, string) {
		st, err := structpb.NewStruct(specs)
		if err != nil {
			t.Fatal(err)
		}
		cycle := int32(1)
		rctx := errdetail.With(ctx)
		info, rc := Get().AdminCreateOrder(rctx, f.c, &order.AdminCreateOrderReq{
			TenantId: f.tenantID, ProductId: f.productID, BillingType: 1, BillingCycle: &cycle, Specs: st})
		if info != nil {
			f.track(info.Id)
		}
		return info, rc, errdetail.Get(rctx)
	}

	// 客户的例子：4 核 + 2G
	_, rc, detail := create(map[string]any{"line_id": "57", "cpu": "4", "memory": "2", "bw": "1000"})
	if rc != code.SpecComboNotAllowed {
		t.Fatalf("4核2G code = %d, want %d", rc, code.SpecComboNotAllowed)
	}
	if detail != "CPU 为 4核 时，内存 只能选 4GB、8GB（当前选的是 2GB）" {
		t.Errorf("detail = %q", detail)
	}
	// 数字形式提交（开放 API 常见）同样拦
	if _, rc, _ := create(map[string]any{"line_id": float64(57), "cpu": float64(4), "memory": float64(2), "bw": float64(1000)}); rc != code.SpecComboNotAllowed {
		t.Errorf("数字形式 code = %d", rc)
	}
	// 线路 58 只有 100M，8 核要 200M 起
	if _, rc, detail := create(map[string]any{"line_id": "58", "cpu": "8", "memory": "8", "bw_l58": "100"}); rc != code.SpecComboNotAllowed || !strings.Contains(detail, "带宽 只能选 200Mbps 或 1000Mbps") {
		t.Errorf("线路58 8核 code=%d detail=%q", rc, detail)
	}
	// 不是可选档位：3 核
	if _, rc, detail := create(map[string]any{"line_id": "57", "cpu": "3", "memory": "4", "bw": "1000"}); rc != code.InvalidSpecs || detail != "CPU 没有 3 这一档" {
		t.Errorf("3核 code=%d detail=%q", rc, detail)
	}
	// 合法组合；隐藏的 bw_l58 残留值不参与（被显示条件剔除）
	info, rc, detail := create(map[string]any{"line_id": "57", "cpu": "4", "memory": "8", "bw": "1000", "bw_l58": "100"})
	if rc != code.OrderSuccess || info == nil {
		t.Fatalf("合法组合 code=%d detail=%q", rc, detail)
	}

	// 停用规则后同样的组合放行
	if _, err := globals.DB.Pool.Exec(ctx, `UPDATE spec_rules SET status = 2 WHERE product_id = $1`, f.productID); err != nil {
		t.Fatal(err)
	}
	if _, rc, detail := create(map[string]any{"line_id": "57", "cpu": "4", "memory": "2", "bw": "1000"}); rc != code.OrderSuccess {
		t.Errorf("规则停用后 code=%d detail=%q", rc, detail)
	}
}

// 变配只追究本次改动的规格：老实例 4 核 2G（早于规则）改带宽不拦，改内存成非法组合要拦。
func TestCheckChange_OnlyTouchedSpecs(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()
	seedRuleSpecs(ctx, t, f.productID)
	defer cleanupRuleSpecs(ctx, f.productID)

	existing := map[string]any{"line_id": "57", "cpu": "4", "memory": "2", "bw": "1000", "_domain_id": 1, "hostname": "x"}
	if rc := specrules.CheckChange(ctx, f.productID, existing, map[string]any{"bw": "1000"}); rc != code.Success {
		t.Errorf("只改带宽 code = %d", rc)
	}
	rctx := errdetail.With(ctx)
	if rc := specrules.CheckChange(rctx, f.productID, map[string]any{"line_id": "57", "cpu": "4", "memory": "8", "bw": "1000"},
		map[string]any{"memory": "2"}); rc != code.SpecComboNotAllowed {
		t.Errorf("内存改成 2G code = %d", rc)
	}
	if !strings.Contains(errdetail.Get(rctx), "内存 只能选 4GB、8GB") {
		t.Errorf("detail = %q", errdetail.Get(rctx))
	}
	// 改 CPU 成 8 核而内存还是 4G：条件涉及改动规格，要拦
	if rc := specrules.CheckChange(ctx, f.productID, map[string]any{"line_id": "57", "cpu": "4", "memory": "4", "bw": "1000"},
		map[string]any{"cpu": "8"}); rc != code.SpecComboNotAllowed {
		t.Errorf("CPU 改 8 核 code = %d", rc)
	}
	// 变配弹窗把整份规格带回来、只改了带宽：没动的 CPU / 内存（早于规则的 4 核 2G）不追究
	if rc := specrules.CheckChange(ctx, f.productID, existing, map[string]any{"line_id": "57", "cpu": float64(4), "memory": "2", "bw": "1000"}); rc != code.Success {
		t.Errorf("整份带回 code = %d", rc)
	}
	// 实例上的档位已下架（3 核），原样带回不拦；改成不存在的档位要拦
	if rc := specrules.CheckChange(ctx, f.productID, map[string]any{"line_id": "57", "cpu": "3", "memory": "4", "bw": "1000"},
		map[string]any{"cpu": "3", "memory": "4"}); rc != code.Success {
		t.Errorf("下架档位原样带回 code = %d", rc)
	}
	if rc := specrules.CheckChange(ctx, f.productID, existing, map[string]any{"memory": "3"}); rc != code.InvalidSpecs {
		t.Errorf("改成不存在的档位 code = %d", rc)
	}
	// 线路 58 的实例只改带宽：显示条件按合并后的配置算（请求里没有 line_id）
	if rc := specrules.CheckChange(ctx, f.productID, map[string]any{"line_id": "58", "cpu": "2", "memory": "2", "bw_l58": "100"},
		map[string]any{"bw_l58": "100"}); rc != code.Success {
		t.Errorf("线路58 改带宽 code = %d", rc)
	}
	// 询价提示
	if vs := specrules.Violations(ctx, f.productID, existing); len(vs) != 1 || !strings.HasPrefix(vs[0], "CPU 为 4核 时") {
		t.Errorf("violations = %v", vs)
	}
}

// 后台：上游规则只读、手配规则增删改，保存后给出死路组合等提示；同步差异按规则比较。
func TestSpecRulesAdmin(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	f, cleanup := newAdminFixture(ctx, t)
	defer cleanup()
	seedRuleSpecs(ctx, t, f.productID)
	defer cleanupRuleSpecs(ctx, f.productID)

	list, err := specrules.ListForAdmin(ctx, f.productID)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.List) != 3 || list.List[0].Source != "upstream" || list.List[0].UpstreamRef != "155" {
		t.Fatalf("list = %+v", list.List)
	}
	if list.List[1].Text != "当 CPU 为 4核 时，内存 只能选 4GB、8GB；带宽 只能选 100Mbps 或 1000Mbps" {
		t.Errorf("text = %q", list.List[1].Text)
	}
	if !strings.Contains(strings.Join(list.Issues, "\n"), "当 线路 为 58 且 CPU 为 8核 时，带宽 没有可选值") {
		t.Errorf("issues = %v", list.Issues)
	}
	upID := list.List[0].ID
	if _, err := specrules.UpdateManual(ctx, upID, &specrules.RuleInput{Then: []specrule.Clause{{Code: "cpu", Op: "in", Values: []string{"2"}}}}); err == nil {
		t.Error("上游规则不该能改")
	}
	if err := specrules.DeleteManual(ctx, upID); err == nil {
		t.Error("上游规则不该能删")
	}

	// 手配：线路 58 不能选 8 核（把死路堵上）
	in := &specrules.RuleInput{
		When: []specrule.Clause{{Code: "line_id", Op: "in", Values: []string{"58"}}},
		Then: []specrule.Clause{{Code: "cpu", Op: "not_in", Values: []string{"8", "8"}}},
	}
	id, warns, err := specrules.CreateManual(ctx, f.productID, in)
	if err != nil || id == 0 {
		t.Fatalf("create: %v", err)
	}
	if strings.Contains(strings.Join(warns, "\n"), "没有可选值") {
		t.Errorf("堵上死路后不该再有死路提示: %v", warns)
	}
	// 不存在的档位 / 规格直接拒
	if _, _, err := specrules.CreateManual(ctx, f.productID, &specrules.RuleInput{Then: []specrule.Clause{{Code: "cpu", Op: "in", Values: []string{"64"}}}}); err == nil || !strings.Contains(err.Error(), "没有 64 这一档") {
		t.Errorf("err = %v", err)
	}
	if _, _, err := specrules.CreateManual(ctx, f.productID, &specrules.RuleInput{Then: []specrule.Clause{{Code: "gpu", Op: "in", Values: []string{"1"}}}}); err == nil {
		t.Error("不存在的规格应当报错")
	}
	in.Status = 2
	if _, err := specrules.UpdateManual(ctx, id, in); err != nil {
		t.Fatal(err)
	}
	if got := specrules.PublicRules(ctx, f.productID); len(got) != 3 {
		t.Errorf("停用的手配规则不该给购买页: %d", len(got))
	}
	if err := specrules.DeleteManual(ctx, id); err != nil {
		t.Fatal(err)
	}

	// 同步差异：上游删掉 #157、新增一条
	specs, _ := specrules.LoadSpecs(ctx, f.productID)
	cur, _ := specrules.Load(ctx, f.productID)
	next := append([]specrule.Rule{}, cur.Rules[:2]...)
	next = append(next, specrule.Rule{When: []specrule.Clause{{Code: "cpu", Op: "in", Values: []string{"8"}}},
		Then: []specrule.Clause{{Code: "memory", Op: "in", Values: []string{"16"}}}})
	d, err := specrules.DiffUpstream(ctx, f.productID, specs, next)
	if err != nil {
		t.Fatal(err)
	}
	if d.Unchanged != 2 || len(d.Added) != 1 || len(d.Removed) != 1 || d.Added[0] != "当 CPU 为 8核 时，内存 只能选 16GB" {
		t.Errorf("diff = %+v", d)
	}
}
