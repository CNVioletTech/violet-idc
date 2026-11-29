package plugin

import (
	"fmt"
	"strconv"

	"Printf/backend_template/pkg/specrule"
)

import "context"

// ProductSpec 上游商品的一项可选配置。
//
// 用来在本地商品上建规格模板：客户在购买页选，下单时按 spec_map 翻回上游的配置项键。
type ProductSpec struct {
	Code string `json:"code"` // 本地规格 code（购买页用它标识这项配置）
	// UpstreamKey 上游配置项键；留空表示与 Code 相同。
	// 支持 `a.b` 表示上游要的是嵌套结构（魔方云的系统盘就是 system_disk[size]）。
	UpstreamKey string              `json:"upstream_key"`
	Name        string              `json:"name"`    // 展示名
	Unit        string              `json:"unit"`    // 单位（核 / GB / Mbps…）
	Type        string              `json:"type"`    // select（有可选项）| number（数值范围）
	Options     []ProductSpecOption `json:"options"` // Type=select 时的可选项
	Default     string              `json:"default"` // 默认值（上游默认或第一项）
	Min         float64             `json:"min"`     // Type=number 时的下限
	Max         float64             `json:"max"`     // 上限
	Step        float64             `json:"step,omitempty"`
	// Segments 上游按区间分段配价时的各段边界（魔方云 step/total 型档位：1-10M 一个价、
	// 11-100M 另一个价）。按段采样才能把分段累加的价换算成本地阶梯；空表示整个
	// [Min, Max] 一段。只给算价用，购买页仍按 Min/Max/Step 输入。
	Segments []SpecSegment `json:"segments,omitempty"`
	// Input 购买页控件提示，只对 Type=number 有意义：slider = 滑块 + 数字框（老财务的数量型
	// 配置项，与上游下单页一致）；空 = 普通数字框。落库成 spec_templates.input_type。
	Input string `json:"input,omitempty"`
	// When 显示条件：其它规格取这些值时这一项才显示、才参与算价/下单。
	// 典型用法是魔方云"按线路给带宽档位"——峰值带宽和独享带宽的带宽范围、
	// 单价都不一样，各线路各出一项带宽，When{"line_id": 线路 id}。
	When map[string]string `json:"when,omitempty"`
}

// SpecSegment number 型规格的一段区间 [Min, Max]（闭区间，上游各段各自配价）。
type SpecSegment struct {
	Min  float64 `json:"min"`
	Max  float64 `json:"max"`
	Step float64 `json:"step,omitempty"`
}

// WhenMatches 当前已选值是否满足 When（When 为空恒为真）。
func (sp ProductSpec) WhenMatches(selected map[string]any) bool {
	for k, v := range sp.When {
		cur, ok := selected[k]
		if !ok {
			return false
		}
		if fmtAny(cur) != v {
			return false
		}
	}
	return true
}

// FmtAny 把规格值统一成字符串比较（WhenMatches 同款），给服务端条件裁决复用。
func FmtAny(v any) string { return fmtAny(v) }

func fmtAny(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		if t == float64(int64(t)) {
			return strconv.FormatInt(int64(t), 10)
		}
		return strconv.FormatFloat(t, 'f', -1, 64)
	case int:
		return strconv.Itoa(t)
	case int64:
		return strconv.FormatInt(t, 10)
	case nil:
		return ""
	}
	return fmt.Sprint(v)
}

// ProductSpecOption 一个可选值：Label 给人看，Value 是发给上游的值。
type ProductSpecOption struct {
	Label string `json:"label"`
	Value string `json:"value"`
}

// ProductSpecSource 可选能力：从上游商品读可选配置项。
//
// 转售类渠道（zjmf / mofang_finance）实现它，管理端「从上游同步规格」按这份结果
// 建本地规格模板与 spec_map，购买页才有配置可选——否则本地商品只有一个写死的配置。
type ProductSpecSource interface {
	ListProductSpecs(ctx context.Context, params map[string]any) ([]ProductSpec, error)
}

// SpecRule 规格组合规则（「当 CPU 为 4 核时内存只能选 4GB/8GB」），结构与语义见 pkg/specrule。
// 子句按本地规格 code + 值引用，不用选项 id。
type SpecRule = specrule.Rule

// SpecRuleSource 可选能力：读上游商品的规格组合规则（魔方云叫「高级规则」，下单页的 limit_rule）。
//
// specs 是本次同步建出的本地规格：上游规则引用的是上游的配置项键，要对着它换成本地 code
// （魔方云按线路拆出的 bw / bw_l58 都对应上游的 bw）。返回的提示列出上游规则里本地对应不上、
// 被丢弃的部分：条件对应不上整条丢弃（删掉条件会让规则变宽，误伤合法组合），
// 限制对应不上只丢那一项。
type SpecRuleSource interface {
	ListSpecRules(ctx context.Context, params map[string]any, specs []ProductSpec) ([]SpecRule, []string, error)
}
