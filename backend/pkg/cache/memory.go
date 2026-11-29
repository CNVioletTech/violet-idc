package cache

import (
	"context"
	"strconv"
	"sync"
	"sync/atomic"
	"time"
)

type memItem struct {
	value     []byte
	expiresAt time.Time
}

func (m *memItem) expired() bool {
	if m.expiresAt.IsZero() {
		return false
	}
	return time.Now().After(m.expiresAt)
}

// MemoryCache 内存缓存实现
type MemoryCache struct {
	data   sync.Map
	prefix string
	closed atomic.Bool
	done   chan struct{}
}

// NewMemory 创建内存缓存实例
func NewMemory(prefix string, cleanupInterval time.Duration) *MemoryCache {
	if cleanupInterval <= 0 {
		cleanupInterval = 5 * time.Minute
	}
	mc := &MemoryCache{
		prefix: prefix,
		done:   make(chan struct{}),
	}
	go mc.cleanup(cleanupInterval)
	return mc
}

func (m *MemoryCache) cleanup(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			m.data.Range(func(key, value any) bool {
				item, ok := value.(*memItem)
				if ok && item.expired() {
					m.data.Delete(key)
				}
				return true
			})
		case <-m.done:
			return
		}
	}
}

func (m *MemoryCache) key(k string) string {
	if m.prefix == "" {
		return k
	}
	return m.prefix + k
}

func (m *MemoryCache) get(key string) (*memItem, bool) {
	v, ok := m.data.Load(m.key(key))
	if !ok {
		return nil, false
	}
	item := v.(*memItem)
	if item.expired() {
		m.data.Delete(m.key(key))
		return nil, false
	}
	return item, true
}

func (m *MemoryCache) Get(_ context.Context, key string) (string, error) {
	item, ok := m.get(key)
	if !ok {
		return "", ErrKeyNotFound
	}
	return string(item.value), nil
}

func (m *MemoryCache) Set(_ context.Context, key string, value string, ttl time.Duration) error {
	item := &memItem{value: []byte(value)}
	if ttl > 0 {
		item.expiresAt = time.Now().Add(ttl)
	}
	m.data.Store(m.key(key), item)
	return nil
}

// SetNX 仅在键不存在（或已过期）时写入。
//
// sync.Map 的 LoadOrStore 本身是原子的，但"已存在但已过期"要当成不存在处理，
// 所以过期时先 CompareAndDelete 再重试——直接 Store 会覆盖掉并发方刚写进去的新值。
func (m *MemoryCache) SetNX(_ context.Context, key string, value string, ttl time.Duration) (bool, error) {
	fullKey := m.key(key)
	item := &memItem{value: []byte(value)}
	if ttl > 0 {
		item.expiresAt = time.Now().Add(ttl)
	}
	for {
		actual, loaded := m.data.LoadOrStore(fullKey, item)
		if !loaded {
			return true, nil
		}
		existing := actual.(*memItem)
		if !existing.expired() {
			return false, nil
		}
		// 过期残留：只删掉我们看到的那一份，删不掉说明别人已经换过了，重试。
		m.data.CompareAndDelete(fullKey, actual)
	}
}

func (m *MemoryCache) Del(_ context.Context, keys ...string) error {
	for _, k := range keys {
		m.data.Delete(m.key(k))
	}
	return nil
}

func (m *MemoryCache) Exists(_ context.Context, key string) (bool, error) {
	_, ok := m.get(key)
	return ok, nil
}

func (m *MemoryCache) GetBytes(_ context.Context, key string) ([]byte, error) {
	item, ok := m.get(key)
	if !ok {
		return nil, ErrKeyNotFound
	}
	dst := make([]byte, len(item.value))
	copy(dst, item.value)
	return dst, nil
}

func (m *MemoryCache) SetBytes(_ context.Context, key string, value []byte, ttl time.Duration) error {
	dst := make([]byte, len(value))
	copy(dst, value)
	item := &memItem{value: dst}
	if ttl > 0 {
		item.expiresAt = time.Now().Add(ttl)
	}
	m.data.Store(m.key(key), item)
	return nil
}

func (m *MemoryCache) Incr(_ context.Context, key string) (int64, error) {
	fullKey := m.key(key)
	for {
		v, loaded := m.data.Load(fullKey)
		if !loaded {
			item := &memItem{value: []byte("1")}
			if actual, loaded := m.data.LoadOrStore(fullKey, item); loaded {
				v = actual
			} else {
				return 1, nil
			}
		}
		item := v.(*memItem)
		if item.expired() {
			m.data.Delete(fullKey)
			newItem := &memItem{value: []byte("1")}
			m.data.Store(fullKey, newItem)
			return 1, nil
		}
		n, err := strconv.ParseInt(string(item.value), 10, 64)
		if err != nil {
			return 0, err
		}
		n++
		newItem := &memItem{
			value:     []byte(strconv.FormatInt(n, 10)),
			expiresAt: item.expiresAt,
		}
		m.data.Store(fullKey, newItem)
		return n, nil
	}
}

func (m *MemoryCache) Expire(_ context.Context, key string, ttl time.Duration) error {
	fullKey := m.key(key)
	v, ok := m.data.Load(fullKey)
	if !ok {
		return nil
	}
	item := v.(*memItem)
	newItem := &memItem{
		value:     item.value,
		expiresAt: time.Now().Add(ttl),
	}
	m.data.Store(fullKey, newItem)
	return nil
}

func (m *MemoryCache) Close() error {
	if m.closed.CompareAndSwap(false, true) {
		close(m.done)
	}
	return nil
}
