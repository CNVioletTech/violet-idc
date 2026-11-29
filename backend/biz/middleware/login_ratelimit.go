package middleware

import (
	"context"
	"time"

	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/ratelimit"

	"github.com/cloudwego/hertz/pkg/app"
)

// 登录限流参数：每个 IP 每 5 秒恢复 1 次配额，最多攒 5 次。
//
// 取这个量级的理由：真人输错密码后重新填表单至少要几秒，连续 5 次突发足够覆盖
// "手抖连点提交" 和前端重试；而爆破脚本的吞吐被压到每分钟 12 次以内，
// 配合管理员账号 5 次失败锁定 30 分钟（见 admin_service/admin_login.go；
// admin_jwt_auth.go 里那份同名逻辑是未接线的死代码，别照着它读），在线爆破基本不可行。
//
// 客户账号（authenticateUser）有失败计数与锁定，但那是账号维度的，
// 挡不住"一个密码轮着试所有用户名"的横向撞库，本限流才是那一路的防线。
//
// 分桶键里的 IP 取自 c.ClientIP()（完整键见下方 ByRoute：IP + 路由），
// 它已按生产反代拓扑收紧（server.go 的 SetClientIPFunc：
// 只信任私网对端 + 优先取 nginx 覆写的 X-Real-IP），换伪造头拿新桶这条路已经堵上；
// 真实的分布式源 IP 仍然能撑大桶表，所以限流器本身有 key 数量上限并在撑满时降级放行，
// 取舍见 pkg/ratelimit 的 onOverflow。
const (
	loginRateLimitRate  = 0.2 // 每秒填充 0.2 个令牌，即 5 秒 1 次
	loginRateLimitBurst = 5
)

// loginRateLimiter 必须是包级单例：令牌桶靠跨请求保持的计数状态生效，
// 每次请求新建一个桶等于没限流。
var loginRateLimiter = newLoginRateLimiter()

// newLoginRateLimiter 构造登录限流器并挂上溢出告警：桶表被灌满后新 IP 不受限
// （取舍见 pkg/ratelimit.onOverflow），这段时间等于没有 IP 维度的爆破防护，
// 必须让人知道——计入 security_guard_failopen_total{guard="login_ratelimit"}。
func newLoginRateLimiter() *ratelimit.TokenBucket {
	tb := ratelimit.NewTokenBucket(loginRateLimitRate, loginRateLimitBurst, 10*time.Minute)
	tb.SetOnOverflow(func(total int64) {
		alert.FailOpenf(context.Background(), alert.GuardLoginRateLimit,
			"限流桶表已满，新来源 IP 未经限流放行, overflow_total=%d", total)
	})
	return tb
}

// LoginRateLimit 登录接口专用限流，管理端登录与客户端登录共用这一个限流器。
//
// 刻意不受 APP_SECURITY_RATE_LIMIT_ENABLED 控制：那个开关管的是全局性能限流
// （默认关闭，生产环境也没开），而暴力破解防护不该因为有人关掉性能限流就一起消失。
//
// 按 "IP + 路由" 分桶。注意这里的隔离只是路由维度的，不等于"管理员配额不会被客户占用"：
// 管理控制台前端是双通道登录（先打 /v1/admin/login，失败再回退 /v1/auth/login），
// 所以客户账号每登录一次也会消耗掉同一出口 IP 上一个管理端登录令牌。
// 实测同一 IP 连续 5 次客户登录之后，该 IP 的管理员登录会直接吃到 429。
// NAT 出口共用 IP 的场景下，整个登录页对该 IP 的持续吞吐上限就是每分钟 12 次。
func LoginRateLimit() app.HandlerFunc {
	return ratelimit.Middleware(loginRateLimiter, ratelimit.ByRoute())
}
