package specrules

// 规格组合规则（spec_rules）与规格取值在服务端的裁决，计算本身在 pkg/specrule。
//
// 新购（下单 / 购物车结算 / 开放 API / 代客下单）走 CheckPurchase，变配走 CheckChange：
// 先查取值本身（是不是可选档位、在不在范围和刻度上、必填有没有填），再查组合规则。
// 违反时返回错误码，并把「哪里不对」记进 errdetail，响应文案里客户能直接看到。
// 询价不拦，只用 Violations 把违反的规则作为提示带回去。

import (
	"context"
	"strconv"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/specrule"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Set 一个商品的规格定义与启用中的组合规则。
type Set struct {
	Specs   []specrule.Spec
	Rules   []specrule.Rule
	RuleIDs []int64 // 与 Rules 一一对应
}

// LoadSpecs 商品启用中的规格（含启用中的选项），按 sort_order 排。
func LoadSpecs(ctx context.Context, productID int64) ([]specrule.Spec, error) {
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT t.id, t.code, t.name, COALESCE(t.input_type,''), COALESCE(t.unit,''), COALESCE(t.required,false),
		       t.min_value::text, t.max_value::text, t.step::text, COALESCE(t.default_value,''),
		       COALESCE(t.depends_on::text,'')
		  FROM spec_templates t
		 WHERE t.product_id = $1 AND t.status = 1 AND t.deleted_at IS NULL
		 ORDER BY t.sort_order, t.id`, productID)
	if err != nil {
		return nil, err
	}
	var specs []specrule.Spec
	idx := map[int64]int{}
	selects := map[int]bool{}
	for rows.Next() {
		var id int64
		var sp specrule.Spec
		var minV, maxV, stepV *string
		var when, inputType string
		if err := rows.Scan(&id, &sp.Code, &sp.Name, &inputType, &sp.Unit, &sp.Required, &minV, &maxV, &stepV, &sp.Default, &when); err != nil {
			rows.Close()
			return nil, err
		}
		sp.Min, sp.Max, sp.Step = parseNum(minV), parseNum(maxV), parseNum(stepV)
		if when != "" && when != "null" {
			var m map[string]any
			if sonic.UnmarshalString(when, &m) == nil && len(m) > 0 {
				sp.When = map[string]string{}
				for k, v := range m {
					sp.When[k] = specrule.Str(v)
				}
			}
		}
		// 数值输入（后台的 input / slider，同步来的 number）才按范围和刻度校验；
		// 文本之类自由输入不校验取值。下拉在选项读出来后再判断（没配选项的也算自由输入）。
		switch inputType {
		case "input", "number", "slider", "select":
		default:
			sp.Free = true
		}
		selects[len(specs)] = inputType == "select"
		idx[id] = len(specs)
		specs = append(specs, sp)
	}
	rows.Close()
	if len(specs) == 0 {
		return nil, rows.Err()
	}
	ids := make([]int64, 0, len(idx))
	for id := range idx {
		ids = append(ids, id)
	}
	orows, err := globals.DB.Pool.Query(ctx, `
		SELECT template_id, label, value FROM spec_options
		 WHERE template_id = ANY($1) AND status = 1
		 ORDER BY sort_order, id`, ids)
	if err != nil {
		return nil, err
	}
	defer orows.Close()
	for orows.Next() {
		var tid int64
		var o specrule.Option
		if err := orows.Scan(&tid, &o.Label, &o.Value); err != nil {
			return nil, err
		}
		if i, ok := idx[tid]; ok {
			specs[i].Options = append(specs[i].Options, o)
		}
	}
	if err := orows.Err(); err != nil {
		return nil, err
	}
	for i := range specs {
		if selects[i] && len(specs[i].Options) == 0 {
			specs[i].Free = true
		}
	}
	return specs, nil
}

func parseNum(p *string) *float64 {
	if p == nil {
		return nil
	}
	f, err := strconv.ParseFloat(strings.TrimSpace(*p), 64)
	if err != nil {
		return nil
	}
	return &f
}

// Load 商品启用中的规格与启用中的规则。
func Load(ctx context.Context, productID int64) (*Set, error) {
	specs, err := LoadSpecs(ctx, productID)
	if err != nil {
		return nil, err
	}
	set := &Set{Specs: specs}
	rules, err := loadRules(ctx, productID, true)
	if err != nil {
		return nil, err
	}
	for _, r := range rules {
		set.Rules = append(set.Rules, r.Rule)
		set.RuleIDs = append(set.RuleIDs, r.ID)
	}
	return set, nil
}

// StoredRule 库里的一条规则。
type StoredRule struct {
	ID          int64             `json:"id"`
	Source      string            `json:"source"`
	UpstreamRef string            `json:"upstream_ref,omitempty"`
	Remark      string            `json:"remark,omitempty"`
	SortOrder   int               `json:"sort_order"`
	Status      int16             `json:"status"`
	Rule        specrule.Rule     `json:"-"`
	When        []specrule.Clause `json:"when"`
	Then        []specrule.Clause `json:"then"`
}

func loadRules(ctx context.Context, productID int64, onlyEnabled bool) ([]StoredRule, error) {
	q := `SELECT id, source, COALESCE(upstream_ref,''), COALESCE(remark,''), COALESCE(sort_order,0), COALESCE(status,1),
	             when_clauses::text, then_clauses::text
	        FROM spec_rules WHERE product_id = $1`
	if onlyEnabled {
		q += ` AND status = 1`
	}
	// 上游的在前（按上游顺序），手配的在后
	q += ` ORDER BY CASE WHEN source = 'upstream' THEN 0 ELSE 1 END, sort_order, id`
	rows, err := globals.DB.Pool.Query(ctx, q, productID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []StoredRule
	for rows.Next() {
		var r StoredRule
		var w, t string
		if err := rows.Scan(&r.ID, &r.Source, &r.UpstreamRef, &r.Remark, &r.SortOrder, &r.Status, &w, &t); err != nil {
			return nil, err
		}
		_ = sonic.UnmarshalString(w, &r.Rule.When)
		_ = sonic.UnmarshalString(t, &r.Rule.Then)
		if r.Rule.When == nil {
			r.Rule.When = []specrule.Clause{}
		}
		r.When, r.Then = r.Rule.When, r.Rule.Then
		out = append(out, r)
	}
	return out, rows.Err()
}

// selectionFor 把提交的 specs 转成规则计算用的选择。
func selectionFor(specs map[string]any) specrule.Selection {
	return specrule.SelectionOf(specs)
}

// firstProblems 把问题拼成一句话给客户看，最多三条。
func firstProblems(msgs []string) string {
	if len(msgs) > 3 {
		msgs = append(msgs[:3:3], "等 "+strconv.Itoa(len(msgs))+" 处")
	}
	return strings.Join(msgs, "；")
}

// CheckPurchase 新购的规格取值与组合规则校验。specs 应已剔除显示条件不满足的规格（Prune）。
// 商品没有规格模板时直接放行（取值白名单由调用方另外把关）。
func CheckPurchase(ctx context.Context, productID int64, specs map[string]any) int {
	if productID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return code.Success
	}
	set, err := Load(ctx, productID)
	if err != nil {
		// 读不到规格定义时不拦：白名单校验已经 fail-closed，这里只是更细的一层
		hlog.CtxWarnf(ctx, "specrules: load product=%d failed: %v", productID, err)
		return code.Success
	}
	if len(set.Specs) == 0 {
		return code.Success
	}
	sel := selectionFor(specs)
	if issues := specrule.CheckValues(set.Specs, sel, nil); len(issues) > 0 {
		msgs := make([]string, 0, len(issues))
		for _, is := range issues {
			msgs = append(msgs, specrule.ValueIssueText(set.Specs, is))
		}
		hlog.CtxInfof(ctx, "specrules: product=%d 规格取值不合法 %v", productID, msgs)
		errdetail.Set(ctx, firstProblems(msgs))
		return code.InvalidSpecs
	}
	if vs := specrule.Check(set.Specs, set.Rules, sel); len(vs) > 0 {
		msgs := violationTexts(set, vs)
		hlog.CtxInfof(ctx, "specrules: product=%d 违反组合规则 %v", productID, msgs)
		errdetail.Set(ctx, firstProblems(msgs))
		return code.SpecComboNotAllowed
	}
	return code.Success
}

// CheckChange 变配校验：按「实例当前规格 ∪ 本次提交」的完整配置判断，但只追究本次改动的规格——
// 取值只查改了的；规则只追究目标或条件涉及改动规格的。老实例的配置可能早于规则或档位调整，
// 只改带宽不该因为当初的 CPU / 内存组合被拒。
func CheckChange(ctx context.Context, productID int64, existing, submitted map[string]any) int {
	if productID <= 0 || len(submitted) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return code.Success
	}
	set, err := Load(ctx, productID)
	if err != nil {
		hlog.CtxWarnf(ctx, "specrules: load product=%d failed: %v", productID, err)
		return code.Success
	}
	if len(set.Specs) == 0 {
		return code.Success
	}
	merged := Merge(existing, submitted)
	// 「改动」= 提交值与实例当前值不同的键。变配弹窗常把整份规格原样带回来再改一两项，
	// 没动的那些不能算进来，否则老实例上已下架的档位会让任何变配都过不去。
	cur := selectionFor(existing)
	changed := map[string]bool{}
	for k, v := range selectionFor(submitted) {
		if old, ok := cur[k]; !ok || !specrule.SameValue(old, v) {
			changed[k] = true
		}
	}
	if issues := specrule.CheckValues(set.Specs, merged, changed); len(issues) > 0 {
		msgs := make([]string, 0, len(issues))
		for _, is := range issues {
			msgs = append(msgs, specrule.ValueIssueText(set.Specs, is))
		}
		errdetail.Set(ctx, firstProblems(msgs))
		return code.InvalidSpecs
	}
	var hit []specrule.Violation
	for _, v := range specrule.Check(set.Specs, set.Rules, merged) {
		if v.Touches(set.Rules, changed) {
			hit = append(hit, v)
		}
	}
	if len(hit) > 0 {
		msgs := violationTexts(set, hit)
		hlog.CtxInfof(ctx, "specrules: product=%d 变配违反组合规则 %v", productID, msgs)
		errdetail.Set(ctx, firstProblems(msgs))
		return code.SpecComboNotAllowed
	}
	return code.Success
}

// Merge 实例当前规格叠上本次提交（提交的优先）。
func Merge(existing, submitted map[string]any) specrule.Selection {
	out := selectionFor(existing)
	for k, v := range selectionFor(submitted) {
		out[k] = v
	}
	return out
}

// Violations 当前选择违反了哪些组合规则（一句话一条），不拦。询价、后台改实例配置用。
func Violations(ctx context.Context, productID int64, specs map[string]any) []string {
	if productID <= 0 || len(specs) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return nil
	}
	set, err := Load(ctx, productID)
	if err != nil || len(set.Rules) == 0 {
		return nil
	}
	return violationTexts(set, specrule.Check(set.Specs, set.Rules, selectionFor(specs)))
}

func violationTexts(set *Set, vs []specrule.Violation) []string {
	out := make([]string, 0, len(vs))
	seen := map[string]bool{}
	for _, v := range vs {
		s := specrule.ViolationText(set.Specs, set.Rules, v)
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// PublicRule 购买页拿到的规则（只有结构，不带来源和备注）。
type PublicRule struct {
	When []specrule.Clause `json:"when"`
	Then []specrule.Clause `json:"then"`
}

// PublicRules 商品启用中的组合规则，给购买页 / 代客下单做联动。读失败返回空（购买页退化成不联动，下单仍由后端拦）。
func PublicRules(ctx context.Context, productID int64) []PublicRule {
	out := []PublicRule{}
	if productID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rules, err := loadRules(ctx, productID, true)
	if err != nil {
		hlog.CtxWarnf(ctx, "specrules: load rules product=%d failed: %v", productID, err)
		return out
	}
	for _, r := range rules {
		out = append(out, PublicRule{When: r.Rule.When, Then: r.Rule.Then})
	}
	return out
}
