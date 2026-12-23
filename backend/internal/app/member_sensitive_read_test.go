package app

import (
	"context"
	"encoding/base64"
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

// authz-07 / exec-04：开机口令、域名转移码读出来就等于拿到机器 / 域名，
// 只读和财务子账号不能看；所有者和管理员子账号照常能看，其它只读页面不受影响。
func TestMemberCannotReadCredentials(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	h := newAppServer(t)
	ctx := context.Background()
	pool := globals.DB.Pool
	sfx := fmt.Sprint(time.Now().UnixNano())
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
	const password = "Root-Plain-9x"
	owner, ownerTok := login("cred_owner")
	tenant := insert(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, 'cred', 1, 1)`, owner)
	cat := insert(`INSERT INTO product_categories (name, code, status, sort_order) VALUES ($1, $1, 1, 0)`, "c_"+sfx)
	rt := insert(`INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ($1, $1, 'manual', 1)`, "r_"+sfx)
	product := insert(`INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, '云主机', $3, '["prepaid"]'::jsonb, 1)`, cat, rt, "p_"+sfx)
	si := insert(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type, billing_cycle, current_price, expires_at, identifier)
		VALUES ($1, $2, 'vm', '{}'::jsonb, 1, 'prepaid', 'monthly', 100, NOW() + interval '20 days', $3)`, tenant, product, "INS"+sfx)
	enc, err := globals.RealKycCipher.Encrypt([]byte(password))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO service_instance_hosts (service_instance_id, provisioner, main_ip, port, username, password_enc, power_status, provision_status)
		VALUES ($1, 'manual', '203.0.113.9', 22, 'root', $2, 'on', 'active')`, si, base64.StdEncoding.EncodeToString(enc)); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		for _, q := range []struct {
			sql string
			arg any
		}{
			{`DELETE FROM service_instance_hosts WHERE service_instance_id = $1`, si},
			{`DELETE FROM instance_action_logs WHERE service_instance_id = $1`, si},
			{`DELETE FROM service_instances WHERE id = $1`, si},
			{`DELETE FROM products WHERE id = $1`, product},
			{`DELETE FROM cloud_resource_types WHERE id = $1`, rt},
			{`DELETE FROM product_categories WHERE id = $1`, cat},
			{`DELETE FROM tenant_members WHERE tenant_id = $1`, tenant},
			{`DELETE FROM tenants WHERE id = $1`, tenant},
			{`DELETE FROM users WHERE id = ANY($1)`, users},
		} {
			if _, err := pool.Exec(ctx, q.sql, q.arg); err != nil {
				t.Logf("清理: %s: %v", q.sql, err)
			}
		}
	})

	get := func(tok, path string) (code int, body string) {
		w := ut.PerformRequest(h.Engine, "GET", path, nil, ut.Header{Key: "Authorization", Value: "Bearer " + tok}).Result()
		var m struct {
			Code int `json:"code"`
		}
		_ = sonic.Unmarshal(w.Body(), &m)
		return m.Code, string(w.Body())
	}
	const forbidden = 68101
	vm := fmt.Sprintf("/api/v1/service-instances/%d", si)
	for _, role := range []string{"owner", "admin", "finance", "readonly"} {
		t.Run(role, func(t *testing.T) {
			tok := ownerTok
			if role != "owner" {
				var uid int64
				uid, tok = login("cred_" + role)
				insert(`INSERT INTO tenant_members (tenant_id, user_id, role, created_by) VALUES ($1, $2, $3, $4)`, tenant, uid, role, owner)
			}
			manager := role == "owner" || role == "admin"
			code, body := get(tok, vm+"/credentials")
			if strings.Contains(body, password) != manager || (code == forbidden) == manager {
				t.Errorf("开机口令：能看到应为 %v，返回 %s", manager, body)
			}
			// 域名不存在：能看的人拿到的是「域名不存在」，不是「权限不足」
			if code, body := get(tok, "/api/v1/domains/999999999/auth-code"); (code == forbidden) == manager || code == 0 {
				t.Errorf("域名转移码：能看应为 %v，返回 %s", manager, body)
			}
			for _, p := range []string{vm, vm + "/host", "/api/v1/domains"} {
				if code, body := get(tok, p); code == forbidden || code == 0 {
					t.Errorf("%s 应照常能看: %s", p, body)
				} else if !manager && strings.Contains(body, password) {
					t.Errorf("%s 带出了开机口令", p)
				}
			}
		})
	}
}
