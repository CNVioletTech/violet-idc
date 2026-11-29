package captcha

import (
	"context"
	"sync"
	"time"
)

// Store 答案存储。Take 必须是「取出即删」。
type Store interface {
	Set(ctx context.Context, id, answer string, ttl time.Duration) error
	Take(ctx context.Context, id string) (answer string, ok bool)
}

// memoryStore 进程内存储；单实例够用，多实例请换共享缓存。
type memoryStore struct {
	mu    sync.Mutex
	items map[string]memItem
	max   int
}

type memItem struct {
	answer string
	exp    time.Time
}

// NewMemoryStore 新建内存存储，max 为最多保留的未验证题数（超出时先清过期，再拒绝写入最旧的）。
func NewMemoryStore(max int) Store {
	if max <= 0 {
		max = 10240
	}
	return &memoryStore{items: map[string]memItem{}, max: max}
}

var defaultMemoryStore = NewMemoryStore(10240)

func (m *memoryStore) Set(_ context.Context, id, answer string, ttl time.Duration) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	now := time.Now()
	if len(m.items) >= m.max {
		for k, v := range m.items {
			if v.exp.Before(now) {
				delete(m.items, k)
			}
		}
		// 仍然满：随机淘汰一部分（map 遍历无序）。刷题面的人只会让别人的题失效，
		// 不会让内存无限涨。
		if len(m.items) >= m.max {
			n := m.max / 10
			for k := range m.items {
				delete(m.items, k)
				n--
				if n <= 0 {
					break
				}
			}
		}
	}
	m.items[id] = memItem{answer: answer, exp: now.Add(ttl)}
	return nil
}

func (m *memoryStore) Take(_ context.Context, id string) (string, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	it, ok := m.items[id]
	if !ok {
		return "", false
	}
	delete(m.items, id)
	if it.exp.Before(time.Now()) {
		return "", false
	}
	return it.answer, true
}
