package specrules

// 后台「组合规则」页签：列表 / 新建 / 修改 / 删除手配规则，上游规则只读。
// 同步上游时 ReplaceUpstream 整批重建 source=upstream 的行，手配的不动。

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/specrule"

	"github.com/bytedance/sonic"
	"github.com/jackc/pgx/v5"
)

// 规则来源。
const (
	SourceManual   = "manual"
	SourceUpstream = "upstream"
)

// AdminRule 后台列表里的一条规则：原样结构 + 一句话描述 + 检查出的问题。
type AdminRule struct {
	StoredRule
	Text   string   `json:"text"`
	Issues []string `json:"issues"`
}

// AdminList 后台列表。Specs 给规则编辑器选规格、选档位用；Issues 是不针对某一条的问题（死路组合等）。
type AdminList struct {
	List   []AdminRule     `json:"list"`
	Specs  []specrule.Spec `json:"specs"`
	Issues []string        `json:"issues"`
}

// ListForAdmin 商品的全部规则（含停用的）与检查结果。检查只算启用中的规则。
func ListForAdmin(ctx context.Context, productID int64) (*AdminList, error) {
	specs, err := LoadSpecs(ctx, productID)
	if err != nil {
		return nil, err
	}
	rules, err := loadRules(ctx, productID, false)
	if err != nil {
		return nil, err
	}
	out := &AdminList{List: []AdminRule{}, Specs: specs, Issues: []string{}}
	if out.Specs == nil {
		out.Specs = []specrule.Spec{}
	}
	var enabled []specrule.Rule
	enabledAt := map[int]int{} // 启用规则下标 → 列表下标
	for i, r := range rules {
		out.List = append(out.List, AdminRule{StoredRule: r, Text: specrule.RuleText(specs, r.Rule), Issues: []string{}})
		if r.Status == 1 {
			enabledAt[len(enabled)] = i
			enabled = append(enabled, r.Rule)
		}
	}
	for _, is := range specrule.Lint(specs, enabled) {
		if li, ok := enabledAt[is.Rule]; ok {
			out.List[li].Issues = append(out.List[li].Issues, is.Message)
		} else {
			out.Issues = append(out.Issues, is.Message)
		}
	}
	return out, nil
}

// RuleInput 新建 / 修改手配规则的入参。
type RuleInput struct {
	When      []specrule.Clause `json:"when"`
	Then      []specrule.Clause `json:"then"`
	Remark    string            `json:"remark"`
	Status    int16             `json:"status"` // 1 启用（默认）2 停用
	SortOrder int               `json:"sort_order"`
}

// normalize 清洗子句：去空白、去重取值；给了取值就不要区间。
func normalize(cs []specrule.Clause) []specrule.Clause {
	out := make([]specrule.Clause, 0, len(cs))
	for _, c := range cs {
		c.Code = strings.TrimSpace(c.Code)
		c.Op = strings.TrimSpace(c.Op)
		var vals []string
		seen := map[string]bool{}
		for _, v := range c.Values {
			v = strings.TrimSpace(v)
			if v != "" && !seen[v] {
				seen[v] = true
				vals = append(vals, v)
			}
		}
		c.Values = vals
		if len(vals) > 0 {
			c.Min, c.Max = nil, nil
		}
		out = append(out, c)
	}
	return out
}

// checkInput 结构合法、引用的规格存在、选项型规格的取值都是现有档位。返回规范化后的规则。
func checkInput(specs []specrule.Spec, in *RuleInput) (specrule.Rule, error) {
	r := specrule.Rule{When: normalize(in.When), Then: normalize(in.Then)}
	if err := specrule.Validate(r); err != nil {
		return r, err
	}
	byCode := map[string]specrule.Spec{}
	for _, sp := range specs {
		byCode[sp.Code] = sp
	}
	for _, c := range append(append([]specrule.Clause{}, r.When...), r.Then...) {
		sp, ok := byCode[c.Code]
		if !ok {
			return r, fmt.Errorf("规格「%s」不存在或已停用", c.Code)
		}
		if len(sp.Options) == 0 {
			continue
		}
		for _, v := range c.Values {
			found := false
			for _, o := range sp.Options {
				if specrule.SameValue(o.Value, v) {
					found = true
					break
				}
			}
			if !found {
				return r, fmt.Errorf("「%s」没有 %s 这一档", sp.Name, v)
			}
		}
	}
	whenCodes := map[string]bool{}
	for _, c := range r.When {
		whenCodes[c.Code] = true
	}
	for _, c := range r.Then {
		if whenCodes[c.Code] {
			return r, fmt.Errorf("「%s」不能既做条件又被限制", byCode[c.Code].Name)
		}
	}
	return r, nil
}

