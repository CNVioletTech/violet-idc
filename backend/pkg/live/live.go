// Package live "数据变了"事件：让打开着的页面不用手动刷新。
//
// 只发一个极简的信号（哪个模块、哪个租户、哪条记录），不带数据本身——
// 页面收到后自己重新拉一遍列表/详情。这样：
//   - 后端不用为每个页面维护一套推送格式，加页面只改前端；
//   - 权限仍由原来的查询接口把关，推送里没有任何业务字段可泄露；
//   - 推送丢了也没关系，前端有 60 秒兜底轮询。
//
// 管理端广播（所有在线管理员都可能盯着这页），租户端只发给该租户的连接。
// 发送点（Notify 调用）放在写库的地方：订单事件、工单增改、实例状态、余额变动、站内信。
//
// 这个包不 import pkg/ws：ws 依赖 biz/middleware，而 Notify 的调用方在 repo 层，
// 直接引用会形成环。由 internal/app 在启动时把真正的发送函数塞进 Send。
package live

import "time"

// 模块名：前端按这些名字订阅。加模块两边一起改。
const (
	ModuleOrders        = "orders"
	ModuleTickets       = "tickets"
	ModuleInstances     = "instances"
	ModuleBalance       = "balance"
	ModuleNotifications = "notifications"
)

// EventName WebSocket 消息的 event 字段。
const EventName = "live"

// Event 推送负载。
type Event struct {
	Module   string `json:"module"`
	TenantID int64  `json:"tenant_id,omitempty"`
	ID       int64  `json:"id,omitempty"`
	At       int64  `json:"at"`
}

// Send 实际的发送函数，由 internal/app 注入：管理端广播，tenantID 非 0 时再发给该租户。
// 为 nil（微服务模式、测试）时 Notify 是空操作。
var Send func(ev Event)

// Notify 发一条"module 下 id 这条记录变了"。tenantID 为 0 时只通知管理端。
//
// 永远不阻塞、不报错：这是锦上添花的信号，写库的主流程不能被它拖住。
func Notify(module string, tenantID, id int64) {
	if Send == nil {
		return
	}
	Send(Event{Module: module, TenantID: tenantID, ID: id, At: time.Now().Unix()})
}
