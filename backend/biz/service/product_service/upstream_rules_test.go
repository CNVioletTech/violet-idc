package product_service

import (
	"context"
	"errors"
	"strings"
	"testing"

	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/specrule"
)

// fakeRuleCatalog 假上游再带上「高级规则」（SpecRuleSource）。
type fakeRuleCatalog struct {
	fakeCatalog
	rules []specrule.Rule
	warns []string
	err   error
}

func (f *fakeRuleCatalog) ListSpecRules(ctx context.Context, params map[string]any, specs []plugin.ProductSpec) ([]plugin.SpecRule, []string, error) {
	return f.rules, f.warns, f.err
}

// 导入 / 同步上游时规则跟着走：上游规则整批覆盖、手配的不动；同步差异里列出规则变化；
// 读规则失败时只提示，库里原有的上游规则不动（清空等于放开上游不卖的组合）。
func TestUpstreamRulesFollowImportAndResync(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)

	cpu2mem1 := specrule.Rule{Ref: "9",
		When: []specrule.Clause{{Code: "cpu", Op: specrule.OpIn, Values: []string{"2"}}},
		Then: []specrule.Clause{{Code: "memory", Op: specrule.OpIn, Values: []string{"1"}}}}
	fc := &fakeRuleCatalog{fakeCatalog: fakeCatalog{cpu2Month: "18.00"}, rules: []specrule.Rule{cpu2mem1}, warns: []string{"上游规则 #10 的条件「流量」本地没有对应的规格，整条未同步"}}
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return fc, nil
	}
	defer func() { resolveCatalog = old }()

	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "规则跟随测试", CategoryID: tc.childID, ResourceTypeID: tc.crtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_product_id": "4"},
		Markup:          map[string]any{"type": "percent", "value": "0"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	pid := res.ID
	defer func() {
		pool := globals.DB.Pool
		_, _ = pool.Exec(ctx, `DELETE FROM spec_rules WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_items WHERE plan_id IN (SELECT id FROM pricing_plans WHERE product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM pricing_plans WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_options WHERE template_id IN (SELECT id FROM spec_templates WHERE product_id = $1)`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM spec_templates WHERE product_id = $1`, pid)
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, pid)
	}()
	if res.Rules != 1 || !strings.Contains(strings.Join(res.Warnings, "\n"), "#10 的条件「流量」") {
		t.Fatalf("导入结果 rules=%d warnings=%v", res.Rules, res.Warnings)
	}
	list, _ := specrules.ListForAdmin(ctx, pid)
	if len(list.List) != 1 || list.List[0].Source != "upstream" || list.List[0].UpstreamRef != "9" {
		t.Fatalf("导入后规则 = %+v", list.List)
	}

	// 运营再加一条手配规则
	if _, _, err := specrules.CreateManual(ctx, pid, &specrules.RuleInput{
		Then: []specrule.Clause{{Code: "cpu", Op: specrule.OpNotIn, Values: []string{"1"}}}}); err != nil {
		t.Fatalf("手配: %v", err)
	}

	// 上游改了规则：先看差异
	fc.rules = []specrule.Rule{{Ref: "11",
		When: []specrule.Clause{{Code: "cpu", Op: specrule.OpIn, Values: []string{"1"}}},
		Then: []specrule.Clause{{Code: "memory", Op: specrule.OpIn, Values: []string{"1"}}}}}
	fc.warns = nil
	rr, err := ResyncUpstreamProduct(ctx, pid, false)
	if err != nil {
		t.Fatal(err)
	}
	if rr.Rules == nil || len(rr.Rules.Added) != 1 || len(rr.Rules.Removed) != 1 || rr.Rules.Unchanged != 0 ||
		rr.Rules.Added[0] != "当 CPU 为 1核 时，内存 只能选 1GB" {
		t.Fatalf("差异 = %+v", rr.Rules)
	}
	if l, _ := specrules.ListForAdmin(ctx, pid); len(l.List) != 2 || l.List[0].UpstreamRef != "9" {
		t.Fatalf("只看差异不该改库: %+v", l.List)
	}
	// 确认写入：上游的换成新规则，手配的还在
	if _, err := ResyncUpstreamProduct(ctx, pid, true); err != nil {
		t.Fatal(err)
	}
	l, _ := specrules.ListForAdmin(ctx, pid)
	if len(l.List) != 2 || l.List[0].UpstreamRef != "11" || l.List[1].Source != "manual" {
		t.Fatalf("同步后规则 = %+v", l.List)
	}

	// 上游规则读不到：提示一句，原有的上游规则不动
	fc.err = errors.New("上游 500")
	rr, err = ResyncUpstreamProduct(ctx, pid, true)
	if err != nil {
		t.Fatal(err)
	}
	if rr.Rules != nil || !strings.Contains(strings.Join(rr.Warnings, "\n"), "上游组合规则未能读取，保留了原有的上游规则") {
		t.Errorf("读失败: rules=%+v warnings=%v", rr.Rules, rr.Warnings)
	}
	if l, _ := specrules.ListForAdmin(ctx, pid); len(l.List) != 2 || l.List[0].UpstreamRef != "11" {
		t.Errorf("读失败后规则被动了: %+v", l.List)
	}
}
