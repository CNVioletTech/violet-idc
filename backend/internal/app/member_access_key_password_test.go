package app

// 只读 / 财务子账号自己建一把「只读」访问密钥，走开放接口也看不到开机口令（#124 authz-07，复核补）。
// 口令、密钥都是测试里现造的。

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/ut"
)

func TestAccessKey_MemberCannotReadPassword(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: %v", err)
	}
	t.Cleanup(globals.Close)
	h := newAppServer(t)
	ctx, pool, sfx := context.Background(), globals.DB.Pool, fmt.Sprint(time.Now().UnixNano())
	insert := func(sql string, args ...any) (id int64) {
		t.Helper()
		if err := pool.QueryRow(ctx, sql+" RETURNING id", args...).Scan(&id); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return id
	}
	var users []int64
	login := func(name string) (int64, string) {
		name += "_" + sfx
		id := insert(`INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2)`, name)
		users = append(users, id)
		tok, _, err := middleware.GenerateToken(&entity.User{Id: id, Username: name})
		if err != nil {
			t.Fatal(err)
		}
		return id, tok
	}
	const password = "Root-Fake-7k"
	owner, _ := login("rvm_owner")
	tenant := insert(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'rvm', 1, 1)`, owner)
	cat := insert(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0)`, "c_"+sfx)
	rt := insert(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1)`, "r_"+sfx)
	product := insert(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, '云主机', $3, '["prepaid"]'::jsonb, 1)`, cat, rt, "p_"+sfx)
	enc, err := globals.RealKycCipher.Encrypt([]byte(password))
	if err != nil {
		t.Fatal(err)
	}
	extra, _ := sonic.MarshalString(map[string]any{"access": map[string]any{"username": "root", "password_enc": base64.StdEncoding.EncodeToString(enc)}})
	si := insert(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price, expires_at, identifier, extra)
		VALUES ($1, $2, 'vm', '{}'::jsonb, 1, 'prepaid', 'monthly', 100, NOW() + interval '20 days', $3, $4::jsonb)`, tenant, product, "INS"+sfx, extra)
	t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM api_call_logs WHERE tenant_id = $1`, `DELETE FROM api_key_policies WHERE tenant_id = $1`, `DELETE FROM api_keys WHERE tenant_id = $1`,
			`DELETE FROM tenant_audit_logs WHERE tenant_id = $1`, `DELETE FROM service_instances WHERE tenant_id = $1`, `DELETE FROM tenant_members WHERE tenant_id = $1`,
		} {
			_, _ = pool.Exec(ctx, q, tenant)
		}
		_, _ = pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, product)
		_, _ = pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, rt)
		_, _ = pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, cat)
		_, _ = pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenant)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = ANY($1)`, users)
	})
	web := func(tok, method, path, body string) string {
		w := ut.PerformRequest(h.Engine, method, path, &ut.Body{Body: strings.NewReader(body), Len: len(body)},
			ut.Header{Key: "Content-Type", Value: "application/json"}, ut.Header{Key: "Authorization", Value: "Bearer " + tok}).Result()
		return string(w.Body())
	}
	signed := func(keyID, secret, path string) (int, string) {
		b := make([]byte, 16)
		_, _ = rand.Read(b)
		n, ts := hex.EncodeToString(b), fmt.Sprint(time.Now().Unix())
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write([]byte(ts + n + "GET" + path))
		w := ut.PerformRequest(h.Engine, "GET", path, &ut.Body{Body: bytes.NewReader(nil)}, ut.Header{Key: "X-Api-Key", Value: keyID}, ut.Header{Key: "X-Timestamp", Value: ts},
			ut.Header{Key: "X-Nonce", Value: n}, ut.Header{Key: "X-Api-Sign", Value: hex.EncodeToString(mac.Sum(nil))}).Result()
		return w.StatusCode(), string(w.Body())
	}
	for _, role := range []string{"readonly", "finance"} {
		t.Run(role, func(t *testing.T) {
			uid, tok := login("rvm_" + role)
			insert(`INSERT INTO tenant_members (tenant_id, user_id, role, created_by) VALUES ($1, $2, $3, $4)`, tenant, uid, role, owner)
			page := web(tok, "GET", fmt.Sprintf("/api/v1/service-instances/%d", si), "")
			t.Logf("网页详情里有没有口令：%v（应为 false）", strings.Contains(page, password))
			made := web(tok, "POST", "/api/v1/access-keys", `{"remark":"rv","scopes":["read"]}`)
			var m struct {
				Code int            `json:"code"`
				Data map[string]any `json:"data"`
			}
			_ = sonic.UnmarshalString(made, &m)
			keyID, _ := m.Data["key_id"].(string)
			secret, _ := m.Data["secret"].(string)
			t.Logf("子账号自己建只读访问密钥：code=%d，拿到密钥=%v", m.Code, keyID != "" && secret != "")
			if keyID == "" {
				t.Fatalf("没建成：%s", made)
			}
			st, body := signed(keyID, secret, fmt.Sprintf("/api/open/v1/instances/%d", si))
			has := strings.Contains(body, password)
			t.Logf("开放接口实例详情 HTTP %d，带出开机口令=%v", st, has)
			if has {
				t.Errorf("%s 子账号用自己建的只读访问密钥，从开放接口拿到了开机口令", role)
			}
		})
	}
}
