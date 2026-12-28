package notify_service

// 事件目录：后台「邮件模板 / 短信模板 / 发送设置」页面据此分组展示，
// 也是系统内置模板的种子来源。事件键与各处 Dispatch 调用的 Notice.Event 逐字一致。
//
// 变量表是给运营看的（编辑模板时的可用变量提示），真正可用的键取决于调用方
// 传进 Notice.Vars 的内容；tenant_name / subject / content 三个由 Dispatch 自动补齐。

// VarDef 一个模板变量。
type VarDef struct {
	Name  string `json:"name"`
	Label string `json:"label"`
}

// EventDef 一个通知事件。
type EventDef struct {
	Key      string   `json:"key"`
	Label    string   `json:"label"`
	Category string   `json:"category"`
	Vars     []VarDef `json:"vars"`
	// Ops 运营侧事件（发给管理员而不是客户），短信不适用
	Ops bool `json:"ops,omitempty"`
	// SMSOff 短信默认不发：发送设置里没配过这一行时按关闭处理，站长在发送设置里打开后照发
	SMSOff bool `json:"sms_off,omitempty"`
}

// CategoryDef 事件分类。
type CategoryDef struct {
	Key   string `json:"key"`
	Label string `json:"label"`
}

// 事件键常量（新增触发点用；历史事件的字面量散落在各调用方，这里只列新加的）
const (
	EventOrderCreated     = "order.created"
	EventOrderPaid        = "order.paid"
	EventServiceActivated = "service.activated"
	EventServiceRenewed   = "service.renewed"
	EventServiceUpgraded  = "service.upgraded"
	EventTicketReplied    = "ticket.replied"
	EventRealNameApproved = "realname.approved"
	EventRealNameRejected = "realname.rejected"
	// EventRealNameStatusSet 管理员在后台手工设置了客户的实名状态（2.6.0.0）。只告诉客户状态变成了什么，
	// 不带管理员填的原因（那是写进变更记录和操作日志的内部备注，见 tenant_service.SetRealNameStatus）。
	EventRealNameStatusSet = "realname.status_set"
	// EventVerifyCode 邮件/短信验证码（登录、注册、绑定、重置 / 设置密码）。收件人多半还不是租户，TenantID 为 0；
	// {tenant_name} 在这里是账号昵称（还没有账号的注册场景为「用户」），见 verify_code_service.Send。
	EventVerifyCode = "account.verify_code"
	// EventNotifyTest 后台「通知测试」按钮发的事件。登记成 Ops 事件是为了让钉钉/企微/Webhook
	// 也能收到测试消息：运营渠道只推白名单事件（opsWantsEvent），不登记的话测试永远到不了群里，
	// 也不会留日志，管理员分不清是"没配好"还是"没发"。
	EventNotifyTest = "notify.test"
	// EventSiteLead 官网「关于我们」页收到一条新留言（2.5.0.0）。运营侧事件：发到客服邮箱和钉钉 / 企微 / Webhook。
	EventSiteLead = "site.lead"
	// EventServiceAutoRenewFailed 自动续费扣款失败（余额不够，#116）。与 mq.SubjectServiceAutoRenewFailed 同值。
	// 默认只发站内信和邮件，短信默认关（SMSOff）。
	EventServiceAutoRenewFailed = "service.auto_renew_failed"
	// EventPayDuplicate 收款要管理员核对（2.6.3.1）：收到的钱没算进订单（重复收款、订单已取消、金额对不上……，
	// 钱记成收到、可以退款），网关说已付这边没入账，或关单前查不了网关、放行关掉了。运营侧事件：发到客服邮箱和
	// 钉钉 / 企微 / Webhook，通知记录里留底。由 NotifyOps 发，见 order_service.AfterGatewayMoney / noticeUnprobeable、
	// payment_service.reportUnsettledPaid。
	EventPayDuplicate = "pay.duplicate"
	// 下面三个是上游的事要站长处理（#124 exec-17、exec-19），运营侧事件，由 NotifyOps 发，
	// 同一台机器处理好之前只提醒一次，见 service_instance_service/upstream_notice.go。
	// EventUpstreamExpiresFirst 上游机器 7 天内到期或已经到期、本地还没到期。
	EventUpstreamExpiresFirst = "upstream.expires_first"
	// EventUpstreamTermFailed 新购一次买了几期，上游没能续够，自动重试用尽。
	EventUpstreamTermFailed = "upstream.term_failed"
	// EventUpstreamTransferFailed 实例过户以后，上游的归属没改成，不再自动重试。
	EventUpstreamTransferFailed = "upstream.transfer_failed"
)

// 自动补齐的变量
var commonVars = []VarDef{
	{Name: "tenant_name", Label: "客户名称"},
	{Name: "subject", Label: "默认标题"},
	{Name: "content", Label: "默认正文"},
}

var categories = []CategoryDef{
	{Key: "product", Label: "产品服务"},
	{Key: "invoice", Label: "订单账单"},
	{Key: "ticket", Label: "工单"},
	{Key: "account", Label: "账户"},
	{Key: "notice", Label: "通知公告"},
	{Key: "admin", Label: "运营提醒"},
}

