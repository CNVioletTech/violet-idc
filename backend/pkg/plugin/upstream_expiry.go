package plugin

import "time"

// UpstreamExpiry 转售类插件（魔方 V10、老魔方财务、Smart 对接 Smart）读到的上游那台机器的到期时间。
//
// 平台把它记进 service_instance_upstream_expiry（1:1 实例），后台实例列表显示「上游到期」、
// 本地到期比上游晚的标红（客户以为没到期，上游可能先停机）。插件在已经拿到上游主机详情的地方
// 顺手填（Describe / ProvisionProgress / QueryStatus / Provision），续费同步的 RenewOutcome 由平台自己记。
//
// 填的规则（和 RenewerUntil 读到期日同一套解析）：
//   - 读到了到期时间：At 是那个时刻，NoExpiry=false；
//   - 上游明确说不按到期管（due_time=0、nextduedate 为 0 / 空、expire_at 为空）：NoExpiry=true，At 为零值；
//   - 字段缺失、格式认不出、上游时区配置认不出：不填（nil），平台保留上一次读到的值，不当成「不限期」。
type UpstreamExpiry struct {
	At       time.Time
	NoExpiry bool
}

// NewUpstreamExpiry 由解析出来的到期时间构造：零值表示上游不按到期管。
func NewUpstreamExpiry(due time.Time) *UpstreamExpiry {
	if due.IsZero() {
		return &UpstreamExpiry{NoExpiry: true}
	}
	return &UpstreamExpiry{At: due}
}
