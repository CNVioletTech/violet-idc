package billing_engine

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/internal/config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// 余额预警（#124 plug-05）：只提醒名下有在用机器的客户；跌破预警线发一次，充值回到线上以后再重新算。
// 站内信写进去就算提醒过，邮件短信发不出去不能让下一小时再来一遍。

type lowBalMail struct {
	fail bool
	n    int
}

func (f *lowBalMail) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: "email", Type: plugin.TypeNotification, Title: "假邮件", Version: "1.0.0"}
}
func (f *lowBalMail) Send(context.Context, plugin.NotifyMessage) error {
	f.n++
	if f.fail {
		return errors.New("535 authentication failed")
	}
	return nil
}

// 插件只能注册一次，整个包共用这一个假邮件渠道。
var (
	lowBalSink     = &lowBalMail{}
	lowBalSinkOnce sync.Once
)

type lowBalStore map[string]plugin.State

func (m lowBalStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m lowBalStore) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

type lowBalFx struct {
	t         *testing.T
	ctx       context.Context
	productID int64
	seq       int
}

func newLowBalFx(t *testing.T) *lowBalFx {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	fx := &lowBalFx{t: t, ctx: ctx}
	var catID, resID int64
	code := fmt.Sprintf("lowbal_%d", time.Now().UnixNano())
	fx.scan(&catID, `INSERT INTO product_categories (name, code, status, sort_order) VALUES ('lowbal', $1, 1, 0) RETURNING id`, code)
	fx.scan(&resID, `INSERT INTO cloud_resource_types (name, code, provisioner_type, status) VALUES ('lowbal', $1, 'manual', 1) RETURNING id`, code)
	fx.scan(&fx.productID, `INSERT INTO products (category_id, resource_type_id, name, code, billing_types, status) VALUES ($1, $2, 'lowbal', $3, '["prepaid"]'::jsonb, 1) RETURNING id`, catID, resID, code)
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM products WHERE id = $1`, fx.productID)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM cloud_resource_types WHERE id = $1`, resID)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM product_categories WHERE id = $1`, catID)
	})
	return fx
}

func (fx *lowBalFx) scan(dst any, sql string, args ...any) {
	fx.t.Helper()
	if err := globals.DB.Pool.QueryRow(fx.ctx, sql, args...).Scan(dst); err != nil {
		fx.t.Fatalf("%s: %v", sql, err)
	}
}

func (fx *lowBalFx) exec(sql string, args ...any) {
	fx.t.Helper()
	if _, err := globals.DB.Pool.Exec(fx.ctx, sql, args...); err != nil {
		fx.t.Fatalf("%s: %v", sql, err)
	}
}

// tenant 建一个客户和一个现金账户；own 是客户自己设的预警线（"0" = 没设）。
func (fx *lowBalFx) tenant(own, balance string) int64 {
	fx.t.Helper()
	fx.seq++
	var uid, tid int64
	fx.scan(&uid, `INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`, fmt.Sprintf("lowbal_%d_%d", time.Now().UnixNano(), fx.seq))
	fx.scan(&tid, `INSERT INTO tenants (user_id, name, type, status, contact_email, balance_alert_threshold)
		VALUES ($1, 'lowbal', 1, 1, 'lowbal@example.com', $2::numeric) RETURNING id`, uid, own)
	fx.exec(`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, priority, status) VALUES ($1, 'cash', 'CNY', '现金', $2::numeric, 1, 1)`, tid, balance)
	fx.t.Cleanup(func() {
		for _, q := range []string{
			`DELETE FROM service_instances WHERE tenant_id = $1`, `DELETE FROM asset_accounts WHERE tenant_id = $1`,
			`DELETE FROM tenant_messages WHERE tenant_id = $1`, `DELETE FROM notification_logs WHERE tenant_id = $1`,
			`DELETE FROM tenant_notify_prefs WHERE tenant_id = $1`, `DELETE FROM tenants WHERE id = $1`,
		} {
			_, _ = globals.DB.Pool.Exec(fx.ctx, q, tid)
		}
		_, _ = globals.DB.Pool.Exec(fx.ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	return tid
}

func (fx *lowBalFx) machine(tid int64, status int) {
	fx.t.Helper()
	fx.exec(`INSERT INTO service_instances (tenant_id, product_id, name, specs, status, billing_type) VALUES ($1, $2, 'x', '{}'::jsonb, $3, 'prepaid')`, tid, fx.productID, status)
}

func (fx *lowBalFx) balance(tid int64, v string) {
	fx.t.Helper()
	fx.exec(`UPDATE asset_accounts SET balance = $2::numeric WHERE tenant_id = $1`, tid, v)
}

func (fx *lowBalFx) run(times int, global string) {
	for i := 0; i < times; i++ {
		runLowBalanceAlert(fx.ctx, &config.BillingConfig{LowBalanceThreshold: global})
	}
}

func (fx *lowBalFx) want(tid int64, inbox int, what string) {
	fx.t.Helper()
	var n int
	fx.scan(&n, `SELECT COUNT(*) FROM tenant_messages WHERE tenant_id = $1 AND event = 'account.low_balance'`, tid)
	if n != inbox {
		fx.t.Errorf("%s：「余额不足」站内信 %d 条，应该 %d 条", what, n, inbox)
	}
}

// enableMail 启用一个假邮件渠道。
func (fx *lowBalFx) enableMail(fail bool) *lowBalMail {
	fx.t.Helper()
	pm, err := plugin.NewManager(fx.ctx, lowBalStore{})
	if err != nil {
		fx.t.Fatal(err)
	}
	prev := globals.PluginManager
	globals.PluginManager = pm
	fx.t.Cleanup(func() { globals.PluginManager = prev })
	lowBalSinkOnce.Do(func() { plugin.Register(lowBalSink) })
	sink := lowBalSink
	sink.fail, sink.n = fail, 0
	if err := pm.SetEnabled(fx.ctx, "email", true); err != nil {
		fx.t.Fatal(err)
	}
	return sink
}

// 一直没充值：不管外发成没成功，只提醒一次。
func TestLowBalanceAlert_OncePerDrop(t *testing.T) {
	t.Run("没有外发渠道", func(t *testing.T) {
		fx := newLowBalFx(t)
		tid := fx.tenant("100", "5")
		fx.machine(tid, 1)
		fx.run(30, "0") // 定时任务每小时一次，30 次跨过一天
		fx.want(tid, 1, "没有外发渠道，跑 30 次")
	})
	t.Run("发信失败", func(t *testing.T) {
		fx := newLowBalFx(t)
		sink := fx.enableMail(true)
		tid := fx.tenant("100", "5")
		fx.machine(tid, 1)
		fx.run(30, "0")
		fx.want(tid, 1, "发信服务器坏了，跑 30 次")
		var logs int
		fx.scan(&logs, `SELECT COUNT(*) FROM notification_logs WHERE tenant_id = $1`, tid)
		if logs != 1 {
			t.Errorf("通知日志 %d 条，应该 1 条（不能每小时重试一次发信）", logs)
		}
		if sink.n == 0 {
			t.Error("应该试着发过一次邮件")
		}
	})
	t.Run("对照：发信正常", func(t *testing.T) {
		fx := newLowBalFx(t)
		fx.enableMail(false)
		tid := fx.tenant("100", "5")
		fx.machine(tid, 1)
		fx.run(30, "0")
		fx.want(tid, 1, "发信正常，跑 30 次")
		var sent int
		fx.scan(&sent, `SELECT COUNT(*) FROM notification_logs WHERE tenant_id = $1 AND channel = 'email' AND status = 1`, tid)
		if sent != 1 {
			t.Errorf("邮件发成功 %d 封，应该 1 封", sent)
		}
	})
	t.Run("客户关了这类提醒", func(t *testing.T) {
		fx := newLowBalFx(t)
		fx.enableMail(false)
		tid := fx.tenant("100", "5")
		fx.machine(tid, 1)
		fx.exec(`INSERT INTO tenant_notify_prefs (tenant_id, prefs) VALUES ($1, '{"account.low_balance":false}'::jsonb)`, tid)
		fx.run(5, "0")
		fx.want(tid, 0, "客户关了余额不足提醒")
		var sent int
		fx.scan(&sent, `SELECT COUNT(*) FROM notification_logs WHERE tenant_id = $1`, tid)
		if sent != 0 {
			t.Errorf("客户关了提醒还发了 %d 条", sent)
		}
	})
}

// 充值回到线上以后重新算：再次跌破，再提醒一次。
func TestLowBalanceAlert_ResetAfterRecharge(t *testing.T) {
	fx := newLowBalFx(t)
	tid := fx.tenant("100", "5")
	fx.machine(tid, 1)
	fx.run(3, "0")
	fx.want(tid, 1, "第一次跌破")

	fx.balance(tid, "60") // 充了一点，还在线下
	fx.run(3, "0")
	fx.want(tid, 1, "充值后仍低于预警线")

	fx.balance(tid, "100") // 正好回到线上
	fx.run(3, "0")
	fx.want(tid, 1, "回到线上，不提醒")

	fx.balance(tid, "99.99")
	fx.run(3, "0")
	fx.want(tid, 2, "再次跌破")
}

// 只提醒名下有在用机器的客户。
func TestLowBalanceAlert_OnlyWithRunningMachine(t *testing.T) {
	fx := newLowBalFx(t)
	none, stopped, deleted, running := fx.tenant("0", "0"), fx.tenant("0", "0"), fx.tenant("0", "0"), fx.tenant("0", "0")
	fx.machine(stopped, 4) // 已终止
	fx.machine(deleted, 1)
	fx.exec(`UPDATE service_instances SET deleted_at = NOW() WHERE tenant_id = $1`, deleted)
	fx.machine(running, 1)
	fx.run(2, "10.00")
	fx.want(none, 0, "名下没有机器")
	fx.want(stopped, 0, "机器都已终止")
	fx.want(deleted, 0, "机器已删除")
	fx.want(running, 1, "对照：有在用机器")

	// 后来买了机器，余额仍然低于预警线：这时才提醒，也只一次
	fx.machine(none, 1)
	fx.run(3, "10.00")
	fx.want(none, 1, "买了机器以后")
}

// 升级：以前每小时 / 每天收过的客户，升上来最多再收一条；平台预警线设成 0 时没自设的不提醒。
func TestLowBalanceAlert_UpgradeAndGlobalOff(t *testing.T) {
	fx := newLowBalFx(t)
	old := fx.tenant("0", "3")
	fx.machine(old, 1)
	fx.exec(`UPDATE asset_accounts SET extra = '{"low_balance_notified_on":"2000-01-01","keep":"1"}'::jsonb WHERE tenant_id = $1`, old)
	fx.run(5, "0")
	fx.want(old, 0, "平台预警线设成 0，客户自己没设")
	fx.run(5, "10.00")
	fx.want(old, 1, "升级后跑 5 次")
	var keep string
	fx.scan(&keep, `SELECT COALESCE(extra->>'keep','') FROM asset_accounts WHERE tenant_id = $1`, old)
	if keep != "1" {
		t.Error("账户扩展信息里别的内容被改掉了")
	}
	own := fx.tenant("50", "20")
	fx.machine(own, 1)
	fx.run(5, "0")
	fx.want(own, 1, "平台设成 0，客户自己设了 50")
	high := fx.tenant("5", "8") // 自己设的 5 优先于平台的 10
	fx.machine(high, 1)
	fx.run(5, "10.00")
	fx.want(high, 0, "客户自己设的预警线优先")
}
