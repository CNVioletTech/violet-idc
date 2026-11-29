package ws

import (
	"runtime/debug"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/hertz-contrib/websocket"
)

const (
	writeWait      = 10 * time.Second
	pongWait       = 60 * time.Second
	pingPeriod     = (pongWait * 9) / 10
	maxMessageSize = 4096
)

// Client 单个 WebSocket 连接
type Client struct {
	Hub    *Hub
	Conn   *websocket.Conn
	UserID int64
	// Group 分组标识（租户端连接 = 租户 ID）。同一租户下多个用户都要收到
	// "本租户的订单变了"这类消息，按用户逐个找太麻烦，按组投递。0 = 无分组。
	Group int64
	send  chan *Message
	// closed 在 ReadPump 退出时关闭：WritePump 看到它就停，不再碰 Conn。
	// writeDone 在 WritePump 退出时关闭：Upgrade 的回调要等它，见 Run。
	closed    chan struct{}
	writeDone chan struct{}
	closeOnce sync.Once
}

// NewClient 创建新客户端
func NewClient(hub *Hub, conn *websocket.Conn, userID int64) *Client {
	return &Client{
		Hub:       hub,
		Conn:      conn,
		UserID:    userID,
		send:      make(chan *Message, 64),
		closed:    make(chan struct{}),
		writeDone: make(chan struct{}),
	}
}

// Run 跑完一条连接的整个生命周期，在 Upgrade 的回调里调用。
//
// 为什么要等 WritePump 退出再返回：hertz 的 Hijack 回调一返回，底层 netConn
// 就还给了框架（netpoll 会复用/释放它）。此前 ReadPump 一退出回调就返回了，
// WritePump 还在后台按 ticker 发 ping —— 往一条已经被框架收走的连接上写，
// 在 hertz 的 hijackConn 里直接空指针 panic，整个进程退出，nginx 报 502，
// 直到宝塔/守护进程把它拉起来（内测用户遇到的"上一秒正常下一秒 502"）。
func (c *Client) Run(handler EventHandler) {
	go c.WritePump()
	c.ReadPump(handler)
	// 一定要等到写协程真的退出：它每次写都带 writeWait 的 deadline，最多晚 writeWait 就会回来。
	// 提前返回的话框架会把 hijackConn 放回池子给下一个连接复用，旧写协程醒来再 Close/ping
	// 就落到别人的 socket 上（串线）。
	<-c.writeDone
}

// markClosed 通知写协程收工（幂等）。
func (c *Client) markClosed() {
	c.closeOnce.Do(func() { close(c.closed) })
}

// ReadPump 从 WebSocket 读取消息
func (c *Client) ReadPump(handler EventHandler) {
	defer func() {
		// 业务 handler 里的 panic 不能带走整个进程：一条连接出事只断这一条
		if r := recover(); r != nil {
			hlog.Errorf("[WS] ReadPump panic (user=%d): %v\n%s", c.UserID, r, debug.Stack())
		}
		c.markClosed()
		c.Hub.Unregister(c)
		c.Conn.Close()
	}()

	c.Conn.SetReadLimit(maxMessageSize)
	c.Conn.SetReadDeadline(time.Now().Add(pongWait))
	c.Conn.SetPongHandler(func(string) error {
		c.Conn.SetReadDeadline(time.Now().Add(pongWait))
		return nil
	})

	for {
		_, data, err := c.Conn.ReadMessage()
		if err != nil {
			break
		}
		if handler != nil {
			handler(c, data)
		}
	}
}

// WritePump 向 WebSocket 写入消息
func (c *Client) WritePump() {
	ticker := time.NewTicker(pingPeriod)
	// writeDone 单独注册、最后执行：下面那个 defer 里 recover 之后的 Stop/Close 若再 panic，
	// recover 已经返回拦不住，但 Run 等的这个信号仍然会关，连接生命周期不会永久挂住。
	defer close(c.writeDone)
	defer func() {
		// 连接底层已被框架回收时 WriteMessage 会 panic（见 Run 的说明），
		// 这里兜住：宁可丢一条 ping，也不能让进程退出
		if r := recover(); r != nil {
			hlog.Errorf("[WS] WritePump panic (user=%d): %v", c.UserID, r)
		}
		ticker.Stop()
		c.Conn.Close()
	}()

	for {
		select {
		case <-c.closed:
			return
		case msg, ok := <-c.send:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if !ok {
				c.Conn.WriteMessage(websocket.CloseMessage, nil)
				return
			}
			if err := c.Conn.WriteJSON(msg); err != nil {
				return
			}
		case <-ticker.C:
			c.Conn.SetWriteDeadline(time.Now().Add(writeWait))
			if err := c.Conn.WriteMessage(websocket.PingMessage, nil); err != nil {
				return
			}
		}
	}
}
