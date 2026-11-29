package alert

import (
	"context"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
)

// 安全闸的 fail-open 事件。
//
// 开放 API nonce、OAuth state 这些闸建在缓存上，登录限流的桶表有容量上限，
// 缓存不可用 / 桶表满员时一律**放行**——这是有意的取舍（Redis 抖一下不能让全站登不上）。代价是放行期间
// 没有爆破/重放防护，而这段时间此前只有一行 Error 日志，没人会知道。
//
// 这里让"放行了"变成可见事件：
//  1. Prometheus 计数器 security_guard_failopen_total{guard=...}，运维对
//     rate() > 0 配告警；
//  2. 带 [SECURITY-ALERT] 前缀的 error 日志，同一闸 5 分钟只打一条。
//
// 节流**不能**走 Dedup：Dedup 自己也依赖缓存，缓存挂了它也是 fail-open，
// 每个请求都会打一条，把告警通道刷爆。改用进程内时间戳，多副本各自节流即可。
//
// 验证码 / 人机验证没有列在这里：它们离了缓存根本没法工作，是 fail-closed 的。
const (
	GuardLoginRateLimit = "login_ratelimit" // 登录限流桶表满员（内存限流器，见 pkg/ratelimit.onOverflow）
	GuardOpenAPINonce   = "openapi_nonce"   // 开放 API nonce 一次性
	GuardOAuthState     = "oauth_state"     // 第三方 OAuth state 一次性
)

var failOpen = promauto.NewCounterVec(prometheus.CounterOpts{
	Name: "security_guard_failopen_total",
	Help: "安全闸因缓存不可用或桶表满员而放行的次数（放行期间无爆破/重放防护）",
}, []string{"guard"})

const failOpenLogInterval = 5 * time.Minute

var (
	failOpenMu   sync.Mutex
	failOpenLast = map[string]time.Time{}
)

// FailOpenf 记录一次安全闸 fail-open：计数每次都加，日志按闸 5 分钟一条。
func FailOpenf(ctx context.Context, guard string, format string, args ...any) {
	failOpen.WithLabelValues(guard).Inc()
	if !failOpenShouldLog(guard, time.Now()) {
		return
	}
	hlog.CtxErrorf(ctx, "[SECURITY-ALERT] guard=%s 已放行（该闸暂时失效，5 分钟内不再重复提示）: "+format,
		append([]any{guard}, args...)...)
}

func failOpenShouldLog(guard string, now time.Time) bool {
	failOpenMu.Lock()
	defer failOpenMu.Unlock()
	if last, ok := failOpenLast[guard]; ok && now.Sub(last) < failOpenLogInterval {
		return false
	}
	failOpenLast[guard] = now
	return true
}
