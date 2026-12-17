package channel_service

// 需要真实数据库（读仓库根的 .env），连不上就跳过。本机跑法：
//
//	APP_CACHE_DRIVER=memory APP_MQ_ENABLED=false go test ./biz/service/channel_service/

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/testsupport"
	"Printf/backend_template/pkg/code"
)

func TestMain(m *testing.M) {
	dir, _ := os.Getwd()
	for {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			_ = os.Chdir(dir)
			break
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			break
		}
		dir = parent
	}
	os.Exit(m.Run())
}

type dbFx struct {
	t      *testing.T
	ctx    context.Context
	suffix string
	seq    int
	users  []int64
	tenant []int64
	codes  []int64
	tpls   []int64
}

func newFx(t *testing.T) *dbFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	var ok bool
	if err := globals.DB.Pool.QueryRow(context.Background(),
		`SELECT to_regclass('public.channel_bindings') IS NOT NULL`).Scan(&ok); err != nil || !ok {
		t.Skip("skip: channel_bindings 表不存在（先跑 go run ./tools/migrate）")
	}
	fx := &dbFx{t: t, ctx: context.Background(), suffix: fmt.Sprintf("%d", time.Now().UnixNano()%1e9)}
	t.Cleanup(fx.cleanup)
	return fx
}

func (fx *dbFx) exec(sql string, args ...any) {
	fx.t.Helper()
	if _, err := globals.DB.Pool.Exec(fx.ctx, sql, args...); err != nil {
		fx.t.Fatalf("exec %s: %v", sql, err)
	}
}

func (fx *dbFx) id(sql string, args ...any) int64 {
	fx.t.Helper()
	var id int64
	if err := globals.DB.Pool.QueryRow(fx.ctx, sql, args...).Scan(&id); err != nil {
		fx.t.Fatalf("query %s: %v", sql, err)
	}
	return id
}

// newTenant 建一个用户 + 租户，返回 (userID, tenantID)。
func (fx *dbFx) newTenant() (int64, int64) {
	fx.seq++
	uid := fx.id(`INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`,
		fmt.Sprintf("chtest_%s_%d", fx.suffix, fx.seq))
	tid := fx.id(`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`, uid, fmt.Sprintf("chtest_%s_%d", fx.suffix, fx.seq))
	fx.users = append(fx.users, uid)
	fx.tenant = append(fx.tenant, tid)
	return uid, tid
}

func (fx *dbFx) newTemplate(validDays int) int64 {
	id := fx.id(`INSERT INTO coupon_templates (name, type, value, status, valid_days, max_uses_per_user)
		VALUES ($1, 'discount_amount', 10, 1, $2, 1) RETURNING id`, "chtest_tpl_"+fx.suffix, validDays)
	fx.tpls = append(fx.tpls, id)
	return id
}

func (fx *dbFx) newCode(prefix string, tplID int64) (int64, string) {
	fx.t.Helper()
	c := fmt.Sprintf("%s%s", prefix, fx.suffix)
	id, ret := Create(fx.ctx, SaveInput{Code: c, Name: "测试渠道 " + prefix, CouponTemplateID: tplID}, 0)
	if ret != code.ChannelSuccess {
		fx.t.Fatalf("Create %s ret=%d", c, ret)
	}
	fx.codes = append(fx.codes, id)
	return id, Normalize(c)
}

// paidOrder 一张已支付订单；giftPart>0 时记一笔赠送账户扣款，refund>0 时记一笔已完成退款。
func (fx *dbFx) paidOrder(tid int64, paid, giftPart, refund string, paidAt time.Time) int64 {
	fx.seq++
	oid := fx.id(`INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount, paid_amount, paid_at)
		VALUES ($1, $2, 'new', 1, $3, $3, $3, $4) RETURNING id`,
		tid, fmt.Sprintf("CHT%s%d", fx.suffix, fx.seq), paid, paidAt)
	if giftPart != "0" {
		acc := fx.id(`INSERT INTO asset_accounts (tenant_id, type, name, balance) VALUES ($1, 'voucher', '赠送', 100) RETURNING id`, tid)
		fx.exec(`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id)
			VALUES ($1, 'debit', $2, 100, 100 - $2::numeric, 'order', $3)`, acc, giftPart, oid)
	}
	if refund != "0" {
		pid := fx.id(`INSERT INTO payments (tenant_id, payment_no, type, amount, payment_method, status, related_type, related_id)
			VALUES ($1, $2, 'payment', $3, 'alipay', 1, 'order', $4) RETURNING id`, tid, fmt.Sprintf("CHP%s%d", fx.suffix, fx.seq), paid, oid)
		// 和线上 PaymentRepo.CreateRefund 一样只写 payment_id、不写 order_id：
		// 统计必须经支付单找到订单（2.4.0.0 按 order_id 找，线上退款一笔都没冲减）。
		fx.exec(`INSERT INTO refunds (tenant_id, refund_no, payment_id, amount, reason, status)
			VALUES ($1, $2, $3, $4, 'test', 3)`, tid, fmt.Sprintf("CHR%s%d", fx.suffix, fx.seq), pid, refund)
		// 全额退完的订单线上会被置成 3 已退款（admin_approve_refund）
		fx.exec(`UPDATE orders SET status = 3 WHERE id = $1 AND paid_amount <= $2::numeric`, oid, refund)
	}
	return oid
}

