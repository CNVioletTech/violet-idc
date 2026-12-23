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
	"github.com/cloudwego/hertz/pkg/route"
)

// authz-05：客户账号被禁用 / 锁定 / 注销后，他的开放接口密钥也不能用；
// 口径和网站登录一致，老账号的 0（未指定）、2（未激活）照常能用，重新启用后恢复。
func TestApiKeyAuth_FollowsOwnerStatus(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := strconv.FormatInt(time.Now().UnixNano(), 10)
	insert := func(sql string, args ...any) (id int64) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql+" RETURNING id", args...).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	uid := insert(`INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2)`, "akowner_"+sfx)
	tid := insert(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'akowner', 1, 1)`, uid)
	insert(`INSERT INTO resellers (reseller_no, tenant_id, status) VALUES ($1, $2, 2)`, "RK"+sfx, tid)
	key, secret := "ak_owner"+sfx, "secret-"+sfx
	insert(`INSERT INTO api_keys (tenant_id, key_id, secret, name) VALUES ($1, $2, $3, 't')`, tid, key, secret)
	t.Cleanup(func() {
		bg := context.Background()
		for _, q := range []string{`DELETE FROM api_keys WHERE tenant_id = $1`, `DELETE FROM resellers WHERE tenant_id = $1`, `DELETE FROM tenants WHERE id = $1`} {
			_, _ = pool.Exec(bg, q, tid)
		}
		_, _ = pool.Exec(bg, `DELETE FROM users WHERE id = $1`, uid)
	})

	r := route.NewEngine(config.NewOptions(nil))
	r.GET("/api/open/v1/orders", ApiKeyAuth(), func(_ context.Context, c *app.RequestContext) { c.String(200, "ok") })
	n := 0
	call := func(sec string) (int, string) {
		n++
		ts, nonce := strconv.FormatInt(time.Now().Unix(), 10), fmt.Sprintf("nonce-%s-%04d", sfx, n)
		mac := hmac.New(sha256.New, []byte(sec))
		mac.Write([]byte(ts + nonce + "GET" + "/api/open/v1/orders"))
		w := ut.PerformRequest(r, "GET", "/api/open/v1/orders", nil,
			ut.Header{Key: "X-Api-Key", Value: key}, ut.Header{Key: "X-Timestamp", Value: ts}, ut.Header{Key: "X-Nonce", Value: nonce},
			ut.Header{Key: "X-Api-Sign", Value: hex.EncodeToString(mac.Sum(nil))})
		var m struct {
			Message string `json:"message"`
		}
		_ = sonic.Unmarshal(w.Body.Bytes(), &m)
		return w.Code, m.Message
	}
	for _, tc := range []struct {
		name, set string
		want      int
	}{
		{"正常", `status = 1`, 200},
		{"已禁用", `status = 3`, 401},
		{"重新启用", `status = 1`, 200},
		{"已锁定", `status = 4`, 401},
		{"老账号没填状态", `status = 0`, 200},
		{"未激活", `status = 2`, 200},
		{"已注销", `status = 1, deleted_at = NOW()`, 401},
	} {
		if _, err := pool.Exec(ctx, `UPDATE users SET `+tc.set+` WHERE id = $1`, uid); err != nil {
			t.Fatal(err)
		}
		if got, msg := call(secret); got != tc.want {
			t.Errorf("%s：HTTP %d %s，应为 %d", tc.name, got, msg, tc.want)
		}
	}
	// 没证明自己有这把密钥的人，看不出账号是不是被禁用了
	if _, msg := call("wrong"); msg != "signature mismatch" {
		t.Errorf("签名不对应回 signature mismatch，得到 %q", msg)
	}
}
