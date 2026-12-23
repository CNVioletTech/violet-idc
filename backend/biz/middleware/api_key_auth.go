package middleware

import (
	"context"
	"crypto/hmac"
	"strconv"
	"strings"
	"sync"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/ratelimit"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/hertz-contrib/jwt"
)

// ApiKeyAuth 开放 API（供货接口）鉴权：HMAC-SHA256 签名。
//
// 请求头：
//   - X-Api-Key:    key_id
//   - X-Timestamp:  Unix 秒（±300s 内有效，防重放）
//   - X-Nonce:      调用方生成的随机串（16-64 字节），10 分钟内不得重复
//   - X-Api-Sign:   hex(HMAC-SHA256(secret, timestamp + nonce + method + path + query + body))
//
// 签名串里必须带 query string：GET 类接口（商品列表、订单查询）的全部参数都在
// query 上，不签的话攻击者截到任意一条合法请求就能随意改分页、改 id、改筛选条件，
// 签名等于只证明了"这个人调过这个路径"。
//
// nonce 是重放的最后一道闸：时间戳窗口有 ±300s，窗口内原样重放同一条请求
// （下单、续费、退订）签名照样合法。nonce 用 SetNX 一次性认领，重复即拒。
//
// 校验通过后按密钥所属租户注入身份（JWT_PAYLOAD + tenant_id），
// 下游可直接复用现有用户端 handler；仅"已通过审核的代理商"租户可用。
func ApiKeyAuth() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		keyID := string(c.GetHeader("X-Api-Key"))
		tsStr := string(c.GetHeader("X-Timestamp"))
		sign := string(c.GetHeader("X-Api-Sign"))
		nonce := string(c.GetHeader("X-Nonce"))
		if keyID == "" || tsStr == "" || sign == "" || nonce == "" {
			abortOpenAPI(c, 401, "missing auth headers")
			return
		}
		if n := len(nonce); n < openAPINonceMinLen || n > openAPINonceMaxLen {
			abortOpenAPI(c, 401, "invalid nonce")
			return
		}
		ts, err := strconv.ParseInt(tsStr, 10, 64)
		if err != nil || ts <= 0 {
			abortOpenAPI(c, 401, "invalid timestamp")
			return
		}
		if diff := time.Now().Unix() - ts; diff > 300 || diff < -300 {
			abortOpenAPI(c, 401, "timestamp expired")
			return
		}

		// 取密钥 + 校验代理身份（已通过审核）
		var (
			apiKeyID   int64
			tenantID   int64
			secret     string
			userID     int64
			username   string
			rateLimit  int32
			isReseller bool
			ownerGone  bool
			ownerState int16
		)
		// 代理商身份改成 LEFT JOIN：非代理商租户的密钥（客户访问密钥，商业版）
		// 是否放行交给 openAPIKeyGuard 判；没装这道钩子时仍然只认已审核代理商。
		err = globals.DB.Pool.QueryRow(ctx, `
			SELECT ak.id, ak.tenant_id, ak.secret, t.user_id, COALESCE(u.username, ''), ak.rate_limit,
			       r.tenant_id IS NOT NULL, (u.id IS NULL OR u.deleted_at IS NOT NULL), COALESCE(u.status, 0)
			FROM api_keys ak
			JOIN tenants t ON t.id = ak.tenant_id AND t.deleted_at IS NULL
			LEFT JOIN resellers r ON r.tenant_id = ak.tenant_id AND r.status = 2
			LEFT JOIN users u ON u.id = t.user_id
			WHERE ak.key_id = $1 AND ak.status = 1`, keyID).
			Scan(&apiKeyID, &tenantID, &secret, &userID, &username, &rateLimit, &isReseller, &ownerGone, &ownerState)
		// 没装策略钩子时：控制台访问密钥（ck_）没人校验它的范围和来源 IP，整体拒绝
		if err != nil || (openAPIKeyGuard == nil && (!isReseller || strings.HasPrefix(keyID, ConsoleKeyPrefix))) {
			abortOpenAPI(c, 401, "invalid api key or reseller not approved")
			return
		}

		// HMAC 验签: timestamp + nonce + method + path + query + body
		// （平台级只读 API 用同一个签名函数，见 platform_key_auth.go）
		expect := openAPISign(secret, tsStr, nonce, c)
		if !hmac.Equal([]byte(expect), []byte(sign)) {
			abortOpenAPI(c, 401, "signature mismatch")
			return
		}

		// nonce 一次性认领。放在验签之后：验签之前认领的话，任何人拿一个
		// 已知 key_id 就能把别人马上要用的 nonce 抢先占掉（拒绝服务）。
		// 按密钥分桶，不同代理商之间的 nonce 互不影响。
		if !claimOpenAPINonce(ctx, keyID, nonce) {
			abortOpenAPI(c, 401, "duplicate nonce")
			return
		}

		// 先认下身份再限流：这样被限流拒掉的调用也会进调用日志，
		// 排查「下游说被拒了」时才看得到是谁在什么频率上撞了上限。
		// 验签失败的请求不设这两个值——调用方还没被证明是这把密钥的持有者。
		c.Set(CtxKeyApiKeyID, apiKeyID)
		c.Set(CtxKeyApiKeyCode, keyID)

		// 账号被禁用 / 锁定 / 注销后，网站登录和令牌都不能用了，密钥也一样。放在验签之后：
		// 没证明自己持有密钥的人，不该看得出账号状态。
		if _, blocked := BlockedLoginStatus(ownerState); blocked || ownerGone {
			abortOpenAPI(c, 401, "account disabled")
			return
		}

		// 限流放在验签之后：验签本身很便宜（一次 HMAC），
		// 而放在验签之前会让伪造签名的请求也能消耗合法密钥的配额。
		if !allowOpenAPICall(keyID, rateLimit) {
			abortOpenAPI(c, 429, "rate limit exceeded")
			return
		}

		// 访问密钥的权限范围 / 来源 IP / 创建人仍在租户内（商业版钩子，见 open_api_key_policy.go）
		if g := openAPIKeyGuard; g != nil {
			if ok, status, msg := g(ctx, c, apiKeyID, tenantID, isReseller); !ok {
				abortOpenAPI(c, status, msg)
				return
			}
		}

		// 注入身份（伪 JWT claims，复用用户端 handler）
		c.Set("JWT_PAYLOAD", jwt.MapClaims{
			IdentityKeyUserID:   float64(userID),
			IdentityKeyUsername: username,
		})
		c.Set("tenant_id", tenantID)

		// 记录最后使用时间（尽力而为）。
		//
		// 三层保护缺一不可：这个 goroutine 跑在请求之外，它 panic 会直接带崩整个进程
		// （Hertz 的 recover 中间件管不到别的 goroutine）；不设超时的话数据库卡住时
		// 每个请求都会漏一个永不退出的 goroutine；globals.DB 在关停过程中会被置空，
		// 不判空就是一次 nil 解引用 panic。
		go func(id int64) {
			defer func() {
				if r := recover(); r != nil {
					hlog.Errorf("open api last_used 更新 panic: %v", r)
				}
			}()
			db := globals.DB
			if db == nil || db.Pool == nil {
				return
			}
			bgCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			_, _ = db.Pool.Exec(bgCtx,
				`UPDATE api_keys SET last_used_at = NOW() WHERE id = $1`, id)
		}(apiKeyID)

		c.Next(ctx)
	}
}