var events = []EventDef{
	// ---- 产品服务 ----
	{Key: EventServiceActivated, Label: "产品开通成功", Category: "product", Vars: []VarDef{
		{Name: "name", Label: "实例名称"}, {Name: "identifier", Label: "实例标识"},
		{Name: "expires_at", Label: "到期时间"}, {Name: "order_no", Label: "订单号"}}},
	{Key: EventServiceRenewed, Label: "产品续费成功", Category: "product", Vars: []VarDef{
		{Name: "name", Label: "实例名称"}, {Name: "expires_at", Label: "新到期时间"}, {Name: "order_no", Label: "订单号"}}},
	{Key: EventServiceUpgraded, Label: "产品变配完成", Category: "product", Vars: []VarDef{
		{Name: "name", Label: "实例名称"}, {Name: "change_type", Label: "变配类型"}, {Name: "order_no", Label: "订单号"}}},
	{Key: "service.expiring", Label: "产品即将到期", Category: "product", Vars: []VarDef{
		{Name: "name", Label: "实例名称"}, {Name: "days", Label: "剩余天数"},
		{Name: "renew_notice", Label: "线路停止续费的说明（只有所在线路关了续费才有内容；模板里没写它时自动接在正文末尾）"}}},
	{Key: EventServiceAutoRenewFailed, Label: "自动续费扣款失败", Category: "product", SMSOff: true, Vars: []VarDef{
		{Name: "name", Label: "实例名称"}, {Name: "expires_at", Label: "到期时间"},
		{Name: "renew_price", Label: "续费价"}, {Name: "balance", Label: "当前余额"}}},
	{Key: "service.suspended", Label: "产品欠费暂停", Category: "product", Vars: []VarDef{
		{Name: "instance_id", Label: "实例ID"}}},
	{Key: "service.traffic_over", Label: "流量超出配额", Category: "product", Vars: []VarDef{
		{Name: "name", Label: "实例名称"}, {Name: "used", Label: "已用流量(GB)"},
		{Name: "quota", Label: "配额(GB)"}, {Name: "action", Label: "已执行动作"}}},
	// ---- 订单账单 ----
	{Key: EventOrderCreated, Label: "新订单已创建", Category: "invoice", Vars: []VarDef{
		{Name: "order_no", Label: "订单号"}, {Name: "amount", Label: "应付金额"}, {Name: "expires_at", Label: "付款截止时间"}}},
	{Key: EventOrderPaid, Label: "订单支付成功", Category: "invoice", Vars: []VarDef{
		{Name: "order_no", Label: "订单号"}, {Name: "amount", Label: "支付金额"}, {Name: "pay_method", Label: "支付方式"}}},
	{Key: "invoice.generated", Label: "新账单生成", Category: "invoice", Vars: []VarDef{
		{Name: "invoice_no", Label: "账单号"}, {Name: "amount", Label: "应付金额"}}},
	{Key: "invoice.overdue", Label: "账单逾期", Category: "invoice", Vars: []VarDef{
		{Name: "invoice_no", Label: "账单号"}}},
	// ---- 工单 ----
	{Key: EventTicketReplied, Label: "工单已回复", Category: "ticket", Vars: []VarDef{
		{Name: "ticket_no", Label: "工单号"}, {Name: "title", Label: "工单标题"}, {Name: "replier", Label: "回复人"}}},
	// ---- 账户 ----
	{Key: "account.low_balance", Label: "余额不足", Category: "account", Vars: []VarDef{
		{Name: "balance", Label: "当前余额"}}},
	{Key: EventVerifyCode, Label: "验证码", Category: "account", Vars: []VarDef{
		{Name: "code", Label: "验证码"}, {Name: "ttl_minutes", Label: "有效分钟数"}, {Name: "purpose", Label: "用途（登录/注册/绑定/重置密码/设置密码/联系方式）"}}},
	{Key: EventRealNameApproved, Label: "实名认证通过", Category: "account"},
	{Key: EventRealNameRejected, Label: "实名认证驳回", Category: "account", Vars: []VarDef{
		{Name: "reason", Label: "驳回原因"}}},
	{Key: EventRealNameStatusSet, Label: "实名状态变更（后台设置）", Category: "account", Vars: []VarDef{
		{Name: "status", Label: "新的实名状态（已实名 / 未实名）"}}},
	// ---- 通知公告 ----
	{Key: "status.incident", Label: "服务状态事件", Category: "notice", Vars: []VarDef{
		{Name: "title", Label: "事件标题"}, {Name: "detail", Label: "事件说明"}}},
	{Key: "insight.idle", Label: "优化建议-闲置", Category: "notice", Vars: []VarDef{
		{Name: "title", Label: "建议标题"}, {Name: "detail", Label: "建议详情"}}},
	{Key: "insight.downsize", Label: "优化建议-降配", Category: "notice", Vars: []VarDef{
		{Name: "title", Label: "建议标题"}, {Name: "detail", Label: "建议详情"}}},
	{Key: "insight.upsize", Label: "优化建议-升配", Category: "notice", Vars: []VarDef{
		{Name: "title", Label: "建议标题"}, {Name: "detail", Label: "建议详情"}}},
	{Key: "insight.traffic", Label: "优化建议-流量", Category: "notice", Vars: []VarDef{
		{Name: "title", Label: "建议标题"}, {Name: "detail", Label: "建议详情"}}},
	// ---- 运营提醒（发给管理员） ----
	{Key: "health.high_risk", Label: "客户流失预警", Category: "admin", Ops: true, Vars: []VarDef{
		{Name: "count", Label: "高风险客户数"}, {Name: "detail", Label: "客户清单"}}},
	{Key: EventNotifyTest, Label: "通知渠道测试", Category: "admin", Ops: true},
	{Key: EventSiteLead, Label: "官网新留言", Category: "admin", Ops: true, Vars: []VarDef{
		{Name: "lead_name", Label: "称呼"}, {Name: "lead_contact", Label: "联系方式"}, {Name: "lead_message", Label: "需求描述"}}},
	{Key: EventPayDuplicate, Label: "重复收款 / 收款待核对", Category: "admin", Ops: true, Vars: []VarDef{
		{Name: "order_no", Label: "订单号"}, {Name: "payment_no", Label: "这笔收款的支付单号"},
		{Name: "other_payment_no", Label: "已付清订单的支付单号（没有则为空）"}, {Name: "amount", Label: "收款金额"},
		{Name: "pay_method", Label: "支付渠道"}, {Name: "detail", Label: "情况说明和处理建议"}}},
	{Key: EventUpstreamExpiresFirst, Label: "上游先到期", Category: "admin", Ops: true, Vars: []VarDef{
		{Name: "count", Label: "机器台数"}, {Name: "detail", Label: "机器清单"}}},
	{Key: EventUpstreamTermFailed, Label: "上游期数没补够", Category: "admin", Ops: true, Vars: []VarDef{
		{Name: "count", Label: "机器台数"}, {Name: "detail", Label: "机器清单"}}},
	{Key: EventUpstreamTransferFailed, Label: "过户后上游归属没改成", Category: "admin", Ops: true, Vars: []VarDef{
		{Name: "count", Label: "机器台数"}, {Name: "detail", Label: "机器清单"}}},
}

