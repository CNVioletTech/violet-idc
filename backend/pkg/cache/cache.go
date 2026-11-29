package cache

import (
	"context"
	"time"
)

// Cache 缓存抽象接口
type Cache interface {
	// Get 获取字符串值
	Get(ctx context.Context, key string) (string, error)
	// Set 设置字符串值
	Set(ctx context.Context, key string, value string, ttl time.Duration) error
	// SetNX 仅在键不存在时写入，返回是否写入成功。
	// 用于「一次性」语义（nonce 去重、分布式锁）：Exists + Set 两步在并发下会同时通过。
	SetNX(ctx context.Context, key string, value string, ttl time.Duration) (bool, error)
	// Del 删除键
	Del(ctx context.Context, keys ...string) error
	// Exists 检查键是否存在
	Exists(ctx context.Context, key string) (bool, error)
	// GetBytes 获取字节值
	GetBytes(ctx context.Context, key string) ([]byte, error)
	// SetBytes 设置字节值
	SetBytes(ctx context.Context, key string, value []byte, ttl time.Duration) error
	// Incr 自增
	Incr(ctx context.Context, key string) (int64, error)
	// Expire 设置过期时间
	Expire(ctx context.Context, key string, ttl time.Duration) error
	// Close 关闭缓存连接
	Close() error
}
