package plugin

import "context"

// PlanChanger 变配时还需要**商品开通参数**的插件实现它。
//
// ChangePlan 只拿得到实例引用与新规格，而转售类插件（zjmf / mofang_finance）要把规格
// 翻成上游的配置项，需要商品上配的 spec_map、上游商品 id、上游模块等参数。派发时若插件
// 实现了本接口就调它，否则退回 Provisioner.ChangePlan（与 Renewer 同一套可选接口做法）。
type PlanChanger interface {
	ChangePlanWithParams(ctx context.Context, ref ResourceRef, newSpecs map[string]any, params map[string]any) error
}
