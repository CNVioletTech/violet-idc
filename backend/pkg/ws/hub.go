package ws

import (
	"sync"
)

// Hub 管理所有 WebSocket 连接
type Hub struct {
	// 按用户ID索引的连接 (一个用户可能有多个连接/设备)
	clients map[int64]map[*Client]bool
	// 按分组（租户）索引的连接，见 Client.Group
	groups     map[int64]map[*Client]bool
	mu         sync.RWMutex
	register   chan *Client
	unregister chan *Client
	broadcast  chan *Message
	// done 关停信号。Run 是个无限 for-select，没有它就没有任何办法让它退出——
	// 进程优雅关停时这个 goroutine 会一直挂着，测试里每建一个 Hub 也漏一个。
	done     chan struct{}
	stopOnce sync.Once
}

// NewHub 创建新的连接池
func NewHub() *Hub {
	return &Hub{
		clients:    make(map[int64]map[*Client]bool),
		groups:     make(map[int64]map[*Client]bool),
		register:   make(chan *Client),
		unregister: make(chan *Client),
		broadcast:  make(chan *Message, 256),
		done:       make(chan struct{}),
	}
}

// Stop 停止事件循环。可重复调用。
//
// 只停循环，不去 close 各连接的 send：那些 channel 的所有权在 Run 的
// unregister 分支上，关停后再从外面 close 会和收尾中的 WritePump 撞车。
// 连接会随 HTTP 服务器关闭而断开，各自的 ReadPump/WritePump 自然退出。
func (h *Hub) Stop() {
	h.stopOnce.Do(func() { close(h.done) })
}

// Run 启动 Hub 事件循环（应在 goroutine 中运行）
func (h *Hub) Run() {
	for {
		select {
		case <-h.done:
			return

		case client := <-h.register:
			h.mu.Lock()
			if h.clients[client.UserID] == nil {
				h.clients[client.UserID] = make(map[*Client]bool)
			}
			h.clients[client.UserID][client] = true
			if client.Group != 0 {
				if h.groups[client.Group] == nil {
					h.groups[client.Group] = make(map[*Client]bool)
				}
				h.groups[client.Group][client] = true
			}
			h.mu.Unlock()

		case client := <-h.unregister:
			h.mu.Lock()
			// close(client.send) 必须留在 ok 分支内：同一个 client 被
			// Unregister 两次（ReadPump 与 WritePump 各自 defer 一把）时，
			// 第二次已经不在 map 里，无条件 close 会 "close of closed channel" panic，
			// 直接把整个 Hub 事件循环打死 —— 全站 WebSocket 一起掉线。
			if conns, ok := h.clients[client.UserID]; ok {
				if _, exists := conns[client]; exists {
					delete(conns, client)
					close(client.send)
				}
				if len(conns) == 0 {
					delete(h.clients, client.UserID)
				}
			}
			if client.Group != 0 {
				if g, ok := h.groups[client.Group]; ok {
					delete(g, client)
					if len(g) == 0 {
						delete(h.groups, client.Group)
					}
				}
			}
			h.mu.Unlock()

		case msg := <-h.broadcast:
			h.mu.RLock()
			for _, conns := range h.clients {
				for client := range conns {
					select {
					case client.send <- msg:
					default:
						// 缓冲满，跳过
					}
				}
			}
			h.mu.RUnlock()
		}
	}
}

// SendToUser 向指定用户的所有连接发送消息
func (h *Hub) SendToUser(userID int64, msg *Message) {
	h.mu.RLock()
	defer h.mu.RUnlock()
	if conns, ok := h.clients[userID]; ok {
		for client := range conns {
			select {
			case client.send <- msg:
			default:
			}
		}
	}
}

// SendToGroup 发给某个分组（租户）下的全部连接。
func (h *Hub) SendToGroup(group int64, msg *Message) {
	if group == 0 {
		return
	}
	h.mu.RLock()
	defer h.mu.RUnlock()
	for client := range h.groups[group] {
		select {
		case client.send <- msg:
		default:
		}
	}
}

// Broadcast 广播消息给所有连接。
//
// Hub 已停止时丢弃消息而不是阻塞：register/unregister 是无缓冲通道，
// broadcast 的缓冲也只有 256，Run 一退出就再没人读了——
// 此时任何一次发送都会**永久阻塞调用方**。而调用方是 HTTP handler、
// 定时任务、事件消费者：关停期间随便来一个请求就挂死一个 goroutine，
// 进程等到超时被强杀，正在收尾的事务全部回滚。
func (h *Hub) Broadcast(msg *Message) {
	select {
	case <-h.done:
	case h.broadcast <- msg:
	}
}

// OnlineCount 在线用户数
func (h *Hub) OnlineCount() int {
	h.mu.RLock()
	defer h.mu.RUnlock()
	return len(h.clients)
}

// IsOnline 检查用户是否在线
func (h *Hub) IsOnline(userID int64) bool {
	h.mu.RLock()
	defer h.mu.RUnlock()
	conns, ok := h.clients[userID]
	return ok && len(conns) > 0
}

// Register 注册客户端。Hub 已停止时直接返回，理由同 Broadcast。
func (h *Hub) Register(client *Client) {
	select {
	case <-h.done:
	case h.register <- client:
	}
}

// Unregister 注销客户端。
//
// 这条尤其要紧：ReadPump 与 WritePump 都在 defer 里调它，Hub 停掉之后
// 每断开一个连接就卡死两个 goroutine，而关停时**所有**连接都会断开——
// 等于把当时的全部在线连接数乘以二的 goroutine 全部泄漏在退出路径上。
func (h *Hub) Unregister(client *Client) {
	select {
	case <-h.done:
	case h.unregister <- client:
	}
}
