package accesskey_service

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"strconv"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/config"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/route"
)

// 走真实的 ApiKeyAuth 链（验签 → 防重放 → 限流 → 本包的 Guard），
// 路由模板与生产一致、handler 换成桩：只验"放不放行"，不依赖下游业务。
func openEngine() *route.Engine {
	Install()
	r := route.NewEngine(config.NewOptions(nil))
	ok := func(ctx context.Context, c *app.RequestContext) {
		c.JSON(200, map[string]any{"code": code.Success, "tenant_id": middleware.TenantIDFromRequest(c)})
	}
	g := r.Group("/api/open/v1", middleware.ApiKeyAuth(), middleware.TenantResolver())
	g.GET("/orders", ok)
	g.POST("/orders", ok)
	g.POST("/orders/:id/pay", ok)
	g.POST("/pricing/calculate", ok)
	g.GET("/instances/:id", ok)
	g.DELETE("/instances/:id", ok)
	g.POST("/instances/:id/renew", ok)
	g.POST("/instances/:id/power", ok)
	g.POST("/instances/:id/something-new", ok)
	return r
}

func nonce() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// call 签名并发出一次开放 API 请求，返回 HTTP 状态码与 message。
func call(r *route.Engine, keyID, secret, method, path, query, body, ip string) (int, string) {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	n := nonce()
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + n + method + path + query + body))
	sign := hex.EncodeToString(mac.Sum(nil))
	url := path
	if query != "" {
		url += "?" + query
	}
	var b *ut.Body
	if body != "" {
		b = &ut.Body{Body: bytes.NewReader([]byte(body)), Len: len(body)}
	}
	w := ut.PerformRequest(r, method, url, b,
		ut.Header{Key: "Content-Type", Value: "application/json"},
		ut.Header{Key: "X-Api-Key", Value: keyID},
		ut.Header{Key: "X-Timestamp", Value: ts},
		ut.Header{Key: "X-Nonce", Value: n},
		ut.Header{Key: "X-Api-Sign", Value: sign},
		ut.Header{Key: "X-Forwarded-For", Value: ip},
	)
	resp := w.Result()
	msg := ""
	if s := string(resp.Body()); strings.Contains(s, `"message"`) {
		msg = s
	}
	return resp.StatusCode(), msg
}