// Catalog 返回事件目录（含自动变量）。
func Catalog() (cats []CategoryDef, evs []EventDef) {
	cats = append(cats, categories...)
	for _, e := range events {
		e.Vars = append(append([]VarDef{}, e.Vars...), commonVars...)
		evs = append(evs, e)
	}
	return
}

// eventDef 查事件定义；未登记返回 nil（仍可发送，只是后台没法配模板）。
func eventDef(key string) *EventDef {
	for i := range events {
		if events[i].Key == key {
			return &events[i]
		}
	}
	return nil
}

// IsKnownEvent 事件是否在目录里。
func IsKnownEvent(key string) bool { return eventDef(key) != nil }

// DefaultEnabled 发送设置里没配过这一行（event + channel）时是否发送。缺省都发，
// 标了 SMSOff 的事件短信缺省不发。后台「发送设置」列表的缺省值用的也是它。
func DefaultEnabled(event, channel string) bool {
	if channel == ChannelSMS {
		if d := eventDef(event); d != nil && d.SMSOff {
			return false
		}
	}
	return true
}

// SampleVars 给模板测试发送用的示例变量。
func SampleVars(event string) map[string]string {
	v := map[string]string{
		"tenant_name": "示例客户", "subject": "示例标题", "content": "这是一条测试通知的默认正文。",
		"name": "示例云服务器-01", "identifier": "vm-demo01", "expires_at": "2026-12-31 23:59:59",
		"order_no": "SO20260901000001", "amount": "199.00", "pay_method": "支付宝",
		"days": "3", "instance_id": "1001", "used": "1024.5", "quota": "1000", "action": "已发送提醒", "renew_price": "48.00",
		"invoice_no": "INV20260901000001", "ticket_no": "TK20260901000001",
		"title": "示例标题", "replier": "客服小云", "balance": "12.50", "reason": "证件照片不清晰，请重新上传",
		"detail": "示例详情内容", "change_type": "升配", "count": "3",
		"code": "483920", "ttl_minutes": "10", "purpose": "登录", "status": "已实名",
		"payment_no": "PAY1766300000000000002", "other_payment_no": "PAY1766300000000000001",
		"lead_name": "张先生", "lead_contact": "sales@example.com", "lead_message": "需要 10 台香港云服务器，带宽 50M 以上",
		"renew_notice": "注意：该服务所在的线路「香港 CN2」已停止续费，到期后无法续费（自动续费也不会扣款），请提前备份数据。如需继续使用，请联系客服。",
	}
	if d := eventDef(event); d != nil {
		v["subject"] = d.Label
	}
	return v
}
