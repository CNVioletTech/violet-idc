package approval_service_test

// 审批中心的集成测试夹具：真实 PostgreSQL（APP_DATABASE_URL）+ 真实路由表（internal/app 全部内置模块，
// 管理员 JWT 与接口鉴权都走真的），连不上库或表没迁移就跳过。全部数据带随机后缀，结束时清理；
// 测试会改 approval_flows（全局配置），开始前存一份、结束时原样还原。
//
// 用外部测试包：要 import internal/app 拿路由表，而 internal/app 依赖 approval_service。

import (
	"bytes"
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/asset_service"
	iapp "Printf/backend_template/internal/app"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/app/server"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/common/ut"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

type fixture struct {
	t        *testing.T
	ctx      context.Context
	sfx      string
	h        *server.Hertz
	tenantID int64
	userID   int64
	cashID   int64
	seq      int
	docs     map[string][]int64
	clean    []string
}

var engine *server.Hertz

func setup(t *testing.T) *fixture {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: 连不上测试库: %v", err)
	}
	ctx := context.Background()
	var one int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT 1 FROM approval_progress LIMIT 1`).Scan(&one); err != nil && !strings.Contains(err.Error(), "no rows") {
		t.Skipf("skip: 审批中心的表还没迁移: %v", err)
	}
	if engine == nil {
		cfg := globals.Cfg
		if cfg.Security.JWT.Secret == "" {
			cfg.Security.JWT.Secret = "approval-test-secret-0123456789abcdef"
		}
		if cfg.Security.JWT.AdminSecret == "" {
			cfg.Security.JWT.AdminSecret = "approval-test-admin-secret-0123456789"
		}
		if cfg.Security.JWT.AccessTokenTTL <= 0 {
			cfg.Security.JWT.AccessTokenTTL = time.Hour
			cfg.Security.JWT.RefreshTokenTTL = 24 * time.Hour
		}
		if err := middleware.InitJWTMiddleware(); err != nil {
			t.Fatalf("初始化用户 JWT: %v", err)
		}
		if err := middleware.InitAdminJWTMiddleware(); err != nil {
			t.Fatalf("初始化管理员 JWT: %v", err)
		}
		hlog.SetLevel(hlog.LevelError)
		engine = server.New()
		for _, m := range iapp.BuiltinHTTPModules() {
			if m != nil && m.Enabled(cfg) {
				m.RegisterHTTP(engine)
			}
		}
	}
	f := &fixture{t: t, ctx: ctx, h: engine, sfx: fmt.Sprintf("%d", time.Now().UnixNano()%1e9), docs: map[string][]int64{}}

	// 流程配置是全局的：存一份，结束时还原
	var saved string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(jsonb_agg(to_jsonb(f)), '[]'::jsonb)::text FROM approval_flows f`).Scan(&saved)
	_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM approval_flows`)

	t.Cleanup(func() {
		for i := len(f.clean) - 1; i >= 0; i-- {
			if _, err := globals.DB.Pool.Exec(ctx, f.clean[i]); err != nil {
				t.Logf("清理失败 %s: %v", f.clean[i], err)
			}
		}
		for typ, ids := range f.docs {
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM approval_progress WHERE biz_type = $1 AND biz_id = ANY($2)`, typ, ids)
			_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM approval_records WHERE biz_type = $1 AND biz_id = ANY($2)`, typ, ids)
		}
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM approval_flows`)
		_, _ = globals.DB.Pool.Exec(ctx, `
			INSERT INTO approval_flows (biz_type, steps, allow_same_approver, updated_by, created_at, updated_at)
			SELECT x.biz_type, x.steps, x.allow_same_approver, x.updated_by, x.created_at, x.updated_at
			  FROM jsonb_to_recordset($1::jsonb) AS x(biz_type text, steps jsonb, allow_same_approver bool, updated_by bigint, created_at timestamptz, updated_at timestamptz)`, saved)
	})

	// 客户：用户 + 租户 + 现金账户（余额 1000，带一条入账流水，余额链完整）
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO users (username, password, status, permission, sex, login_fail_count, score, level, created_at, updated_at)
		VALUES ($1, 'x', 1, 2, 0, 0, 0, 0, NOW(), NOW()) RETURNING id`, "apv_u_"+f.sfx).Scan(&f.userID); err != nil {
		t.Skipf("seed user: %v", err)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM users WHERE id = %d`, f.userID))
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold, created_at, updated_at)
		VALUES ($1, $2, 1, 1, 0, 0, 0, NOW(), NOW()) RETURNING id`, f.userID, "审批测试客户"+f.sfx).Scan(&f.tenantID); err != nil {
		t.Skipf("seed tenant: %v", err)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM tenants WHERE id = %d`, f.tenantID))
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount, total_recharged, total_consumed, credit_limit, priority, status)
		VALUES ($1, 'cash', 'CNY', '现金账户', 1000, 0, 1000, 0, 0, 1, 1) RETURNING id`, f.tenantID).Scan(&f.cashID); err != nil {
		t.Skipf("seed account: %v", err)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM asset_accounts WHERE tenant_id = %d`, f.tenantID))
	f.exec(`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description)
		VALUES ($1, 'credit', 1000, 0, 1000, 'asset_account', $1, '测试初始余额')`, f.cashID)
	f.clean = append(f.clean,
		fmt.Sprintf(`DELETE FROM asset_transactions WHERE account_id = %d`, f.cashID),
		fmt.Sprintf(`DELETE FROM payments WHERE tenant_id = %d`, f.tenantID),
		fmt.Sprintf(`DELETE FROM transaction_records WHERE tenant_id = %d`, f.tenantID),
		fmt.Sprintf(`DELETE FROM refunds WHERE tenant_id = %d`, f.tenantID),
		fmt.Sprintf(`DELETE FROM withdrawals WHERE tenant_id = %d`, f.tenantID),
		fmt.Sprintf(`DELETE FROM fapiao_requests WHERE tenant_id = %d`, f.tenantID),
	)
	return f
}

