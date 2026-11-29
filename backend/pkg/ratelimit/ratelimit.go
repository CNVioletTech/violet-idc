package ratelimit

import (
	"sync"
	"sync/atomic"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// DefaultMaxKeys 单个限流器最多同时保留的 key 数量。
//
// 一条 bucket 连同 sync.Map 的内部结构、key 字符串大约占几百字节，
// 10 万条落在几十 MB 量级：既远大于任何正常业务的并发来源数（不会误伤），
// 又不至于让一次分布式扫号把进程撑到 OOM。
const DefaultMaxKeys = 100000

// overflowLogInterval 溢出告警的最小间隔。
// 溢出发生时几乎必然是每秒成千上万次，不限流会把日志盘写满，
// 反倒盖掉真正要看的东西。
const overflowLogInterval = time.Minute

// evictInterval 触发式清扫的最小间隔。
// 清扫要 Range 整个 map，撑满之后每个请求都扫一遍等于自己 DoS 自己。
const evictInterval = time.Second

// TokenBucket 令牌桶限流器
type TokenBucket struct {
	rate    float64 // 每秒填充令牌数
	burst   int     // 桶容量
	maxKeys int     // key 数量上限，超过后新 key 不再建桶
	idleTTL time.Duration

	buckets sync.Map
	count   atomic.Int64 // buckets 内的条目数，只做近似统计（见 Allow）

	overflow     atomic.Int64      // 因超出 maxKeys 而未经限流放行的次数
	lastOverLog  atomic.Int64      // 上次打溢出日志的时间（UnixNano）
	overflowHook func(total int64) // 溢出放行时的回调（可选），供调用方接告警/指标
	lastEvict    atomic.Int64      // 上次触发式清扫的时间（UnixNano）

	closed atomic.Bool
	done   chan struct{}
}

type bucket struct {
	tokens   float64
	lastTime time.Time
	mu       sync.Mutex
}

// NewTokenBucket 创建令牌桶限流器，key 上限取 DefaultMaxKeys
func NewTokenBucket(rate float64, burst int, cleanupInterval time.Duration) *TokenBucket {
	return NewTokenBucketWithMaxKeys(rate, burst, cleanupInterval, DefaultMaxKeys)
}

// NewTokenBucketWithMaxKeys 创建限流器并指定 key 数量上限。
// maxKeys <= 0 时回落到 DefaultMaxKeys —— 不接受"无上限"，
// 没有上限的 map 就是一个由请求方决定大小的内存分配器。
func NewTokenBucketWithMaxKeys(rate float64, burst int, cleanupInterval time.Duration, maxKeys int) *TokenBucket {
	if cleanupInterval <= 0 {
		cleanupInterval = 10 * time.Minute
	}
	if maxKeys <= 0 {
		maxKeys = DefaultMaxKeys
	}
	tb := &TokenBucket{
		rate:    rate,
		burst:   burst,
		maxKeys: maxKeys,
		idleTTL: cleanupInterval,
		done:    make(chan struct{}),
	}
	go tb.cleanup(cleanupInterval)
	return tb
}

// Allow 检查指定 key 是否允许通过
func (tb *TokenBucket) Allow(key string) bool {
	now := time.Now()

	v, ok := tb.buckets.Load(key)
	if !ok {
		if tb.count.Load() >= int64(tb.maxKeys) {
			// 先抢救一次：令牌已回满的桶与"不存在"完全等价，删掉不损失任何限流效果
			tb.evict(now)
		}
		if tb.count.Load() >= int64(tb.maxKeys) {
			return tb.onOverflow(now)
		}

		var loaded bool
		v, loaded = tb.buckets.LoadOrStore(key, &bucket{
			tokens:   float64(tb.burst),
			lastTime: now,
		})
		if !loaded {
			// count 与 map 并非同一把锁下更新，并发建桶时会短暂超出 maxKeys 若干条。
			// 这是刻意的：为了精确而给每次 Allow 套一把全局锁，
			// 等于把限流器本身变成整个服务的串行瓶颈，代价远大于多出来的几条记录。
			tb.count.Add(1)
		}
	}
	b := v.(*bucket)

	b.mu.Lock()
	defer b.mu.Unlock()

	// 计算自上次以来新增的令牌
	elapsed := now.Sub(b.lastTime).Seconds()
	b.tokens += elapsed * tb.rate
	if b.tokens > float64(tb.burst) {
		b.tokens = float64(tb.burst)
	}
	b.lastTime = now

	if b.tokens >= 1 {
		b.tokens--
		return true
	}
	return false
}

// onOverflow 处理"清扫之后仍然满员"的情况：放行，并留下可观测的痕迹。
//
// 这里的默认值是整个上限方案里唯一真正需要权衡的地方，选放行不选拒绝：
//
//   - 拒绝会把限流器变成 DoS 放大器。攻击者只要用 maxKeys 个不同源 IP 把 map 灌满，
//     此后每一个没进过 map 的新来源都会被 100% 拒绝 —— 包括所有正常用户。
//     全局限流（server.go）挂在所有路由上，那就是整站不可用；
//     登录限流则是所有人都登不进后台。攻击成本是 maxKeys 个 IP 各发一个包，
//     收益是全站瘫痪，这个兑换比对攻击者太划算了。
//   - 放行的代价是"map 满期间新 key 不受限"，也就是退化回本次改动之前的行为
//     （原来的 map 无上限，新 key 从来都是照建照放）。而且被放掉的只是新 key：
//     能在清扫里活下来、占着 maxKeys 名额的，恰恰是令牌没回满、正在持续消耗配额的 key，
//     即攻击源自己 —— 它们仍然被限着。
//
// 也就是说，两害相权后这里保的是可用性：限流是削峰手段，不该给攻击者留一个
// "灌满就能关站"的开关。真扛不住的分布式攻击要靠上游（nginx limit_req / WAF）处理，
// 而登录侧还有账号级失败计数 + 锁定（admin_login.go）作为第二道防线，
// IP 维度降级不等于爆破没有成本。
//
// 溢出必须可观测，否则限流悄悄失效谁也不知道：计数器给监控，日志按分钟节流。
func (tb *TokenBucket) onOverflow(now time.Time) bool {
	tb.overflow.Add(1)

	last := tb.lastOverLog.Load()
	if now.UnixNano()-last >= int64(overflowLogInterval) &&
		tb.lastOverLog.CompareAndSwap(last, now.UnixNano()) {
		hlog.Warnf("ratelimit: bucket map full (maxKeys=%d), new keys pass unlimited, overflow=%d",
			tb.maxKeys, tb.overflow.Load())
	}
	if tb.overflowHook != nil {
		tb.overflowHook(tb.overflow.Load())
	}
	return true
}

// SetOnOverflow 注册溢出放行回调：每次因 map 满而放行都会调用，参数为累计溢出次数。
//
// 本包只负责本地日志节流；像登录限流这种安全意义上的闸，调用方用它接
// Prometheus 指标 / 告警（见 biz/middleware/login_ratelimit.go）。回调在请求路径上
// 同步执行，必须足够便宜。须在限流器投入使用前设置，不做并发保护。
func (tb *TokenBucket) SetOnOverflow(fn func(total int64)) {
	tb.overflowHook = fn
}

// evict 触发式清扫，只在 map 撑到上限时调用，且最多每 evictInterval 跑一次
func (tb *TokenBucket) evict(now time.Time) {
	last := tb.lastEvict.Load()
	if now.UnixNano()-last < int64(evictInterval) {
		return
	}
	if !tb.lastEvict.CompareAndSwap(last, now.UnixNano()) {
		// 已有别的 goroutine 抢到这一轮，不必重复扫
		return
	}
	tb.sweep(now)
}

// sweep 删除所有"留着也没有意义"的桶。
//
// 判据有两条，命中任一即删：
//   - 令牌已回满：此时它与一个新建的桶逐字节等价，删掉不会放过任何本该被拦的请求；
//   - 闲置超过 idleTTL：兜住 rate <= 0 这类令牌永远回不满的配置，
//     否则那种配置下 map 只进不出。
func (tb *TokenBucket) sweep(now time.Time) {
	idleBefore := now.Add(-tb.idleTTL)

	tb.buckets.Range(func(key, value any) bool {
		b := value.(*bucket)
		b.mu.Lock()
		full := b.tokens+now.Sub(b.lastTime).Seconds()*tb.rate >= float64(tb.burst)
		idle := b.lastTime.Before(idleBefore)
		b.mu.Unlock()

		if full || idle {
			// 用 LoadAndDelete 而不是 Delete：只有确实删掉了才减计数，
			// 免得并发下 count 越减越负、上限彻底失效。
			// 极小概率删到的是同 key 刚重建的新桶，后果仅是那个 key 少扣一个令牌。
			if _, loaded := tb.buckets.LoadAndDelete(key); loaded {
				tb.count.Add(-1)
			}
		}
		return true
	})
}

// cleanup 定期清理不再需要的桶
func (tb *TokenBucket) cleanup(interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ticker.C:
			tb.sweep(time.Now())
		case <-tb.done:
			return
		}
	}
}

// Len 返回当前保留的 key 数量（近似值，供监控与测试使用）
func (tb *TokenBucket) Len() int {
	n := tb.count.Load()
	if n < 0 {
		return 0
	}
	return int(n)
}

// OverflowCount 返回因 map 满而未经限流放行的累计次数。
// 该值持续增长意味着限流已经降级，需要上游介入。
func (tb *TokenBucket) OverflowCount() int64 {
	return tb.overflow.Load()
}

// Close 关闭限流器
func (tb *TokenBucket) Close() {
	if tb.closed.CompareAndSwap(false, true) {
		close(tb.done)
	}
}