// warningsAfterSave 保存后整个商品的检查结果（只给提示，不拦）。
func warningsAfterSave(ctx context.Context, productID int64) []string {
	list, err := ListForAdmin(ctx, productID)
	if err != nil {
		return nil
	}
	var out []string
	for _, r := range list.List {
		for _, m := range r.Issues {
			out = append(out, "规则「"+r.Text+"」："+m)
		}
	}
	return append(out, list.Issues...)
}

// CreateManual 新建一条手配规则，返回 id 与保存后的检查提示。
func CreateManual(ctx context.Context, productID int64, in *RuleInput) (int64, []string, error) {
	specs, err := LoadSpecs(ctx, productID)
	if err != nil {
		return 0, nil, err
	}
	if len(specs) == 0 {
		return 0, nil, errors.New("商品还没有规格，先配规格再加规则")
	}
	r, err := checkInput(specs, in)
	if err != nil {
		return 0, nil, err
	}
	w, _ := sonic.MarshalString(r.When)
	t, _ := sonic.MarshalString(r.Then)
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO spec_rules (product_id, source, when_clauses, then_clauses, remark, sort_order, status, created_at, updated_at)
		VALUES ($1, 'manual', $2::jsonb, $3::jsonb, NULLIF($4,''), $5, $6, NOW(), NOW()) RETURNING id`,
		productID, w, t, strings.TrimSpace(in.Remark), in.SortOrder, statusOf(in.Status)).Scan(&id); err != nil {
		return 0, nil, err
	}
	return id, warningsAfterSave(ctx, productID), nil
}

// UpdateManual 修改手配规则；上游同步来的规则只读。
func UpdateManual(ctx context.Context, id int64, in *RuleInput) ([]string, error) {
	productID, source, err := ruleOwner(ctx, id)
	if err != nil {
		return nil, err
	}
	if source != SourceManual {
		return nil, errors.New("上游同步的规则不能修改，想更严格请另加一条手配规则")
	}
	specs, err := LoadSpecs(ctx, productID)
	if err != nil {
		return nil, err
	}
	r, err := checkInput(specs, in)
	if err != nil {
		return nil, err
	}
	w, _ := sonic.MarshalString(r.When)
	t, _ := sonic.MarshalString(r.Then)
	if _, err := globals.DB.Pool.Exec(ctx, `
		UPDATE spec_rules SET when_clauses = $2::jsonb, then_clauses = $3::jsonb, remark = NULLIF($4,''),
		       sort_order = $5, status = $6, updated_at = NOW()
		 WHERE id = $1`, id, w, t, strings.TrimSpace(in.Remark), in.SortOrder, statusOf(in.Status)); err != nil {
		return nil, err
	}
	return warningsAfterSave(ctx, productID), nil
}

// DeleteManual 删除手配规则。
func DeleteManual(ctx context.Context, id int64) error {
	_, source, err := ruleOwner(ctx, id)
	if err != nil {
		return err
	}
	if source != SourceManual {
		return errors.New("上游同步的规则不能删除，它跟着上游走：上游删了，下次同步这里也会消失")
	}
	_, err = globals.DB.Pool.Exec(ctx, `DELETE FROM spec_rules WHERE id = $1`, id)
	return err
}

func ruleOwner(ctx context.Context, id int64) (int64, string, error) {
	var productID int64
	var source string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT product_id, source FROM spec_rules WHERE id = $1`, id).Scan(&productID, &source)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, "", errors.New("规则不存在")
	}
	return productID, source, err
}

func statusOf(s int16) int16 {
	if s == 2 {
		return 2
	}
	return 1
}