func (f *fixture) exec(sql string, args ...any) {
	f.t.Helper()
	if _, err := globals.DB.Pool.Exec(f.ctx, sql, args...); err != nil {
		f.t.Fatalf("exec %s: %v", sql, err)
	}
}

func (f *fixture) scalar(sql string, args ...any) string {
	f.t.Helper()
	var s string
	if err := globals.DB.Pool.QueryRow(f.ctx, sql, args...).Scan(&s); err != nil {
		f.t.Fatalf("query %s: %v", sql, err)
	}
	return s
}

func (f *fixture) next() int { f.seq++; return f.seq }

// ---- 角色与管理员 ----

// role 新建一个角色，带上给定的接口权限点。
func (f *fixture) role(name string, authorities ...string) int64 {
	f.t.Helper()
	menu := make([]map[string]any, 0, len(authorities))
	for i, a := range authorities {
		menu = append(menu, map[string]any{"menuId": 900000 + i, "authority": a, "menuType": 1, "title": a})
	}
	raw, _ := sonic.MarshalString(menu)
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO roles (code, name, deleted, tenant_id, menu, created_at, updated_at)
		VALUES ($1, $2, false, 0, $3::jsonb, NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("apv_%s_%d", f.sfx, f.next()), name+f.sfx, raw).Scan(&id); err != nil {
		f.t.Fatalf("seed role: %v", err)
	}
	middleware.InvalidateCachedAuthorities(id)
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM roles WHERE id = %d`, id))
	// 全新空库上新建的角色可能正好拿到配置里的超管角色 ID（默认 8），那样它就成了超级管理员、
	// 权限相关的断言全错（复查人遇到过）。撞上了就再建一个。
	if globals.Cfg != nil && id == globals.Cfg.Security.SuperAdminRoleID {
		return f.role(name, authorities...)
	}
	return id
}

// admin 管理员：ID + 令牌。
type admin struct {
	id    int64
	name  string
	role  int64
	token string
}

func (f *fixture) admin(roleID int64) *admin {
	f.t.Helper()
	a := &admin{name: fmt.Sprintf("apv_admin_%s_%d", f.sfx, f.next()), role: roleID}
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO admins (username, password, status, deleted, tenant_id, role_id, created_at, updated_at)
		VALUES ($1, 'x', 1, false, 0, $2, NOW(), NOW()) RETURNING id`, a.name, roleID).Scan(&a.id); err != nil {
		f.t.Fatalf("seed admin: %v", err)
	}
	f.clean = append(f.clean, fmt.Sprintf(`DELETE FROM admins WHERE id = %d`, a.id))
	tok, _, err := middleware.GenerateAdminToken(&entity.Admin{Id: a.id, Username: a.name, RoleId: zeronull.Int8(roleID)})
	if err != nil {
		f.t.Fatalf("签发管理员令牌: %v", err)
	}
	a.token = tok
	return a
}

