package alert

import (
	"context"
	"time"

	"Printf/backend_template/pkg/cache"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// CacheProvider 供 Dedup 取缓存实例，由 internal/globals 在包初始化时注入。
//
// 用注入而不是直接 import internal/globals：globals 依赖 pkg/mq，
// 而 pkg/mq 也要发告警（连接彻底断开时），alert → globals → mq → alert 成环。
// 一个函数变量把这条边断开，pkg/alert 因此只依赖 pkg/cache 的接口。
var CacheProvider func() cache.Cache

// Dedup 判断这条告警是否该发：同一 key 在 ttl 内只放行第一次。
//
// 为什么要有它：告警源大多是**周期性重扫**出来的（对账任务分钟级跑、
// 网关回调会一直重推）。一台坏机器、一张有问题的支付单，不去重就是每分钟一条，
// 一晚上几百条 —— 告警通道被自己刷爆，真正的新问题淹在里面没人看见。
//
// 用 SetNX 而不是 Exists+Set：多副本同时跑对账时，两步式在并发下会同时通过，
// 去重等于没做。
//
// 缓存不可用（未初始化 / 查询失败）时返回 true 放行（fail-open）：
// 宁可吵，也不能因为 Redis 抖了一下就把一类故障彻底静音。
func Dedup(ctx context.Context, key string, ttl time.Duration) bool {
	if CacheProvider == nil {
		return true
	}
	c := CacheProvider()
	if c == nil {
		return true
	}
	ok, err := c.SetNX(ctx, dedupKeyPrefix+key, "1", ttl)
	if err != nil {
		hlog.CtxWarnf(ctx, "[MONEY-ALERT] 告警去重查询失败（已照发）: key=%s err=%v", key, err)
		return true
	}
	return ok
}

// dedupKeyPrefix 去重标记在缓存里的键前缀。
const dedupKeyPrefix = "alert:dedup:"
