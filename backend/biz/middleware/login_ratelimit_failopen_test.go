package middleware

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/pkg/ratelimit"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/cloudwego/hertz/pkg/route"
)

// TestLoginRateLimit_FloodedMapStillLetsNormalUserIn 端到端钉死本轮改造最危险的那个默认值：
// 桶表被打满之后，一个全新的正常 IP 必须仍然能打到登录接口，而不是收到 429。
//
// 反过来（满员即拒）会把限流器变成 DoS 放大器：攻击者用 maxKeys 个源把表灌满，
// 之后所有没进过表的正常用户 100% 被拒，等于整个后台登录不可用。
// pkg/ratelimit 里已有同样语义的单元测试，这里再走一遍真实中间件 + 真实路由，
// 确认 ByRoute 分桶、429 分支、fail-open 串起来之后行为没变。
func TestLoginRateLimit_FloodedMapStillLetsNormalUserIn(t *testing.T) {
	const maxKeys = 50

	// 换一个小上限的限流器，用完还原：包级单例被其它测试共享
	orig := loginRateLimiter
	// rate=0 让令牌永不回满，屏蔽"回满即淘汰"这条路，逼出真正的满员行为
	loginRateLimiter = ratelimit.NewTokenBucketWithMaxKeys(0, 1, time.Hour, maxKeys)
	t.Cleanup(func() {
		loginRateLimiter.Close()
		loginRateLimiter = orig
	})

	router := route.NewEngine(config.NewOptions([]config.Option{}))
	router.POST("/v1/admin/login", LoginRateLimit(), func(_ context.Context, c *app.RequestContext) {
		c.String(consts.StatusOK, "ok")
	})

	// 灌满：每个 IP 打两次，第二次把它的令牌耗光，保证这些桶淘汰不掉
	for i := 0; i < maxKeys; i++ {
		ip := fmt.Sprintf("10.9.%d.%d", i/256, i%256)
		for j := 0; j < 2; j++ {
			ut.PerformRequest(router, consts.MethodPost, "/v1/admin/login",
				&ut.Body{Body: nil, Len: 0}, ut.Header{Key: "X-Real-IP", Value: ip})
		}
	}

	w := ut.PerformRequest(router, consts.MethodPost, "/v1/admin/login",
		&ut.Body{Body: nil, Len: 0}, ut.Header{Key: "X-Real-IP", Value: "203.0.113.77"})
	if got := w.Result().StatusCode(); got != consts.StatusOK {
		t.Fatalf("桶表满员时正常用户的登录请求必须放行, 实际 HTTP %d body=%q",
			got, string(w.Result().Body()))
	}

	// 反面对照：降级只影响新 key，占着名额、令牌已耗尽的老 key（即攻击源）照样吃 429，
	// 否则"放行"就成了整体关闭限流
	w = ut.PerformRequest(router, consts.MethodPost, "/v1/admin/login",
		&ut.Body{Body: nil, Len: 0}, ut.Header{Key: "X-Real-IP", Value: "10.9.0.0"})
	if got := w.Result().StatusCode(); got != consts.StatusTooManyRequests {
		t.Fatalf("已在桶表中且令牌耗尽的 IP 仍应被限流, 实际 HTTP %d", got)
	}

	if loginRateLimiter.OverflowCount() == 0 {
		t.Error("降级放行必须被计数，否则限流悄悄失效没人知道")
	}
	if got := loginRateLimiter.Len(); got > maxKeys+8 {
		t.Errorf("桶表条目数 %d 远超上限 %d", got, maxKeys)
	}
}