func TestOpenAPIGuardScopesAndIP(t *testing.T) {
	fx := setupAK(t)
	defer fx.cleanup()
	ctx := context.Background()
	r := openEngine()
	const ip = "198.51.100.20"

	mk := func(a Actor, scopes []string, ips []string) *SecretView {
		t.Helper()
		k, ret := Create(ctx, a, CreateReq{Scopes: scopes, IpWhitelist: ips})
		if ret != code.Success {
			t.Fatalf("create key %v: %d", scopes, ret)
		}
		return k
	}
	readKey := mk(fx.owner(), nil, nil)
	manageKey := mk(fx.owner(), []string{"manage"}, nil)
	tradeKey := mk(fx.owner(), []string{"trade"}, nil)
	fullKey := mk(fx.owner(), []string{"manage", "trade"}, []string{"198.51.100.0/24"})

	expect := func(name string, k *SecretView, method, path, body string, from string, want int) {
		t.Helper()
		got, msg := call(r, k.KeyId, k.Secret, method, path, "", body, from)
		if got != want {
			t.Fatalf("%s: %s %s from %s → %d (%s), want %d", name, method, path, from, got, msg, want)
		}
	}
	// 只读：查询放行，下单 / 支付 / 退订 / 开关机都拒
	expect("read GET", readKey, "GET", "/api/open/v1/orders", "", ip, 200)
	expect("read calc", readKey, "POST", "/api/open/v1/pricing/calculate", `{}`, ip, 200)
	expect("read order", readKey, "POST", "/api/open/v1/orders", `{}`, ip, 403)
	expect("read pay", readKey, "POST", "/api/open/v1/orders/1/pay", `{}`, ip, 403)
	expect("read delete", readKey, "DELETE", "/api/open/v1/instances/1", "", ip, 403)
	expect("read power", readKey, "POST", "/api/open/v1/instances/1/power", `{}`, ip, 403)
	// 管理资源：能开关机，不能交易
	expect("manage power", manageKey, "POST", "/api/open/v1/instances/1/power", `{}`, ip, 200)
	expect("manage order", manageKey, "POST", "/api/open/v1/orders", `{}`, ip, 403)
	expect("manage renew", manageKey, "POST", "/api/open/v1/instances/1/renew", `{}`, ip, 403)
	// 交易：能下单续费，不能开关机（两项互不包含）
	expect("trade order", tradeKey, "POST", "/api/open/v1/orders", `{}`, ip, 200)
	expect("trade renew", tradeKey, "POST", "/api/open/v1/instances/1/renew", `{}`, ip, 200)
	expect("trade power", tradeKey, "POST", "/api/open/v1/instances/1/power", `{}`, ip, 403)
	// 未登记的写接口要 manage + trade
	expect("trade unknown", tradeKey, "POST", "/api/open/v1/instances/1/something-new", `{}`, ip, 403)
	expect("manage unknown", manageKey, "POST", "/api/open/v1/instances/1/something-new", `{}`, ip, 403)
	expect("full unknown", fullKey, "POST", "/api/open/v1/instances/1/something-new", `{}`, ip, 200)
	// 来源 IP
	expect("full in cidr", fullKey, "POST", "/api/open/v1/orders", `{}`, "198.51.100.99", 200)
	expect("full outside cidr", fullKey, "GET", "/api/open/v1/orders", "", "203.0.113.5", 403)

	// 停用的密钥直接 401；签名不对 401
	if _, ret := SetEnabled(ctx, fx.owner(), readKey.Id, false); ret != code.Success {
		t.Fatalf("disable: %d", ret)
	}
	expect("disabled", readKey, "GET", "/api/open/v1/orders", "", ip, 401)
	if got, _ := call(r, tradeKey.KeyId, "wrong-secret", "GET", "/api/open/v1/orders", "", "", ip); got != 401 {
		t.Fatalf("bad signature: %d", got)
	}
	// 重置后旧 secret 立即失效
	reset, _ := ResetSecret(ctx, fx.owner(), tradeKey.Id)
	expect("old secret after reset", tradeKey, "GET", "/api/open/v1/orders", "", ip, 401)
	expect("new secret after reset", reset, "GET", "/api/open/v1/orders", "", ip, 200)
}

func TestOpenAPIGuardCreatorRoleAndLegacyKeys(t *testing.T) {
	fx := setupAK(t)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool
	r := openEngine()
	const ip = "198.51.100.30"

	// 管理员子账号建的交易密钥：他被降成只读后，密钥跟着只剩只读；被移出团队后密钥失效
	k, ret := Create(ctx, fx.admin(), CreateReq{Scopes: []string{"trade"}})
	if ret != code.Success {
		t.Fatalf("admin member create: %d", ret)
	}
	if got, msg := call(r, k.KeyId, k.Secret, "POST", "/api/open/v1/orders", "", `{}`, ip); got != 200 {
		t.Fatalf("admin member trade key: %d %s", got, msg)
	}
	if _, err := pool.Exec(ctx, `UPDATE tenant_members SET role = 'readonly' WHERE user_id = $1`, fx.admin1); err != nil {
		t.Fatal(err)
	}
	if got, _ := call(r, k.KeyId, k.Secret, "POST", "/api/open/v1/orders", "", `{}`, ip); got != 403 {
		t.Fatalf("downgraded creator must lose trade, got %d", got)
	}
	if got, _ := call(r, k.KeyId, k.Secret, "GET", "/api/open/v1/orders", "", "", ip); got != 200 {
		t.Fatalf("downgraded creator keeps read, got %d", got)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM tenant_members WHERE user_id = $1`, fx.admin1); err != nil {
		t.Fatal(err)
	}
	if got, _ := call(r, k.KeyId, k.Secret, "GET", "/api/open/v1/orders", "", "", ip); got != 401 {
		t.Fatalf("removed creator → key invalid, got %d", got)
	}

	// 没有策略行的老密钥：非代理商租户 401；已审核代理商照旧全权限
	legacy := func(tenantID int64, tag string) (string, string) {
		keyID, secret := "ak_t_"+tag+"_"+strconv.FormatInt(tenantID, 10), "legacy-secret-"+tag
		if _, err := pool.Exec(ctx, `INSERT INTO api_keys (tenant_id, key_id, secret, name) VALUES ($1, $2, $3, 'legacy')`,
			tenantID, keyID, secret); err != nil {
			t.Fatal(err)
		}
		return keyID, secret
	}
	kid, sec := legacy(fx.t1, "plain")
	if got, _ := call(r, kid, sec, "GET", "/api/open/v1/orders", "", "", ip); got != 401 {
		t.Fatalf("legacy key of non-reseller must be rejected, got %d", got)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO resellers (reseller_no, tenant_id, status, company_info) VALUES ($1, $2, 2, '{}'::jsonb)`,
		"RS_T_"+strconv.FormatInt(fx.t2, 10), fx.t2); err != nil {
		t.Fatal(err)
	}
	rid, rsec := legacy(fx.t2, "reseller")
	if got, msg := call(r, rid, rsec, "POST", "/api/open/v1/orders", "", `{}`, "203.0.113.9"); got != 200 {
		t.Fatalf("reseller legacy key keeps full access, got %d %s", got, msg)
	}
	var rk int64
	_ = pool.QueryRow(ctx, `SELECT id FROM api_keys WHERE key_id = $1`, rid).Scan(&rk)
	if RestrictedForSupply(ctx, rk) {
		t.Fatal("reseller legacy key must not be restricted for zjmf")
	}
	ro, _ := Create(ctx, fx.other(), CreateReq{})
	if !RestrictedForSupply(ctx, ro.Id) {
		t.Fatal("read-only access key must be restricted for zjmf")
	}
	full, _ := Create(ctx, fx.other(), CreateReq{Scopes: []string{"manage", "trade"}})
	if RestrictedForSupply(ctx, full.Id) {
		t.Fatal("full-scope, no-IP access key may be used for zjmf")
	}
	limited, _ := Create(ctx, fx.other(), CreateReq{Scopes: []string{"manage", "trade"}, IpWhitelist: []string{"198.51.100.1"}})
	if !RestrictedForSupply(ctx, limited.Id) {
		t.Fatal("ip-limited access key must be restricted for zjmf")
	}
}

