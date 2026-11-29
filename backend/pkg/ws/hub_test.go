package ws

import (
	"testing"
	"time"
)

func recv(t *testing.T, c *Client) *Message {
	t.Helper()
	select {
	case m := <-c.send:
		return m
	case <-time.After(time.Second):
		return nil
	}
}

func TestSendToGroup(t *testing.T) {
	h := NewHub()
	go h.Run()
	defer h.Stop()

	a := NewClient(h, nil, 1)
	a.Group = 100
	b := NewClient(h, nil, 2)
	b.Group = 100
	c := NewClient(h, nil, 3)
	c.Group = 200
	d := NewClient(h, nil, 4) // 无分组
	for _, cl := range []*Client{a, b, c, d} {
		h.Register(cl)
	}
	time.Sleep(50 * time.Millisecond) // register 走事件循环

	h.SendToGroup(100, &Message{Event: "live"})
	if recv(t, a) == nil || recv(t, b) == nil {
		t.Fatal("同组的两个连接都应收到")
	}
	if recv(t, c) != nil || recv(t, d) != nil {
		t.Fatal("别的组 / 无分组不应收到")
	}
	h.SendToGroup(0, &Message{Event: "live"})
	if recv(t, a) != nil {
		t.Fatal("group=0 不应投递")
	}

	// 注销后从组里移除
	h.Unregister(a)
	time.Sleep(50 * time.Millisecond)
	h.SendToGroup(100, &Message{Event: "live"})
	if recv(t, b) == nil {
		t.Fatal("剩下的成员仍应收到")
	}
	h.mu.RLock()
	_, stillThere := h.groups[100][a]
	h.mu.RUnlock()
	if stillThere {
		t.Fatal("注销的连接应从组索引移除")
	}
}
