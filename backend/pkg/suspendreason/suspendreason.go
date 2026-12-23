// Package suspendreason 实例的「暂停原因」——给客户和代理商看的那一份。
//
// 存在 service_instances.extra.suspension（jsonb），**不加列**：旧版本对 service_instances 是 RETURNING * + 按列名严格扫描，
// 加列会让回滚后的旧版本建实例直接报错（见 CLAUDE.md）。放 extra 而不是另建表，是因为每条暂停 / 解除暂停的路径都是
// 一句 UPDATE（欠费暂停、结清恢复还是批量的 UPDATE … RETURNING），原因能和 status 在同一句里一起写、一起清，
// 不会出现「状态改了、原因没跟上」；读的时候也不用再联一张表。旧版本不认识这个键，回滚后原样留着、不影响任何逻辑。
//
// 值的形状：{"code": 原因分类, "text": 自定义说明（可选）, "at": RFC 3339}。
//   - code 见下面的 Code* 常量；客户看到的文案由 code 决定（标准文案在这里，改措辞不用动库），
//     text 只在管理员填了「给客户看的说明」、或下游对接系统带了原因时才有，有它就用它。
//   - 管理员内部备注（service_instances.admin_notes）从来不写进这里。
//
// 接口出口（ServiceInstanceInfo.suspend_reason）只在 status = 2（已暂停）时给值，见 Text；
// 解除暂停（以及暂停中的实例过期）时把这个键删掉。
package suspendreason

import (
	"strings"
	"time"

	"github.com/bytedance/sonic"
)

// ExtraKey service_instances.extra 里的键。
const ExtraKey = "suspension"

// 原因分类（extra.suspension.code）。
const (
	CodeAdmin      = "admin"        // 管理员手动暂停（后台暂停按钮、通用编辑把状态改成已暂停）
	CodeOverdue    = "overdue"      // 账单逾期过了宽限期，计费引擎自动暂停
	CodeTraffic    = "traffic_over" // 本月流量超出配额（商品设置的超额动作是暂停）
	CodeDownstream = "downstream"   // 下游对接系统（魔方兼容接口）请求暂停
	CodeMigrated   = "migrated"     // 从老系统迁移过来时就是暂停状态
)

// 标准文案（客户控制台、开放接口原样显示）。
const (
	TextAdmin      = "管理员已暂停这台实例，请联系客服"
	TextOverdue    = "账单逾期未付，实例已暂停。付清欠费账单后会自动恢复"
	TextTraffic    = "本月流量已超出配额，实例已暂停，下月初自动恢复"
	TextDownstream = "你的对接系统请求暂停了这台实例"
	TextMigrated   = "实例迁移过来时就是暂停状态，请联系客服"
	// TextUnknown 已暂停、但没有记原因（本功能上线前就暂停的实例，或回滚到旧版本期间暂停的）
	TextUnknown = "实例已暂停，请联系客服了解原因"
)

// MaxTextLen 自定义说明最多多少个字（管理员填的、下游带来的都按这个截）。
const MaxTextLen = 200

var standard = map[string]string{
	CodeAdmin: TextAdmin, CodeOverdue: TextOverdue, CodeTraffic: TextTraffic,
	CodeDownstream: TextDownstream, CodeMigrated: TextMigrated,
}

// Value 写进 extra.suspension 的值。text 去首尾空白、超长截断，空串就不写这一项（用标准文案）。
func Value(code, text string) map[string]any {
	v := map[string]any{"code": code, "at": time.Now().Format(time.RFC3339)}
	if t := Clip(text); t != "" {
		v["text"] = t
	}
	return v
}

// JSON 同 Value，序列化好给 SQL 的 $n::jsonb 用。
func JSON(code, text string) string {
	b, _ := sonic.Marshal(Value(code, text))
	return string(b)
}

// Clip 去首尾空白，超过 MaxTextLen 个字的截断。
func Clip(s string) string {
	s = strings.TrimSpace(s)
	if r := []rune(s); len(r) > MaxTextLen {
		s = string(r[:MaxTextLen])
	}
	return s
}

// Text 客户看到的暂停原因。status 不是 2（已暂停）一律空串。
//
// 有 extra.suspension 的：自定义说明优先，没有就按 code 给标准文案。
// 没有的（本功能上线前就暂停的老实例，或回滚到旧版本期间暂停的）按现有标记推断：
// billing_status 是 overdue / grace_period 的是欠费暂停；extra.traffic_over_action_done = suspend 的是流量超额；
// 都不是的给 TextUnknown。不会去读管理员备注。
func Text(status int16, billingStatus string, extra any) string {
	if status != 2 {
		return ""
	}
	m, _ := extra.(map[string]any)
	if s, ok := m[ExtraKey].(map[string]any); ok {
		if t, _ := s["text"].(string); strings.TrimSpace(t) != "" {
			return strings.TrimSpace(t)
		}
		if c, _ := s["code"].(string); standard[c] != "" {
			return standard[c]
		}
	}
	if t := standard[InferCode(billingStatus, extra)]; t != "" {
		return t
	}
	return TextUnknown
}

// Code extra.suspension.code；没有暂停标记是空串。
func Code(extra any) string {
	m, _ := extra.(map[string]any)
	s, _ := m[ExtraKey].(map[string]any)
	c, _ := s["code"].(string)
	return c
}

// InferCode 没记 extra.suspension 的暂停实例（本功能上线前就暂停的）按现有标记推断原因分类：
// billing_status 是 overdue / grace_period 的是欠费，extra.traffic_over_action_done = suspend 的是流量超额，推断不出返回空串。
func InferCode(billingStatus string, extra any) string {
	m, _ := extra.(map[string]any)
	switch {
	case billingStatus == "overdue" || billingStatus == "grace_period":
		return CodeOverdue
	case m["traffic_over_action_done"] == "suspend":
		return CodeTraffic
	}
	return ""
}
