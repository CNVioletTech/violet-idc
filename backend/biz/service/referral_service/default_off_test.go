package referral_service

// 推广返佣出厂默认关（2.6.3.0 复查 smart-1，主人 12-15 定 Q78）。
//
// 每个用例在测试库里建一个临时 schema，把返佣用到的几张表按 public 的结构复制一份（空表），
// 连接的 search_path 指过去：等于一个「从没用过返佣」的库（原社区版升上来、全新安装都是这样），
// 和测试库里别的用例留下的数据互不影响。要测试库（APP_DATABASE_URL），连不上就跳过。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
)

// 返佣这条链路碰到的表：配置、迁移标记、两张返佣表，注册 / 记佣要查的用户、租户、余额流水
var defaultOffTables = []string{
	"config", "migrations", "referrals", "referral_commissions",
	"users", "tenants", "asset_accounts", "asset_transactions",
}

// isolatedReferralDB 建一个只有空表的临时 schema，globals.DB 换成 search_path 指向它的连接池，用完删掉。
func isolatedReferralDB(t *testing.T) context.Context {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	ctx := context.Background()
	shared := globals.DB
	schema := fmt.Sprintf("t_refoff_%d", time.Now().UnixNano())
	if _, err := shared.Pool.Exec(ctx, `CREATE SCHEMA `+schema); err != nil {
		t.Fatalf("建临时 schema: %v", err)
	}
	t.Cleanup(func() {
		if _, err := shared.Pool.Exec(context.Background(), `DROP SCHEMA `+schema+` CASCADE`); err != nil {
			t.Errorf("删临时 schema %s: %v", schema, err)
		}
	})
	for _, tb := range defaultOffTables {
		if _, err := shared.Pool.Exec(ctx, fmt.Sprintf(`CREATE TABLE %s.%s (LIKE public.%s INCLUDING ALL)`, schema, tb, tb)); err != nil {
			t.Fatalf("复制表 %s: %v", tb, err)
		}
	}
	url := globals.Cfg.Database.URL
	sep := "?"
	if strings.Contains(url, "?") {
		sep = "&"
	}
	pg, err := postgres.New(url + sep + "search_path=" + schema)
	if err != nil {
		t.Fatal(err)
	}
	globals.DB = pg
	t.Cleanup(func() {
		pg.Close()
		globals.DB = shared
	})
	var got string
	if err := pg.Pool.QueryRow(ctx, `SELECT current_schema()`).Scan(&got); err != nil || got != schema {
		t.Fatalf("连接没指到临时 schema：%q %v", got, err)
	}
	return ctx
}

