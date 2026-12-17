package app

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strconv"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/cloudwego/hertz/pkg/protocol/consts"
)

// TestOpenChannelAPIContract 平台级只读接口对外的契约（对接方照这个解析）：
// 路径、签名（path 带 /api 前缀、query 原样参与签名）、响应字段、金额格式、错误格式。
// 需要真实 PostgreSQL；本机：APP_CACHE_DRIVER=memory APP_MQ_ENABLED=false go test ./internal/app/ -run TestOpenChannelAPIContract
func TestOpenChannelAPIContract(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	defer globals.Close()
	ctx := context.Background()
	pool := globals.DB.Pool
	var ok bool
	if err := pool.QueryRow(ctx, `SELECT to_regclass('public.channel_bindings') IS NOT NULL`).Scan(&ok); err != nil || !ok {
		t.Skip("skip: 渠道表不存在（先跑 go run ./tools/migrate）")
	}

	prevCfg := globals.Cfg
	cfg := *prevCfg
	cfg.Security.JWT.Secret = "contract-test-secret"
	cfg.Security.JWT.AdminSecret = "contract-test-admin-secret"
	cfg.Security.JWT.AccessTokenTTL = time.Hour
	cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
	globals.Cfg = &cfg
	t.Cleanup(func() { globals.Cfg = prevCfg })
	if err := middleware.InitJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatal(err)
	}
	h := server.New()
	registerChannelRoutes(h)

	sfx := strconv.FormatInt(time.Now().UnixNano()%1e9, 10)
	code := "DYCT" + sfx
	exec := func(sql string, args ...any) int64 {
		t.Helper()
		var id int64
		if err := pool.QueryRow(ctx, sql, args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	chID := exec(`INSERT INTO channel_codes (code, name, coupon_template_id) VALUES ($1, '抖音评论', 0) RETURNING id`, code)
	uid := exec(`INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, "ct_"+sfx)
	tid := exec(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, "ct_"+sfx)
	exec(`INSERT INTO channel_bindings (tenant_id, channel_code_id, code, source, created_at)
		VALUES ($1, $2, $3, 'order', NOW() - INTERVAL '1 hour') RETURNING id`, tid, chID, code)
	oid := exec(`INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, paid_amount, paid_at)
		VALUES ($1, $2, 'new', 1, 123.45, 123.45, 123.45, NOW()) RETURNING id`, tid, "CT"+sfx)
	keyID, secret := "pk_ct"+sfx, "ct-secret-"+sfx
	kid := exec(`INSERT INTO platform_api_keys (key_id, secret, name, scopes) VALUES ($1, $2, 'ct', '["channel:read","stats:read"]') RETURNING id`, keyID, secret)
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM platform_api_call_logs WHERE key_id = $1`, `DELETE FROM platform_api_keys WHERE id = $1`,
		} {
			_, _ = pool.Exec(ctx, q, kid)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM orders WHERE id = $1`, oid)
		_, _ = pool.Exec(ctx, `DELETE FROM channel_bindings WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM channel_codes WHERE id = $1`, chID)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})

	n := 0
	get := func(path, query string) (int, map[string]any) {
		n++
		ts := strconv.FormatInt(time.Now().Unix(), 10)
		nonce := fmt.Sprintf("contract-%s-%04d", sfx, n)
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + nonce + "GET" + path + query)) // path 带 /api 前缀；GET 没有 body
		url := path
		if query != "" {
			url += "?" + query
		}
		w := ut.PerformRequest(h.Engine, consts.MethodGet, url, nil,
			ut.Header{Key: "X-Api-Key", Value: keyID}, ut.Header{Key: "X-Timestamp", Value: ts},
			ut.Header{Key: "X-Nonce", Value: nonce},
			ut.Header{Key: "X-Api-Sign", Value: hex.EncodeToString(mac.Sum(nil))})
		var body map[string]any
		if err := sonic.Unmarshal(w.Result().Body(), &body); err != nil {
			t.Fatalf("%s 响应不是 JSON: %s", path, w.Result().Body())
		}
		return w.Result().StatusCode(), body
	}

	// 列表
	st, body := get("/api/open/v1/channel-codes", "")
	if st != 200 || body["success"] != true {
		t.Fatalf("列表 HTTP %d %v", st, body)
	}
	found := false
	for _, it := range body["data"].(map[string]any)["list"].([]any) {
		m := it.(map[string]any)
		if m["code"] == code {
			found = true
			if m["name"] != "抖音评论" || m["status"] != float64(1) || m["coupon_template_id"] != float64(0) {
				t.Fatalf("列表字段 %v", m)
			}
			if _, has := m["remark"]; has {
				t.Fatal("开放接口不应返回备注")
			}
		}
	}
	if !found {
		t.Fatal("列表里没有新建的码")
	}

	// 统计：小写码也认；今天的数据
	today := time.Now().In(time.FixedZone("CST", 8*3600)).Format("2006-01-02")
	st, body = get("/api/open/v1/channel-codes/"+lower(code)+"/stats", "from="+today+"&to="+today)
	if st != 200 {
		t.Fatalf("统计 HTTP %d %v", st, body)
	}
	d := body["data"].(map[string]any)
	tot := d["totals"].(map[string]any)
	if d["code"] != code || d["timezone"] != "Asia/Shanghai" || d["from"] != today ||
		tot["bound"] != float64(1) || tot["paid_tenants"] != float64(1) || tot["orders"] != float64(1) || tot["amount"] != "123.45" {
		t.Fatalf("统计 = %v", d)
	}
	daily := d["daily"].([]any)
	if len(daily) != 1 || daily[0].(map[string]any)["amount"] != "123.45" {
		t.Fatalf("daily = %v", daily)
	}

	// 错误格式：HTTP 状态 + error 标识
	if st, body = get("/api/open/v1/channel-codes/NOPE"+sfx+"/stats", ""); st != 404 || body["error"] != "channel_code_not_found" {
		t.Fatalf("不存在的码 HTTP %d %v", st, body)
	}
	if st, body = get("/api/open/v1/channel-codes/"+code+"/stats", "from=2026-01-01&to=2026-12-31"); st != 400 || body["error"] != "invalid_date_range" {
		t.Fatalf("超 90 天 HTTP %d %v", st, body)
	}
}

func lower(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 32
		}
	}
	return string(b)
}
