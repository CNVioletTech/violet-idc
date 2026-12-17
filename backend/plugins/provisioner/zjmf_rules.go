package provisioner

// 魔方云 / 魔方物理机（mf_cloud / mf_dcim）的「高级规则」→ 本地规格组合规则。
//
// 规则在下单页接口里，下游调用也照样给（reserver 只改价格，不动它）：
//
//	GET console/v1/product/{pid}/re<模块>/order_page?is_downstream=1 → data.limit_rule[]
//	  {id, rule: {cpu: {opt, value[]}, memory: {opt, value[] | min/max}, data_center: {opt, id[]},
//	              image: {opt, id[]}, ipv4_num|bw|flow: {opt, min/max}},
//	   result: {cpu|memory|image|system_disk|ipv4_num|bw|flow: [{opt, value[] | id[] | min/max}]}}
//
// 语义（上游 LimitRuleModel::checkLimitRule）：rule 里的条件全部满足才命中；result 每个键的
// 多项满足任一即可、各键都要满足；多条命中各自都要满足。min 空按 0、max 空按不限，闭区间。
// 与 pkg/specrule 一致，只需把上游配置项键换成本地规格 code。

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"

	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/specrule"
)

// ListSpecRules 实现 plugin.SpecRuleSource。通用产品（idcsmart_common）没有高级规则。
func (p *zjmfPlugin) ListSpecRules(ctx context.Context, params map[string]any, specs []plugin.ProductSpec) ([]plugin.SpecRule, []string, error) {
	c, err := p.api()
	if err != nil {
		return nil, nil, err
	}
	pid := strings.TrimSpace(anyToStr(params["upstream_product_id"]))
	if pid == "" {
		return nil, nil, fmt.Errorf("zjmf: 商品未配置上游商品 id")
	}
	mod := p.moduleFor(ctx, params, "")
	if !isVMModule(mod) {
		return nil, nil, nil
	}
	page, err := c.Call(ctx, http.MethodGet, "console/v1/product/"+pid+"/re"+mod+"/order_page", map[string]any{"is_downstream": 1})
	if err != nil {
		return nil, nil, err
	}
	if !page.OK() {
		return nil, nil, page.Error("zjmf: 读取上游下单页失败")
	}
	rules, warns := v10LimitRules(page.List("data", "limit_rule"), specs)
	return rules, warns, nil
}

// v10RuleKeys 上游规则里的配置项键 → 本地规格的基础 code（与 vmSpecs / lineSpecs 建规格时的取名一致）。
// 按线路拆开的带宽 / 附加IP（bw_l58、ip_num_l58）的 UpstreamKey 是基础 code，一并算作这一族。
var v10RuleKeys = map[string]struct{ code, name string }{
	"data_center": {"data_center_id", "区域"},
	"cpu":         {"cpu", "CPU"},
	"memory":      {"memory", "内存"},
	"image":       {"image_id", "操作系统"},
	"system_disk": {"system_disk_size", "系统盘"},
	"ipv4_num":    {"ip_num", "附加IP"},
	"bw":          {"bw", "带宽"},
	"flow":        {"flow", "流量"},
}

// v10LimitRules 把上游的 limit_rule 换成本地规则。条件里有本地对应不上的配置项 → 整条丢弃；
// 限制里对应不上的 → 只丢那一项。按线路拆成多项的带宽 / 附加IP：限制对每一项都加（同一时刻
// 只有选中线路那项在显示，其余项被隐藏、不受限制）；条件按每一项各展开一条规则。
func v10LimitRules(list []any, specs []plugin.ProductSpec) ([]plugin.SpecRule, []string) {
	family := func(key string) []string {
		k, ok := v10RuleKeys[key]
		if !ok {
			return nil
		}
		var out []string
		for _, sp := range specs {
			if sp.Code == k.code || sp.UpstreamKey == k.code {
				out = append(out, sp.Code)
			}
		}
		return out
	}
	keyName := func(key string) string {
		if k, ok := v10RuleKeys[key]; ok {
			return k.name
		}
		return key
	}
	var rules []plugin.SpecRule
	var warns []string
	for _, rAny := range list {
		r, _ := rAny.(map[string]any)
		if r == nil {
			continue
		}
		ref := "上游规则 #" + anyToStr(r["id"])
		cond, _ := r["rule"].(map[string]any)
		result, _ := r["result"].(map[string]any)

		// 条件：每个键一个子句；按线路拆开的键有几项就展开几份
		var condKeys []string
		for k := range cond {
			condKeys = append(condKeys, k)
		}
		sort.Strings(condKeys)
		whens := [][]specrule.Clause{{}}
		dropped := false
		for _, k := range condKeys {
			item, _ := cond[k].(map[string]any)
			codes := family(k)
			if item == nil || len(codes) == 0 {
				warns = append(warns, fmt.Sprintf("%s 的条件「%s」本地没有对应的规格，整条未同步", ref, keyName(k)))
				dropped = true
				break
			}
			var next [][]specrule.Clause
			for _, w := range whens {
				for _, code := range codes {
					cl := v10Clause(code, item)
					next = append(next, append(append([]specrule.Clause{}, w...), cl))
				}
			}
			whens = next
		}
		if dropped {
			continue
		}

		// 限制：每个键的多项保持「或」；每个本地规格各一组
		var resKeys []string
		for k := range result {
			resKeys = append(resKeys, k)
		}
		sort.Strings(resKeys)
		var then []specrule.Clause
		for _, k := range resKeys {
			items, _ := result[k].([]any)
			codes := family(k)
			if len(codes) == 0 {
				warns = append(warns, fmt.Sprintf("%s 对「%s」的限制本地没有对应的规格，未同步这一项", ref, keyName(k)))
				continue
			}
			for _, code := range codes {
				for _, itAny := range items {
					if item, ok := itAny.(map[string]any); ok {
						then = append(then, v10Clause(code, item))
					}
				}
			}
		}
		if len(then) == 0 {
			continue
		}
		for _, w := range whens {
			rules = append(rules, plugin.SpecRule{When: w, Then: then, Ref: anyToStr(r["id"])})
		}
	}
	return rules, warns
}

// v10Clause 上游一个条件 / 限制项 → 子句：value[] / id[] 按枚举，否则按 [min, max]。
func v10Clause(code string, item map[string]any) specrule.Clause {
	cl := specrule.Clause{Code: code, Op: specrule.OpIn}
	if strings.EqualFold(anyToStr(item["opt"]), "neq") {
		cl.Op = specrule.OpNotIn
	}
	for _, key := range []string{"value", "id"} {
		if vs, ok := item[key].([]any); ok && len(vs) > 0 {
			for _, v := range vs {
				if s := specrule.Str(v); s != "" {
					cl.Values = append(cl.Values, s)
				}
			}
			return cl
		}
	}
	// 上游 intval(min ?: 0)、intval(max ?: 99999999)：空串 / 0 的下限等于不限（取值都是非负数），
	// 空的上限就是不限
	if s := strings.TrimSpace(anyToStr(item["min"])); s != "" {
		if f := anyToFloat(item["min"]); f > 0 {
			cl.Min = &f
		}
	}
	if s := strings.TrimSpace(anyToStr(item["max"])); s != "" && s != "0" {
		f := anyToFloat(item["max"])
		cl.Max = &f
	}
	if cl.Min == nil && cl.Max == nil {
		zero := 0.0
		cl.Min = &zero // 「任意值」：上游这一项不限，子句恒满足
	}
	return cl
}