// customer 测试客户自己的用户令牌（调客户端接口用，复用 admin 结构只为了带令牌）。
func (f *fixture) customer() *admin {
	f.t.Helper()
	tok, _, err := middleware.GenerateToken(&entity.User{Id: f.userID, Username: "apv_u_" + f.sfx})
	if err != nil {
		f.t.Fatalf("签发用户令牌: %v", err)
	}
	return &admin{id: f.userID, token: tok}
}

// superAdmin 超级管理员（code=super_admin 的角色）。
func (f *fixture) superAdmin() *admin {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `SELECT id FROM roles WHERE code = 'super_admin' AND NOT deleted ORDER BY id LIMIT 1`).Scan(&id); err != nil {
		f.t.Skipf("库里没有超级管理员角色: %v", err)
	}
	return f.admin(id)
}

// ---- 请求 ----

type apiResp struct {
	Code    int            `json:"code"`
	Success bool           `json:"success"`
	Message string         `json:"message"`
	Data    map[string]any `json:"data"`
}

func (f *fixture) call(a *admin, method, path string, body any) apiResp {
	f.t.Helper()
	var b []byte
	if body != nil {
		b, _ = sonic.Marshal(body)
	}
	w := ut.PerformRequest(f.h.Engine, method, path, &ut.Body{Body: bytes.NewReader(b), Len: len(b)},
		ut.Header{Key: "Authorization", Value: "Bearer " + a.token},
		ut.Header{Key: "Content-Type", Value: "application/json"})
	res := w.Result()
	var r apiResp
	if err := sonic.Unmarshal(res.Body(), &r); err != nil {
		f.t.Fatalf("%s %s: HTTP %d，响应不是 JSON: %s", method, path, res.StatusCode(), res.Body())
	}
	return r
}

// ---- 单据 ----