func execOK(t *testing.T, ctx context.Context, sql string, args ...any) {
	t.Helper()
	if _, err := globals.DB.Pool.Exec(ctx, sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

func configValue(t *testing.T, ctx context.Context, key string) (string, bool) {
	t.Helper()
	var v string
	err := globals.DB.Pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1`, key).Scan(&v)
	if err != nil {
		return "", false
	}
	return v, true
}

func markerDone(t *testing.T, ctx context.Context) bool {
	t.Helper()
	var n int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM migrations WHERE version = $1`, defaultOffMarker).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n > 0
}

// 原社区版升上来（或全新安装）：库里没有 referral.* 配置、返佣两张表都空。
// 修之前：启动后返佣默认开（10%），客户小号带自己的推广码注册、付 100 元，大号就记 10 元佣金（复查 smart-1 复现）。
// 修之后：启动时写 referral.enabled=false，返佣不生效、不记佣金。
func TestEnsureDefaultOff_UnusedDB_ReferralOffAfterStartup(t *testing.T) {
	ctx := isolatedReferralDB(t)

	// 服务启动时跑的那一步（关没关自动迁移都跑）
	did, err := EnsureDefaultOff(ctx, globals.DB.Pool)
	if err != nil {
		t.Fatalf("EnsureDefaultOff: %v", err)
	}
	t.Logf("启动时：%s", did)
	if v, ok := configValue(t, ctx, "referral.enabled"); !ok || v != "false" {
		t.Errorf("从没用过返佣的库，启动后 referral.enabled 应为 false，得到 %q（有这一行=%v）", v, ok)
	}
	if !markerDone(t, ctx) {
		t.Errorf("做完应在 migrations 记一行 %s（只做一次）", defaultOffMarker)
	}
	cfg := loadConfig(ctx)
	if cfg.Enabled {
		t.Errorf("启动后 loadConfig 仍是返佣开着：Enabled=%v Rate=%s", cfg.Enabled, cfg.Rate)
	}

	// 客户 A、A 的小号 B（另一个邮箱注册，带 A 的推广码），B 网关付 100 元
	const userA, userB, tenantB, orderID int64 = 9_100_001, 9_100_002, 9_200_002, 9_300_002
	for _, id := range []int64{userA, userB} {
		execOK(t, ctx, `INSERT INTO users (id, username, password) VALUES ($1, $2, 'x')`, id, "refoff_"+EncodeCode(id))
	}
	execOK(t, ctx, `INSERT INTO tenants (id, user_id, name) VALUES ($1, $2, 'B')`, tenantB, userB)
	Bind(ctx, userB, EncodeCode(userA))
	AccrueCommission(ctx, tenantB, orderID, "100.00")
	var cnt int
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM referral_commissions`).Scan(&cnt); err != nil {
		t.Fatal(err)
	}
	if cnt != 0 {
		t.Errorf("站长没开过返佣，客户小号下单却记了 %d 条佣金", cnt)
	}
	if Enabled(ctx) {
		t.Errorf("Enabled() 应为 false（客户中心据此不显示推广返佣）")
	}
}

// 站长后来自己在后台打开了返佣：再启动不能又被改回关（只做一次，标记行挡住）。
func TestEnsureDefaultOff_OnlyOnce(t *testing.T) {
	ctx := isolatedReferralDB(t)
	if _, err := EnsureDefaultOff(ctx, globals.DB.Pool); err != nil {
		t.Fatal(err)
	}
	// 站长打开返佣；又过了一阵把这行配置删了（比如清理配置表）
	execOK(t, ctx, `UPDATE config SET value = 'true' WHERE key = 'referral.enabled'`)
	if _, err := EnsureDefaultOff(ctx, globals.DB.Pool); err != nil {
		t.Fatal(err)
	}
	if v, _ := configValue(t, ctx, "referral.enabled"); v != "true" {
		t.Fatalf("站长打开后再启动，referral.enabled 被改成了 %q", v)
	}
	execOK(t, ctx, `DELETE FROM config WHERE key = 'referral.enabled'`)
	if did, err := EnsureDefaultOff(ctx, globals.DB.Pool); err != nil || did != "" {
		t.Fatalf("做过一次以后再启动应什么都不做，得到 %q %v", did, err)
	}
	if _, ok := configValue(t, ctx, "referral.enabled"); ok {
		t.Fatalf("站长删掉的配置行不该被写回来")
	}
}

// 在用返佣的老商业站：有推荐关系或佣金记录（没存过配置，靠代码默认开着），一律不动。
func TestEnsureDefaultOff_InUseSiteUntouched(t *testing.T) {
	for _, tc := range []struct {
		name string
		seed string
	}{
		{"有推荐关系", `INSERT INTO referrals (referrer_user_id, referee_user_id) VALUES (1, 2)`},
		{"有佣金记录", `INSERT INTO referral_commissions (commission_no, referrer_user_id, referee_tenant_id, order_id, amount) VALUES ('CMX', 1, 2, 3, 1)`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ctx := isolatedReferralDB(t)
			execOK(t, ctx, tc.seed)
			if _, err := EnsureDefaultOff(ctx, globals.DB.Pool); err != nil {
				t.Fatal(err)
			}
			if v, ok := configValue(t, ctx, "referral.enabled"); ok {
				t.Errorf("在用返佣的站不该写 referral.enabled（写了 %q）", v)
			}
			if !loadConfig(ctx).Enabled {
				t.Errorf("在用返佣的站升级后返佣应照旧开着")
			}
			if !markerDone(t, ctx) {
				t.Errorf("判过一次就该记标记，免得以后表清空了又被关掉")
			}
		})
	}
}

// 站长存过返佣配置（开着）的站：不动。
func TestEnsureDefaultOff_ConfiguredSiteUntouched(t *testing.T) {
	ctx := isolatedReferralDB(t)
	execOK(t, ctx, `INSERT INTO config (key, value, title, description, config_group, user_visible, type)
		VALUES ('referral.enabled', 'true', '推广返佣', '推广返佣配置', 'referral', false, 'string')`)
	if _, err := EnsureDefaultOff(ctx, globals.DB.Pool); err != nil {
		t.Fatal(err)
	}
	if v, _ := configValue(t, ctx, "referral.enabled"); v != "true" {
		t.Fatalf("站长存过的 referral.enabled=true 被改成了 %q", v)
	}
}

// 表还没建（全新安装关了自动迁移、还没跑 smart migrate）：什么都不做、不报错、不记标记，等建了表再说。
func TestEnsureDefaultOff_TablesMissing(t *testing.T) {
	ctx := isolatedReferralDB(t)
	execOK(t, ctx, `DROP TABLE referrals`)
	did, err := EnsureDefaultOff(ctx, globals.DB.Pool)
	if err != nil || did != "" {
		t.Fatalf("缺表时应什么都不做，得到 %q %v", did, err)
	}
	if markerDone(t, ctx) {
		t.Fatalf("缺表时不该记标记")
	}
}

// 返佣关着时，注册链接带 ?ref= 推广码不再建推荐关系（复查 smart-1 / Q78 的延伸，12-16 补修）：
// 以前照样建，等站长哪天打开返佣，这些关系就开始记佣金；而且「已有推广人」的租户绑不了渠道码
// （channel_service.Bind 的「只算一个来源」），关着返佣反倒把渠道码挡了。
func TestBind_NoReferralWhileDisabled(t *testing.T) {
	ctx := isolatedReferralDB(t)
	const userA, userB, userC int64 = 9_100_011, 9_100_012, 9_100_013
	for _, id := range []int64{userA, userB, userC} {
		execOK(t, ctx, `INSERT INTO users (id, username, password) VALUES ($1, $2, 'x')`, id, "refbind_"+EncodeCode(id))
	}
	referrerOf := func(referee int64) int64 {
		var r int64
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT referrer_user_id FROM referrals WHERE referee_user_id = $1`, referee).Scan(&r)
		return r
	}

	// 关着：B 带 A 的推广码注册，不建关系（渠道码那边按 referrals 判「已有推广人」，这里没有行就不会挡）
	execOK(t, ctx, `INSERT INTO config (key, value, title, description, config_group, user_visible, type)
		VALUES ('referral.enabled', 'false', '推广返佣', '推广返佣配置', 'referral', false, 'string')`)
	Bind(ctx, userB, EncodeCode(userA))
	if r := referrerOf(userB); r != 0 {
		t.Errorf("返佣关着时不该建推荐关系，B 却记在 %d 名下", r)
	}

	// 开着：照常建（对照）
	execOK(t, ctx, `UPDATE config SET value = 'true' WHERE key = 'referral.enabled'`)
	Bind(ctx, userC, EncodeCode(userA))
	if r := referrerOf(userC); r != userA {
		t.Errorf("返佣开着时应建推荐关系 C → A，得到 %d", r)
	}
}