// ReplaceUpstream 在事务里用上游规则整批替换该商品 source=upstream 的规则，手配的不动。
func ReplaceUpstream(ctx context.Context, tx pgx.Tx, productID int64, rules []specrule.Rule) error {
	if _, err := tx.Exec(ctx, `DELETE FROM spec_rules WHERE product_id = $1 AND source = 'upstream'`, productID); err != nil {
		return err
	}
	for i, r := range rules {
		w, _ := sonic.MarshalString(nonNil(r.When))
		t, _ := sonic.MarshalString(nonNil(r.Then))
		if _, err := tx.Exec(ctx, `
			INSERT INTO spec_rules (product_id, source, upstream_ref, when_clauses, then_clauses, sort_order, status, created_at, updated_at)
			VALUES ($1, 'upstream', NULLIF($2,''), $3::jsonb, $4::jsonb, $5, 1, NOW(), NOW())`,
			productID, r.Ref, w, t, i); err != nil {
			return err
		}
	}
	return nil
}

func nonNil(cs []specrule.Clause) []specrule.Clause {
	if cs == nil {
		return []specrule.Clause{}
	}
	return cs
}

// RuleDiff 同步上游前后的规则变化（同步差异确认里给运营看）。
type RuleDiff struct {
	Added     []string `json:"added"`
	Removed   []string `json:"removed"`
	Unchanged int      `json:"unchanged"`
}

// Empty 没有变化。
func (d RuleDiff) Empty() bool { return len(d.Added) == 0 && len(d.Removed) == 0 }

// DiffUpstream 库里现有的上游规则 vs 这次读到的上游规则。newSpecs 是这次同步出的规格（描述新增规则用）。
func DiffUpstream(ctx context.Context, productID int64, newSpecs []specrule.Spec, rules []specrule.Rule) (RuleDiff, error) {
	d := RuleDiff{Added: []string{}, Removed: []string{}}
	cur, err := loadRules(ctx, productID, false)
	if err != nil {
		return d, err
	}
	curSpecs, _ := LoadSpecs(ctx, productID)
	old := map[string]int{}
	for _, r := range cur {
		if r.Source == SourceUpstream {
			old[ruleKey(r.Rule)]++
		}
	}
	for _, r := range rules {
		k := ruleKey(r)
		if old[k] > 0 {
			old[k]--
			d.Unchanged++
			continue
		}
		d.Added = append(d.Added, specrule.RuleText(newSpecs, r))
	}
	for _, r := range cur {
		if r.Source != SourceUpstream {
			continue
		}
		k := ruleKey(r.Rule)
		if old[k] > 0 {
			old[k]--
			d.Removed = append(d.Removed, specrule.RuleText(curSpecs, r.Rule))
		}
	}
	return d, nil
}

// ruleKey 规则的比较键：子句排序后序列化，忽略 Ref。
func ruleKey(r specrule.Rule) string {
	norm := func(cs []specrule.Clause) []string {
		out := make([]string, 0, len(cs))
		for _, c := range cs {
			b, _ := sonic.MarshalString(c)
			out = append(out, b)
		}
		sort.Strings(out)
		return out
	}
	return strings.Join(norm(r.When), "&") + "=>" + strings.Join(norm(r.Then), "|")
}

// SpecsFromPlugin 渠道给的规格定义 → 规则计算用的规格（同步时描述规则、检查用）。
func SpecsFromPlugin(sps []plugin.ProductSpec) []specrule.Spec {
	out := make([]specrule.Spec, 0, len(sps))
	for _, sp := range sps {
		s := specrule.Spec{Code: sp.Code, Name: sp.Name, Unit: sp.Unit, When: sp.When, Default: sp.Default}
		for _, o := range sp.Options {
			s.Options = append(s.Options, specrule.Option{Label: o.Label, Value: o.Value})
		}
		if sp.Type == "number" {
			lo, hi := sp.Min, sp.Max
			s.Min, s.Max = &lo, &hi
			if sp.Step > 0 {
				st := sp.Step
				s.Step = &st
			}
		}
		out = append(out, s)
	}
	return out
}