// refund 一笔余额支付的订单 + 对它的退款申请（待审核）。退款通过会把钱原路退回现金账户。
func (f *fixture) refund(amount string) int64 {
	f.t.Helper()
	orderID := int64(9_000_000_000) + time.Now().UnixNano()%1e9
	var before, after string
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		UPDATE asset_accounts SET balance = balance - $1::numeric, total_consumed = total_consumed + $1::numeric, updated_at = NOW()
		 WHERE id = $2 RETURNING (balance + $1::numeric)::text, balance::text`, amount, f.cashID).Scan(&before, &after); err != nil {
		f.t.Fatalf("扣款: %v", err)
	}
	f.exec(`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description)
		VALUES ($1, 'debit', $2::numeric, $3::numeric, $4::numeric, 'order', $5, '测试余额支付')`, f.cashID, amount, before, after, orderID)
	var payID int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, payment_gateway, related_type, related_id, status, paid_at, created_at, updated_at)
		VALUES ($1, $2, 'pay', $3::numeric, 'balance', 'internal', 'order', $4, 1, NOW(), NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("APVP%s%d", f.sfx, f.next()), f.tenantID, amount, orderID).Scan(&payID); err != nil {
		f.t.Fatalf("支付单: %v", err)
	}
	f.exec(`INSERT INTO transaction_records (tenant_id, type, amount, payment_id, related_type, related_id, description)
		VALUES ($1, 'payment', $2::numeric, $3, 'order', $4, '测试余额支付')`, f.tenantID, amount, payID, orderID)
	rf, rc := repo.NewPaymentRepo().CreateRefund(f.ctx, &repo.CreateRefundReq{
		TenantId: f.tenantID, PaymentId: payID, RefundAmount: amount, Reason: "测试退款", RefundMethod: "original",
	})
	if rc != code.Success || rf == nil {
		f.t.Fatalf("退款申请失败 code=%d", rc)
	}
	f.docs["refund"] = append(f.docs["refund"], rf.Id)
	return rf.Id
}

// withdrawal 走真实的提现申请（冻结余额）。
func (f *fixture) withdrawal(amount string) int64 {
	f.t.Helper()
	c := app.NewContext(1)
	c.Set("tenant_id", f.tenantID)
	holder, no := "张三", "6222000000000000"
	if _, ret := asset_service.Get().Withdraw(f.ctx, c, &asset.WithdrawReq{
		AccountId: f.cashID, Amount: amount, Method: "bank", AccountHolder: &holder, AccountNo: &no,
	}); ret != code.AssetSuccess {
		f.t.Fatalf("提现申请失败 code=%d", ret)
	}
	id := f.int(`SELECT id FROM withdrawals WHERE tenant_id = $1 ORDER BY id DESC LIMIT 1`, f.tenantID)
	f.docs["withdrawal"] = append(f.docs["withdrawal"], id)
	return id
}

// offline 一张对公转账的充值待支付单（确认收款后入现金账户）。
func (f *fixture) offline(amount string) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO payments (payment_no, tenant_id, type, amount, payment_method, related_type, related_id, status, created_at, updated_at)
		VALUES ($1, $2, 'recharge', $3::numeric, 'offline', 'asset_account', $4, 0, NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("APVO%s%d", f.sfx, f.next()), f.tenantID, amount, f.cashID).Scan(&id); err != nil {
		f.t.Fatalf("线下支付单: %v", err)
	}
	f.docs["offline_payment"] = append(f.docs["offline_payment"], id)
	return id
}

// fapiao 一张待开票的电子普票申请。
func (f *fixture) fapiao(amount string) int64 {
	f.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(f.ctx, `
		INSERT INTO fapiao_requests (request_no, tenant_id, user_id, invoice_id, invoice_no, fapiao_type, amount, title_snapshot, status, created_at, updated_at)
		VALUES ($1, $2, $3, $4, $5, 1, $6::numeric, '{"title":"测试抬头"}'::jsonb, 1, NOW(), NOW()) RETURNING id`,
		fmt.Sprintf("FPT%s%d", f.sfx, f.next()), f.tenantID, f.userID, int64(8_000_000_000)+time.Now().UnixNano()%1e9,
		"INV-T-"+f.sfx, amount).Scan(&id); err != nil {
		f.t.Fatalf("开票申请: %v", err)
	}
	f.docs["fapiao"] = append(f.docs["fapiao"], id)
	return id
}

func (f *fixture) int(sql string, args ...any) int64 {
	f.t.Helper()
	var n int64
	if err := globals.DB.Pool.QueryRow(f.ctx, sql, args...).Scan(&n); err != nil {
		f.t.Fatalf("query %s: %v", sql, err)
	}
	return n
}

// balance / frozen 现金账户余额与冻结额。
func (f *fixture) balance() string {
	return money.Normalize(f.scalar(`SELECT balance::numeric::text FROM asset_accounts WHERE id = $1`, f.cashID))
}

func (f *fixture) frozen() string {
	return money.Normalize(f.scalar(`SELECT frozen_amount::numeric::text FROM asset_accounts WHERE id = $1`, f.cashID))
}

func (f *fixture) status(table string, id int64) int64 {
	return f.int(`SELECT status::bigint FROM `+table+` WHERE id = $1`, id)
}

// records 某张单据的审批记录：step/action/source/final，按顺序拼成字符串方便断言。
func (f *fixture) records(typ string, id int64) string {
	return f.scalar(`SELECT COALESCE(string_agg(step || ':' || action || ':' || source || ':' || final, ',' ORDER BY id), '')
		FROM approval_records WHERE biz_type = $1 AND biz_id = $2`, typ, id)
}

// setFlow 直接写配置（多步配置接口另有测试）。
func (f *fixture) setFlow(typ string, steps string, allowSame bool) {
	f.exec(`INSERT INTO approval_flows (biz_type, steps, allow_same_approver, updated_by, created_at, updated_at)
		VALUES ($1, $2::jsonb, $3, 0, NOW(), NOW())
		ON CONFLICT (biz_type) DO UPDATE SET steps = EXCLUDED.steps, allow_same_approver = EXCLUDED.allow_same_approver, updated_at = NOW()`,
		typ, steps, allowSame)
}

func mustOK(t *testing.T, what string, r apiResp) {
	t.Helper()
	if !r.Success {
		t.Fatalf("%s 应成功，得到 code=%d %s", what, r.Code, r.Message)
	}
}

func mustCode(t *testing.T, what string, r apiResp, want int) {
	t.Helper()
	if r.Code != want || r.Success {
		t.Fatalf("%s 应回 %d，得到 code=%d success=%v %s", what, want, r.Code, r.Success, r.Message)
	}
}

func eqAmt(a, b string) bool { return money.Cmp(a, b) == 0 }