// giftRetry 模拟组合支付网关建单失败后重试成功：赠送扣款被 abortCombinedPay 以
// related_type='order' 的 credit 退回，重试时再扣一次。净抵扣仍是一份。
func (fx *dbFx) giftRetry(oid int64, giftPart string) {
	acc := fx.id(`SELECT at.account_id FROM asset_transactions at
		WHERE at.related_type = 'order' AND at.related_id = $1 AND at.type = 'debit' LIMIT 1`, oid)
	fx.exec(`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id)
		VALUES ($1, 'credit', $2, 70, 70 + $2::numeric, 'order', $3)`, acc, giftPart, oid)
	fx.exec(`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id)
		VALUES ($1, 'debit', $2, 100, 100 - $2::numeric, 'order', $3)`, acc, giftPart, oid)
}

func (fx *dbFx) cleanup() {
	ctx := fx.ctx
	pool := globals.DB.Pool
	for _, tid := range fx.tenant {
		_, _ = pool.Exec(ctx, `DELETE FROM channel_bindings WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM coupons WHERE tenant_id = $1`, tid)
		_, _ = pool.Exec(ctx, `DELETE FROM resellers WHERE tenant_id = $1`, tid)
		testsupport.PurgeTenant(fx.t, ctx, pool, tid)
	}
	for _, uid := range fx.users {
		_, _ = pool.Exec(ctx, `DELETE FROM referrals WHERE referee_user_id = $1 OR referrer_user_id = $1`, uid)
		_, _ = pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	}
	for _, id := range fx.codes {
		_, _ = pool.Exec(ctx, `DELETE FROM channel_bindings WHERE channel_code_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM channel_codes WHERE id = $1`, id)
	}
	for _, id := range fx.tpls {
		_, _ = pool.Exec(ctx, `DELETE FROM coupons WHERE template_id = $1`, id)
		_, _ = pool.Exec(ctx, `DELETE FROM coupon_templates WHERE id = $1`, id)
	}
	globals.Close()
}