// nonce 长度边界。下限 16 是为了让随机 nonce 不至于被穷举撞上；
// 上限 64 是为了不让调用方拿超长串把缓存撑爆（键长直接进 Redis）。
const (
	openAPINonceMinLen = 16
	openAPINonceMaxLen = 64
	// openAPINonceTTL 必须 > 时间戳窗口（±300s = 600s 总跨度），
	// 否则 nonce 记录先于签名失效，窗口尾巴上仍能重放。
	openAPINonceTTL = 600 * time.Second
)

// claimOpenAPINonce 一次性认领 nonce，返回 false 表示这是一次重放。
//
// 缓存不可用时放行（fail-open）：nonce 是叠在"签名有效 + 时间戳在窗口内"之上的
// 额外一道闸，Redis 抖一下就把所有代理商的对接全部打挂，损失远大于放过
// 一个 10 分钟窗口内的重放。放行必须可见：走 alert.FailOpenf 计数 + 节流告警。
func claimOpenAPINonce(ctx context.Context, keyID, nonce string) bool {
	cacheClient := globals.CacheClient
	if cacheClient == nil {
		alert.FailOpenf(ctx, alert.GuardOpenAPINonce, "缓存未初始化，重放保护未生效 key_id=%s", keyID)
		return true
	}
	ok, err := cacheClient.SetNX(ctx, "openapi:nonce:"+keyID+":"+nonce, "1", openAPINonceTTL)
	if err != nil {
		alert.FailOpenf(ctx, alert.GuardOpenAPINonce, "nonce 写入失败 key_id=%s err=%v", keyID, err)
		return true
	}
	return ok
}

func abortOpenAPI(c *app.RequestContext, status int, msg string) {
	hlog.Debugf("open api auth reject: %s", msg)
	c.AbortWithStatusJSON(status, map[string]any{
		"code":    status,
		"success": false,
		"message": msg,
	})
}

// ==================== 限流 ====================

// defaultOpenAPIRate 每个密钥每分钟默认请求上限。
//
// 开放 API 此前完全没有限流——下游写个循环就能把上游打垮，
// 而且打垮的是所有代理商共用的这套服务。按密钥限而不是按 IP：
// 下游可能在多台机器上跑，按 IP 限既拦不住也会误伤。
const defaultOpenAPIRate = 300

// DefaultOpenAPIRate 对外暴露默认配额：代理商自助改 rate_limit 时只能在此基础上收紧。
const DefaultOpenAPIRate = defaultOpenAPIRate

var (
	openAPILimiterMu sync.Mutex
	// 按「每分钟配额」分桶：绝大多数密钥用默认值，共用一个桶即可；
	// 配了自定义配额的密钥各自一个桶。
	openAPILimiters = map[int32]*ratelimit.TokenBucket{}
)

func allowOpenAPICall(keyID string, perMinute int32) bool {
	if perMinute <= 0 {
		perMinute = defaultOpenAPIRate
	}
	openAPILimiterMu.Lock()
	tb, ok := openAPILimiters[perMinute]
	if !ok {
		// burst 给到整分钟配额：允许下游突发批量下单，
		// 但一分钟内的总量仍受限。
		tb = ratelimit.NewTokenBucket(float64(perMinute)/60.0, int(perMinute), 5*time.Minute)
		openAPILimiters[perMinute] = tb
	}
	openAPILimiterMu.Unlock()
	return tb.Allow(keyID)
}
