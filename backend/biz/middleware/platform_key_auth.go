package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strconv"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 平台级只读 API 的权限范围。新加一个只读接口 = 在这里加一个 scope，
// 后台建 Key 时按 scope 勾选；不要让一把 Key 默认拥有全部范围。
const (
	ScopeChannelRead = "channel:read" // 渠道码列表
	ScopeStatsRead   = "stats:read"   // 渠道统计
)

// PlatformScopes 全部合法的 scope（后台建 Key 时校验用）。
var PlatformScopes = []string{ScopeChannelRead, ScopeStatsRead}

// ValidPlatformScope scope 是否合法。
func ValidPlatformScope(s string) bool {
	for _, v := range PlatformScopes {
		if v == s {
			return true
		}
	}
	return false
}

// defaultPlatformRate 平台 Key 每分钟默认请求上限。只读汇总接口，调用方一般是定时拉数，
// 60 次/分钟绰绰有余；后台可以按 Key 调。
const defaultPlatformRate = 60

// 平台接口的错误标识（响应体 error 字段）。调用方按它分支，message 只给人看。
const (
	PlatformErrInvalidKey  = "invalid_api_key"
	PlatformErrScopeDenied = "scope_denied"
	PlatformErrRateLimited = "rate_limited"
)

// 上下文键：调用日志用。
const (
	ctxPlatformKeyID   = "platform_api_key_id"
	ctxPlatformKeyCode = "platform_api_key_code"
	ctxPlatformError   = "platform_api_error"
)

// PlatformKeyAuth 平台级只读 API 鉴权：签名算法、请求头与代理商的开放供货 API 完全相同
// （见 ApiKeyAuth），区别在于 Key 从 platform_api_keys 取、按 scope 授权、不注入任何租户身份。
//
// 两套 Key 互相调不了对方的接口：这里只认 platform_api_keys；代理商的 Key 拿来调用，
// 验签通过后回 403 scope_denied（让对接方一眼看出「Key 是对的，但用错了地方」），
// 验签不过回 401。反过来 ApiKeyAuth 只查 api_keys，平台 Key 调不了供货接口。
//
// 调用日志也在这里记（含被拒的调用，只要已认出是哪把 Key）。
func PlatformKeyAuth(scope string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		start := time.Now()
		defer func() { logPlatformCall(c, start) }()

		keyID := string(c.GetHeader("X-Api-Key"))
		tsStr := string(c.GetHeader("X-Timestamp"))
		sign := string(c.GetHeader("X-Api-Sign"))
		nonce := string(c.GetHeader("X-Nonce"))
		if keyID == "" || tsStr == "" || sign == "" || nonce == "" {
			abortPlatform(c, 401, PlatformErrInvalidKey, "missing auth headers")
			return
		}
		if n := len(nonce); n < openAPINonceMinLen || n > openAPINonceMaxLen {
			abortPlatform(c, 401, PlatformErrInvalidKey, "invalid nonce")
			return
		}
		ts, err := strconv.ParseInt(tsStr, 10, 64)
		if err != nil || ts <= 0 {
			abortPlatform(c, 401, PlatformErrInvalidKey, "invalid timestamp")
			return
		}
		if diff := time.Now().Unix() - ts; diff > 300 || diff < -300 {
			abortPlatform(c, 401, PlatformErrInvalidKey, "timestamp expired")
			return
		}
		if globals.DB == nil || globals.DB.Pool == nil {
			abortPlatform(c, 503, "unavailable", "service unavailable")
			return
		}

		var (
			id        int64
			secret    string
			status    int16
			rateLimit int32
			scopesRaw []byte
		)
		err = globals.DB.Pool.QueryRow(ctx, `
			SELECT id, secret, status, rate_limit, scopes::text
			  FROM platform_api_keys WHERE key_id = $1`, keyID).
			Scan(&id, &secret, &status, &rateLimit, &scopesRaw)
		if errors.Is(err, pgx.ErrNoRows) {
			if resellerKeySigned(ctx, c, keyID, tsStr, nonce, sign) {
				abortPlatform(c, 403, PlatformErrScopeDenied, "reseller api keys cannot call platform apis")
				return
			}
			abortPlatform(c, 401, PlatformErrInvalidKey, "invalid api key")
			return
		}
		if err != nil {
			hlog.CtxErrorf(ctx, "platform api: 查 Key 失败: %v", err)
			abortPlatform(c, 503, "unavailable", "service unavailable")
			return
		}
		if !hmac.Equal([]byte(openAPISign(secret, tsStr, nonce, c)), []byte(sign)) {
			abortPlatform(c, 401, PlatformErrInvalidKey, "signature mismatch")
			return
		}
		// 验签过了才说「已吊销」：没有 secret 的人不该知道这个 key_id 曾经存在过
		if status != 1 {
			abortPlatform(c, 401, PlatformErrInvalidKey, "api key revoked")
			return
		}
		if !claimOpenAPINonce(ctx, keyID, nonce) {
			abortPlatform(c, 401, PlatformErrInvalidKey, "duplicate nonce")
			return
		}

		// 从这里起调用方已证明持有这把 Key：后面的拒绝都进调用日志
		c.Set(ctxPlatformKeyID, id)
		c.Set(ctxPlatformKeyCode, keyID)

		var scopes []string
		_ = sonic.Unmarshal(scopesRaw, &scopes)
		if !containsStr(scopes, scope) {
			abortPlatform(c, 403, PlatformErrScopeDenied, "scope "+scope+" required")
			return
		}
		if rateLimit <= 0 {
			rateLimit = defaultPlatformRate
		}
		if !allowOpenAPICall(keyID, rateLimit) {
			abortPlatform(c, 429, PlatformErrRateLimited, "rate limit exceeded")
			return
		}

		go touchPlatformKey(id)
		c.Next(ctx)
	}
}

