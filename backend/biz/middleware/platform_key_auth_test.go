package middleware

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
	"github.com/cloudwego/hertz/pkg/route"
)

// TestPlatformKeyAuth 平台级只读 Key 的鉴权矩阵：签名与代理商 Key 同一套算法；
// 平台 Key 按 scope 放行；代理商 Key 验签通过也只拿到 403；吊销 / 签错 401；限流 429。
//
// 需要真实 PostgreSQL（.env 的 APP_DATABASE_URL）；本机跑法：
// APP_CACHE_DRIVER=memory APP_MQ_ENABLED=false go test ./biz/middleware/ -run TestPlatformKeyAuth
func TestPlatformKeyAuth(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	pool := globals.DB.Pool
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.platform_api_keys') IS NOT NULL`).Scan(&ok); err != nil || !ok {
		t.Skip("skip: platform_api_keys 表不存在（先跑 go run ./tools/migrate）")
	}
	sfx := strconv.FormatInt(time.Now().UnixNano()%1e9, 10)

	keySeq := 0
	newKey := func(scopes string, rate int, status int) (int64, string, string) {
		keySeq++
		kid, sec := "pk_test"+sfx+"_"+strconv.Itoa(keySeq), "secret-"+sfx+strconv.Itoa(keySeq)
		var id int64
		if err := pool.QueryRow(ctx, `INSERT INTO platform_api_keys (key_id, secret, name, scopes, rate_limit, status)
			VALUES ($1, $2, 'test', $3::jsonb, $4, $5) RETURNING id`, kid, sec, scopes, rate, status).Scan(&id); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			_, _ = pool.Exec(ctx, `DELETE FROM platform_api_call_logs WHERE key_id = $1`, id)
			_, _ = pool.Exec(ctx, `DELETE FROM platform_api_keys WHERE id = $1`, id)
		})
		return id, kid, sec
	}
	fullID, fullKey, fullSec := newKey(`["channel:read","stats:read"]`, 0, 1)
	_, chanKey, chanSec := newKey(`["channel:read"]`, 0, 1)
	_, revKey, revSec := newKey(`["channel:read","stats:read"]`, 0, 2)
	_, slowKey, slowSec := newKey(`["stats:read","channel:read"]`, 2, 1)

	// 一把代理商 Key（api_keys 不校验租户外键，这里直接塞一行即可）
	resKey, resSec := "ak_test"+sfx, "reseller-"+sfx
	if _, err := pool.Exec(ctx, `INSERT INTO api_keys (tenant_id, key_id, secret, name) VALUES (0, $1, $2, 't')`, resKey, resSec); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM api_keys WHERE key_id = $1`, resKey) })

	router := route.NewEngine(config.NewOptions([]config.Option{}))
	okHandler := func(_ context.Context, c *app.RequestContext) { c.String(consts.StatusOK, "ok") }
	router.GET("/api/open/v1/channel-codes", PlatformKeyAuth(ScopeChannelRead), okHandler)
	router.GET("/api/open/v1/channel-codes/:code/stats", PlatformKeyAuth(ScopeStatsRead), okHandler)

	n := 0
	call := func(key, secret, path, query string, tweak func(ts, nonce, sign *string)) (int, string) {
		n++
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := fmt.Sprintf("nonce-%s-%04d-abcdef", sfx, n)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + nonce + "GET" + path + query))
		sign := hex.EncodeToString(mac.Sum(nil))
		if tweak != nil {
			tweak(&ts, &nonce, &sign)
		}
		url := path
		if query != "" {
			url += "?" + query
		}
		w := ut.PerformRequest(router, consts.MethodGet, url, nil,
			ut.Header{Key: "X-Api-Key", Value: key}, ut.Header{Key: "X-Timestamp", Value: ts},
			ut.Header{Key: "X-Nonce", Value: nonce}, ut.Header{Key: "X-Api-Sign", Value: sign})
		var body struct {
			Error string `json:"error"`
		}
		_ = sonic.Unmarshal(w.Result().Body(), &body)
		return w.Result().StatusCode(), body.Error
	}

	stats := "/api/open/v1/channel-codes/DYPL/stats"
	cases := []struct {
		name        string
		key, sec    string
		path, query string
		tweak       func(ts, nonce, sign *string)
		status      int
		errKey      string
	}{
		{"平台 Key 带查询串", fullKey, fullSec, stats, "from=2026-11-01&to=2026-11-24", nil, 200, ""},
		{"平台 Key 列表", fullKey, fullSec, "/api/open/v1/channel-codes", "", nil, 200, ""},
		{"缺 stats:read", chanKey, chanSec, stats, "", nil, 403, PlatformErrScopeDenied},
		{"代理商 Key 签名正确", resKey, resSec, stats, "", nil, 403, PlatformErrScopeDenied},
		{"代理商 Key 签名错", resKey, "wrong", stats, "", nil, 401, PlatformErrInvalidKey},
		{"已吊销", revKey, revSec, stats, "", nil, 401, PlatformErrInvalidKey},
		{"签名错", fullKey, "wrong", stats, "", nil, 401, PlatformErrInvalidKey},
		{"不存在的 Key", "pk_nope" + sfx, "x", stats, "", nil, 401, PlatformErrInvalidKey},
		{"时间戳过期", fullKey, fullSec, stats, "", func(ts, _, _ *string) {
			*ts = strconv.FormatInt(time.Now().Unix()-600, 10)
		}, 401, PlatformErrInvalidKey},
		{"签名没带 query", fullKey, fullSec, stats, "from=2026-11-01", func(ts, nonce, sign *string) {
			mac := hmac.New(sha256.New, []byte(fullSec))
			mac.Write([]byte(*ts + *nonce + "GET" + stats))
			*sign = hex.EncodeToString(mac.Sum(nil))
		}, 401, PlatformErrInvalidKey},
	}
	for _, c := range cases {
		st, ek := call(c.key, c.sec, c.path, c.query, c.tweak)
		if st != c.status || ek != c.errKey {
			t.Errorf("%s: HTTP %d error=%q, want %d %q", c.name, st, ek, c.status, c.errKey)
		}
	}

	// 重放同一个 nonce：第二次 401
	fixedTs := strconv.FormatInt(time.Now().Unix(), 10)
	fixedNonce := "replay-" + sfx + "-0123456789"
	replay := func(_ *string, nonce, sign *string) {
		*nonce = fixedNonce
		mac := hmac.New(sha256.New, []byte(fullSec))
		mac.Write([]byte(fixedTs + fixedNonce + "GET" + stats))
		*sign = hex.EncodeToString(mac.Sum(nil))
	}
	withTs := func(ts, nonce, sign *string) { *ts = fixedTs; replay(ts, nonce, sign) }
	if st, _ := call(fullKey, fullSec, stats, "", withTs); st != 200 {
		t.Fatalf("第一次应放行, HTTP %d", st)
	}
	if st, ek := call(fullKey, fullSec, stats, "", withTs); st != 401 || ek != PlatformErrInvalidKey {
		t.Fatalf("重放应 401, HTTP %d %q", st, ek)
	}

	// 限流：每分钟 2 次，第三次 429
	for i := 0; i < 2; i++ {
		if st, _ := call(slowKey, slowSec, stats, "", nil); st != 200 {
			t.Fatalf("限流前第 %d 次应放行, HTTP %d", i+1, st)
		}
	}
	if st, ek := call(slowKey, slowSec, stats, "", nil); st != 429 || ek != PlatformErrRateLimited {
		t.Fatalf("超限应 429 rate_limited, HTTP %d %q", st, ek)
	}

	// 调用日志：验签通过、认出 Key 的调用都记（两次成功 + 重放的第一次 = 3 条；异步落库，等一会儿）
	deadline := time.Now().Add(3 * time.Second)
	var logged int
	for time.Now().Before(deadline) {
		_ = pool.QueryRow(ctx, `SELECT COUNT(*) FROM platform_api_call_logs WHERE key_id = $1`, fullID).Scan(&logged)
		if logged >= 3 {
			break
		}
		time.Sleep(100 * time.Millisecond)
	}
	if logged < 3 {
		t.Fatalf("平台 Key 的调用应写日志, 实际 %d 条", logged)
	}
}
