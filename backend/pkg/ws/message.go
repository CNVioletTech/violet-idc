package ws

// Message WebSocket 消息
type Message struct {
	Event string `json:"event"`          // 事件类型
	Data  any    `json:"data,omitempty"` // 数据负载
}

// EventHandler 事件处理函数
type EventHandler func(client *Client, data []byte)

// 预定义事件类型
const (
	EventNotification = "notification"  // 站内通知
	EventOnlineStatus = "online_status" // 在线状态变更
	EventApproval     = "approval"      // 审批提醒
	EventSystem       = "system"        // 系统消息
)