// openAPISign 开放 API 签名：hex(HMAC-SHA256(secret, timestamp + nonce + METHOD + path + query + body))。
// path 是不含查询串的完整路径（带 /api 前缀），query 是原始查询串（不含 ?）。
func openAPISign(secret, ts, nonce string, c *app.RequestContext) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts))
	mac.Write([]byte(nonce))
	mac.Write(c.Method())
	mac.Write(c.Path())
	mac.Write(c.Request.URI().QueryString())
	mac.Write(c.Request.Body())
	return hex.EncodeToString(mac.Sum(nil))
}

// resellerKeySigned 这个 key_id 是不是一把签名正确的代理商 Key。
func resellerKeySigned(ctx context.Context, c *app.RequestContext, keyID, ts, nonce, sign string) bool {
	var secret string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT secret FROM api_keys WHERE key_id = $1 AND status = 1`, keyID).Scan(&secret); err != nil {
		return false
	}
	return hmac.Equal([]byte(openAPISign(secret, ts, nonce, c)), []byte(sign))
}

// abortPlatform 平台接口的错误响应：HTTP 状态码 + 与 Smart 统一的 {code, success, message}，
// 外加机器可读的 error 标识。
func abortPlatform(c *app.RequestContext, status int, errKey, msg string) {
	c.Set(ctxPlatformError, errKey)
	c.AbortWithStatusJSON(status, map[string]any{
		"code":    status,
		"success": false,
		"error":   errKey,
		"message": msg,
	})
}

// PlatformError 供 handler 回业务错误（404 / 400）时用，格式与鉴权错误一致。
func PlatformError(c *app.RequestContext, status int, errKey, msg string) {
	abortPlatform(c, status, errKey, msg)
}

func containsStr(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

// touchPlatformKey 记最后使用时间（尽力而为，保护措施同 ApiKeyAuth 里那段）。
func touchPlatformKey(id int64) {
	defer func() {
		if r := recover(); r != nil {
			hlog.Errorf("platform api last_used 更新 panic: %v", r)
		}
	}()
	db := globals.DB
	if db == nil || db.Pool == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	_, _ = db.Pool.Exec(ctx, `UPDATE platform_api_keys SET last_used_at = NOW() WHERE id = $1`, id)
}

// ==================== 调用日志 ====================

type platformLogEntry struct {
	keyID      int64
	keyCode    string
	method     string
	path       string
	statusCode int32
	errKey     string
	durationMs int32
	clientIP   string
}

var platformLogCh = make(chan platformLogEntry, 512)

func init() { go platformLogWriter() }

func logPlatformCall(c *app.RequestContext, start time.Time) {
	v, _ := c.Get(ctxPlatformKeyID)
	id, _ := v.(int64)
	if id == 0 {
		return // 没认出是哪把 Key：不是一次有效调用，不记（同 ApiCallLog）
	}
	code, _ := c.Get(ctxPlatformKeyCode)
	keyCode, _ := code.(string)
	e, _ := c.Get(ctxPlatformError)
	errKey, _ := e.(string)
	entry := platformLogEntry{
		keyID: id, keyCode: keyCode,
		method: string(c.Method()), path: truncStr(string(c.Path()), 255),
		statusCode: int32(c.Response.StatusCode()), errKey: errKey,
		durationMs: int32(time.Since(start).Milliseconds()), clientIP: c.ClientIP(),
	}
	select {
	case platformLogCh <- entry:
	default:
		hlog.Warnf("[PLATFORM-API] 调用日志缓冲已满，丢弃一条 key=%s", keyCode)
	}
}

func platformLogWriter() {
	for e := range platformLogCh {
		func() {
			defer func() {
				if r := recover(); r != nil {
					hlog.Errorf("platform api 调用日志写入 panic: %v", r)
				}
			}()
			db := globals.DB
			if db == nil || db.Pool == nil {
				return
			}
			ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			defer cancel()
			if _, err := db.Pool.Exec(ctx, `
				INSERT INTO platform_api_call_logs (key_id, key_code, method, path, status_code, error, duration_ms, client_ip)
				VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
				e.keyID, e.keyCode, e.method, e.path, e.statusCode, e.errKey, e.durationMs, e.clientIP); err != nil {
				hlog.Warnf("[PLATFORM-API] 调用日志落库失败: %v", err)
			}
		}()
	}
}

func truncStr(s string, n int) string {
	if len(s) > n {
		return s[:n]
	}
	return s
}
