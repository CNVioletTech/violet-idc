package plugin

import "context"

// Renewer 是 provisioner 的可选能力：把本地续费同步到远端。
//
// 自建虚拟化（PVE / 魔方云）不需要它——机器是我们自己的，到期与否只看本地
// 计费状态机。它只对「转售上游」有意义：上游按自己的到期时间管机器，客户在
// 我们这续了费，上游那一份不续，到期照样被上游停机。
//
// billingCycle 是本地周期名（monthly / quarterly / annually …），periods 是
// 续了几个周期；插件自己换算成上游认识的周期。失败只记日志不回滚本地续费，
// 与其他生命周期动词一致（本地计费优先，远端不一致靠对账/人工兜底）。
type Renewer interface {
	Renew(ctx context.Context, ref ResourceRef, billingCycle string, periods int) error
}

// RenewerWithParams 续费时还需要**商品开通参数**的插件实现它（与 PlanChanger 同一套做法）。
//
// Renewer 只拿得到本地周期名，而转售类插件要把它翻成上游周期：跟随上游导入的商品在
// 计价方案上记了上游周期 id，商品参数里可能配了固定续费周期名——这些都在 params 里
// （即 provisionRequestOf(si).Extra，另附 upstream_cycle_id / upstream_cycle_name）。
// 派发时若插件实现了本接口就调它，否则退回 Renewer.Renew。
type RenewerWithParams interface {
	RenewWithParams(ctx context.Context, ref ResourceRef, billingCycle string, periods int, params map[string]any) error
}