// 模块关闭 / 商业版剔除（没装策略钩子）时：控制台密钥（ck_）一律拒绝，哪怕属于代理商——
// 它的范围和来源 IP 限制没人校验了，不能退回代理商密钥的全权限口径。代理商老密钥照旧可用。
func TestOpenAPIWithoutPolicyHook(t *testing.T) {
	fx := setupAK(t)
	defer fx.cleanup()
	ctx := context.Background()
	pool := globals.DB.Pool
	r := openEngine() // 先装上建引擎
	if _, err := pool.Exec(ctx, `INSERT INTO resellers (reseller_no, tenant_id, status, company_info) VALUES ($1, $2, 2, '{}'::jsonb)`,
		"RS_T_NH_"+strconv.FormatInt(fx.t1, 10), fx.t1); err != nil {
		t.Fatal(err)
	}
	ro, _ := Create(ctx, fx.owner(), CreateReq{})
	if !strings.HasPrefix(ro.KeyId, middleware.ConsoleKeyPrefix) {
		t.Fatalf("console key prefix: %s", ro.KeyId)
	}
	legacyID, legacySecret := "ak_t_nh_"+strconv.FormatInt(fx.t1, 10), "legacy-secret-nh"
	if _, err := pool.Exec(ctx, `INSERT INTO api_keys (tenant_id, key_id, secret, name) VALUES ($1, $2, $3, 'legacy')`, fx.t1, legacyID, legacySecret); err != nil {
		t.Fatal(err)
	}
	middleware.SetOpenAPIKeyPolicy(nil, nil)
	defer Install()
	if got, _ := call(r, ro.KeyId, ro.Secret, "POST", "/api/open/v1/orders", "", `{}`, "198.51.100.1"); got != 401 {
		t.Fatalf("console key without hook must be rejected, got %d", got)
	}
	if got, _ := call(r, legacyID, legacySecret, "POST", "/api/open/v1/orders", "", `{}`, "198.51.100.1"); got != 200 {
		t.Fatalf("reseller legacy key without hook, got %d", got)
	}
	if !middleware.ApiKeyRestricted(ctx, ro.Id, ro.KeyId) || middleware.ApiKeyRestricted(ctx, 1, legacyID) {
		t.Fatal("zjmf restriction without hook must go by prefix")
	}
}