func TestBindRules(t *testing.T) {
	fx := newFx(t)
	tpl := fx.newTemplate(7)
	_, dy := fx.newCode("DYPL", tpl)
	_, other := fx.newCode("DYDM", 0)

	// 新客户：绑定成功，发一张归属于他的券，有效期 7 天
	_, t1 := fx.newTenant()
	res, ret := Bind(fx.ctx, t1, " "+lower(dy)+" ", SourceOrder)
	if ret != code.ChannelSuccess || res.CouponID == 0 || !res.CouponUsable {
		t.Fatalf("新客户绑定: ret=%d res=%+v", ret, res)
	}
	var owner int64
	var vt time.Time
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT tenant_id, valid_to FROM coupons WHERE id = $1`, res.CouponID).
		Scan(&owner, &vt); err != nil || owner != t1 {
		t.Fatalf("券应归属绑码租户: owner=%d err=%v", owner, err)
	}
	if d := time.Until(vt); d < 6*24*time.Hour || d > 8*24*time.Hour {
		t.Fatalf("券有效期应约 7 天，实际 %v", d)
	}
	var issued int
	_ = globals.DB.Pool.QueryRow(fx.ctx, `SELECT issued_count FROM coupon_templates WHERE id = $1`, tpl).Scan(&issued)
	if issued != 1 {
		t.Fatalf("模板 issued_count 应 +1，实际 %d", issued)
	}

	// 再填同一个码：幂等，不再发券
	res2, ret := Bind(fx.ctx, t1, dy, SourceRedeem)
	if ret != code.ChannelSuccess || !res2.Existing || res2.CouponID != res.CouponID {
		t.Fatalf("重复填同一个码应幂等: ret=%d res=%+v", ret, res2)
	}
	// 换别的码：拒绝
	if _, ret := Bind(fx.ctx, t1, other, SourceOrder); ret != code.ChannelAlreadyBound {
		t.Fatalf("已绑定后换码应拒绝, ret=%d", ret)
	}

	// 有推广人的：拒绝
	refUID, _ := fx.newTenant()
	u2, t2 := fx.newTenant()
	fx.exec(`INSERT INTO referrals (referrer_user_id, referee_user_id) VALUES ($1, $2)`, refUID, u2)
	if _, ret := Bind(fx.ctx, t2, dy, SourceOrder); ret != code.ChannelHasReferrer {
		t.Fatalf("有推广人应拒绝, ret=%d", ret)
	}

	// 老客户（有已支付订单）：拒绝
	_, t3 := fx.newTenant()
	fx.paidOrder(t3, "10", "0", "0", time.Now().Add(-time.Hour))
	if _, ret := Bind(fx.ctx, t3, dy, SourceOrder); ret != code.ChannelNewCustomerOnly {
		t.Fatalf("老客户应拒绝, ret=%d", ret)
	}

	// 停用的码：不能绑新租户
	_, t4 := fx.newTenant()
	fx.exec(`UPDATE channel_codes SET status = 2 WHERE code = $1`, other)
	if _, ret := Bind(fx.ctx, t4, other, SourceOrder); ret != code.ChannelCodeDisabled {
		t.Fatalf("停用的码应拒绝, ret=%d", ret)
	}

	// 有绑定的码不能删
	if ret := Delete(fx.ctx, fx.codes[0]); ret != code.ChannelCodeInUse {
		t.Fatalf("有绑定的码不能删, ret=%d", ret)
	}
}

func TestCreateConflicts(t *testing.T) {
	fx := newFx(t)
	tpl := fx.newTemplate(0)
	// 与现有券码重名
	cc := "CHTCP" + fx.suffix
	fx.exec(`INSERT INTO coupons (template_id, code, status, valid_from, valid_to) VALUES ($1, $2, 1, NOW(), NOW() + INTERVAL '1 day')`, tpl, cc)
	if _, ret := Create(fx.ctx, SaveInput{Code: lower(cc), Name: "x"}, 0); ret != code.ChannelCodeConflict {
		t.Fatalf("与券码重名应拒绝, ret=%d", ret)
	}
	// 与现有用户的推广码重名（推广码 = 用户 ID 的 36 进制）
	uid, _ := fx.newTenant()
	ref := fmt.Sprintf("%04s", upper36(uid))
	if len(ref) >= 4 {
		if _, ret := Create(fx.ctx, SaveInput{Code: ref, Name: "x"}, 0); ret != code.ChannelCodeConflict {
			t.Fatalf("与推广码 %s 重名应拒绝, ret=%d", ref, ret)
		}
	}
	if _, ret := Create(fx.ctx, SaveInput{Code: "AB", Name: "x"}, 0); ret != code.ChannelCodeInvalid {
		t.Fatalf("格式不对应拒绝, ret=%d", ret)
	}
	_, c := fx.newCode("DUP", 0)
	if _, ret := Create(fx.ctx, SaveInput{Code: lower(c), Name: "x"}, 0); ret != code.ChannelCodeExists {
		t.Fatalf("重复的码应拒绝, ret=%d", ret)
	}
}

func TestCheckoutAndRegister(t *testing.T) {
	fx := newFx(t)
	tpl := fx.newTemplate(30)
	_, dy := fx.newCode("DYCK", tpl)

	// 不是渠道码：原样返回
	if got, ret := ResolveCheckoutCode(fx.ctx, 1, "WELCOME10"); got != "WELCOME10" || ret != code.Success {
		t.Fatalf("普通券码应原样返回: %q %d", got, ret)
	}
	// 渠道码：绑定并换成发的券码
	_, t1 := fx.newTenant()
	got, ret := ResolveCheckoutCode(fx.ctx, t1, lower(dy))
	if ret != code.Success || got == "" || got == dy {
		t.Fatalf("渠道码应换成券码: %q %d", got, ret)
	}
	// 券用掉之后再填：不报错、不抵扣
	fx.exec(`UPDATE coupons SET status = 2 WHERE code = $1`, got)
	if got2, ret := ResolveCheckoutCode(fx.ctx, t1, dy); ret != code.Success || got2 != "" {
		t.Fatalf("券已用过应返回空串: %q %d", got2, ret)
	}
	// 老客户：拒单
	_, t2 := fx.newTenant()
	fx.paidOrder(t2, "10", "0", "0", time.Now().Add(-time.Hour))
	if _, ret := ResolveCheckoutCode(fx.ctx, t2, dy); ret != code.ChannelNewCustomerOnly {
		t.Fatalf("老客户结算填渠道码应拒绝, ret=%d", ret)
	}

	// 注册：?ref=渠道码 → 绑定；返回 true 让调用方别再绑推广人。
	// 注册时租户还没建：只建用户，由 BindOnRegister 建租户（名字用用户名，与惰性建租户一致）
	fx.seq++
	regName := fmt.Sprintf("chtest_reg_%s_%d", fx.suffix, fx.seq)
	u4 := fx.id(`INSERT INTO users (username, password, status, permission) VALUES ($1, 'x', 1, 2) RETURNING id`, regName)
	fx.users = append(fx.users, u4)
	if !BindOnRegister(fx.ctx, u4, dy) {
		t.Fatal("渠道码注册应返回 true")
	}
	var t4 int64
	var t4Name string
	if err := globals.DB.Pool.QueryRow(fx.ctx, `SELECT t.id, t.name FROM tenants t JOIN channel_bindings b ON b.tenant_id = t.id
		WHERE t.user_id = $1`, u4).Scan(&t4, &t4Name); err != nil {
		t.Fatalf("注册时应建租户并绑定: %v", err)
	}
	fx.tenant = append(fx.tenant, t4)
	if t4Name != regName {
		t.Fatalf("租户名应为用户名 %q，实际 %q", regName, t4Name)
	}

	u3, t3 := fx.newTenant()
	if !BindOnRegister(fx.ctx, u3, lower(dy)) {
		t.Fatal("渠道码注册应返回 true")
	}
	var bound int64
	_ = globals.DB.Pool.QueryRow(fx.ctx, `SELECT tenant_id FROM channel_bindings WHERE tenant_id = $1`, t3).Scan(&bound)
	if bound != t3 {
		t.Fatal("注册带渠道码应绑定")
	}
	// 不是渠道码（推广码）：返回 false，交给推广绑定
	if BindOnRegister(fx.ctx, u3, "2S") {
		t.Fatal("推广码不应被当成渠道码")
	}
}

func TestStatsDB(t *testing.T) {
	fx := newFx(t)
	chID, dy := fx.newCode("DYST", 0)

	_, t1 := fx.newTenant() // 正常客户
	_, t2 := fx.newTenant() // 内部账号
	_, t3 := fx.newTenant() // 代理商
	for _, tid := range []int64{t1, t2, t3} {
		if _, ret := Bind(fx.ctx, tid, dy, SourceOrder); ret != code.ChannelSuccess {
			t.Fatalf("bind %d ret=%d", tid, ret)
		}
	}
	now := time.Now() // 绑定之后：绑码前支付的单不计入
	fx.exec(`UPDATE tenants SET is_internal = 1 WHERE id = $1`, t2)
	fx.exec(`INSERT INTO resellers (reseller_no, tenant_id, status) VALUES ($1, $2, 2)`, "CHTR"+fx.suffix, t3)

	fx.paidOrder(t1, "100", "30", "0", now) // 70
	fx.paidOrder(t1, "200", "0", "50", now) // 150
	fx.paidOrder(t1, "80", "0", "80", now)  // 全额退款，不计
	retried := fx.paidOrder(t1, "100", "30", "0", now)
	fx.giftRetry(retried, "30")            // 网关建单失败退回后重试：赠送只算一份 → 70
	fx.paidOrder(t2, "999", "0", "0", now) // 内部账号，不计
	fx.paidOrder(t3, "888", "0", "0", now) // 代理商，不计
	fx.exec(`INSERT INTO orders (tenant_id, order_no, type, status, total_amount, payable_amount)
		VALUES ($1, $2, 'new', 0, 50, 50)`, t1, "CHTU"+fx.suffix) // 待支付，不计

	ch, _ := Find(fx.ctx, dy)
	from, to, _ := ParseRange("", "", now)
	st, err := ComputeStats(fx.ctx, ch, from, to)
	if err != nil {
		t.Fatal(err)
	}
	if st.Totals.Bound != 1 || st.Totals.PaidTenants != 1 || st.Totals.Orders != 3 || st.Totals.Amount != "290.00" {
		t.Fatalf("totals = %+v", st.Totals)
	}
	last := st.Daily[len(st.Daily)-1]
	if last.Date != dayKey(now) || last.Bound != 1 || last.Orders != 3 || last.Amount != "290.00" {
		t.Fatalf("今天 = %+v", last)
	}
	all, _ := AllTime(fx.ctx, chID)
	if all.Bound != 1 || all.Amount != "290.00" {
		t.Fatalf("all-time = %+v", all)
	}
	list, total, err := ListBindings(fx.ctx, chID, 1, 20)
	if err != nil || total != 3 || len(list) != 3 {
		t.Fatalf("bindings total=%d len=%d err=%v", total, len(list), err)
	}
	excluded := 0
	for _, b := range list {
		if b.Excluded {
			excluded++
		}
		if b.TenantID == t1 && (b.Orders != 3 || b.Amount != "290.00") {
			t.Fatalf("t1 明细 = %+v", b)
		}
	}
	if excluded != 2 {
		t.Fatalf("内部账号与代理商应标为不计入, excluded=%d", excluded)
	}
}

// 挂的券模板之后被停用：码本身仍能改名、停用（2.4.0.0 一律报「模板已停用」存不上）；
// 换成另一个停用的模板仍要拒。
func TestUpdateWithDisabledTemplate(t *testing.T) {
	fx := newFx(t)
	tpl := fx.newTemplate(30)
	id, _ := fx.newCode("DYUP", tpl)
	fx.exec(`UPDATE coupon_templates SET status = 2 WHERE id = $1`, tpl)
	if ret := Update(fx.ctx, id, SaveInput{Name: "改个名", Status: StatusDisabled, CouponTemplateID: tpl}); ret != code.ChannelSuccess {
		t.Fatalf("模板没换应能保存, ret=%d", ret)
	}
	other := fx.newTemplate(30)
	fx.exec(`UPDATE coupon_templates SET status = 2 WHERE id = $1`, other)
	if ret := Update(fx.ctx, id, SaveInput{Name: "改个名", CouponTemplateID: other}); ret != code.ChannelCouponTemplateBad {
		t.Fatalf("换成停用的模板应拒绝, ret=%d", ret)
	}
	if ret := Update(fx.ctx, 0x7fffffff, SaveInput{Name: "x"}); ret != code.ChannelCodeNotFound {
		t.Fatalf("不存在的码 ret=%d", ret)
	}
}

// 模板生效时间在将来：结算填码照常绑定发券，但这一单不抵扣（返回空串），不能拒单。
func TestCheckoutFutureCoupon(t *testing.T) {
	fx := newFx(t)
	tpl := fx.newTemplate(30)
	fx.exec(`UPDATE coupon_templates SET valid_from = NOW() + INTERVAL '2 days' WHERE id = $1`, tpl)
	_, dy := fx.newCode("DYFU", tpl)
	_, t1 := fx.newTenant()
	got, ret := ResolveCheckoutCode(fx.ctx, t1, dy)
	if ret != code.Success || got != "" {
		t.Fatalf("未生效的券不该当单抵扣: %q %d", got, ret)
	}
	var n int
	_ = globals.DB.Pool.QueryRow(fx.ctx, `SELECT COUNT(*) FROM coupons WHERE tenant_id = $1 AND template_id = $2`, t1, tpl).Scan(&n)
	if n != 1 {
		t.Fatalf("券应照发, n=%d", n)
	}
	// 已绑过再填（走 existingBinding）：同样不抵扣
	if got2, ret := ResolveCheckoutCode(fx.ctx, t1, dy); ret != code.Success || got2 != "" {
		t.Fatalf("再次填码: %q %d", got2, ret)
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

func upper36(id int64) string {
	const digits = "0123456789ABCDEFGHIJKLMNOPQRSTUVWXYZ"
	if id == 0 {
		return "0"
	}
	var out []byte
	for id > 0 {
		out = append([]byte{digits[id%36]}, out...)
		id /= 36
	}
	return string(out)
}
