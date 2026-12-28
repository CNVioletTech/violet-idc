package admin_config_service

// 新增-4（2.6.3.1）：有专门设置页的键（本位币 currency.base 等）不能走「系统配置」的通用增删改：
// 直接改 currency.base 不折算余额和订单，重启后所有金额按新币种理解。通用接口一律回 10023，库里不动。连库测。

import (
	"context"
	"testing"

	"Printf/backend_template/biz/model/hertz/admin_config"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestManagedElsewhereKeysRejected(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	const key = "currency.base"
	// 先记下库里原来的样子，测完原样放回（这个键可能本来就没有：没换过本位币的库）
	var had bool
	var oldVal string
	if err := pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1 AND deleted_at IS NULL`, key).Scan(&oldVal); err == nil {
		had = true
	}
	t.Cleanup(func() {
		bg := context.Background()
		if had {
			_, _ = pool.Exec(bg, `UPDATE config SET value = $2, deleted_at = NULL WHERE key = $1`, key, oldVal)
		} else {
			_, _ = pool.Exec(bg, `DELETE FROM config WHERE key = $1`, key)
		}
	})
	if !had {
		// 造一行「换过本位币」的样子，才能测改和删
		if _, err := pool.Exec(ctx, `INSERT INTO config (key, value, title, description, user_visible, config_group, type)
			VALUES ($1, 'CNY', '记账本位币', '所有余额、账单按它计', false, 'finance', 'string')`, key); err != nil {
			t.Fatal(err)
		}
	}
	var cur string
	_ = pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1`, key).Scan(&cur)

	usd := "USD"
	if _, rc := Get().UpdateConfig(ctx, app.NewContext(0), &admin_config.UpdateConfigReq{Key: key, Value: &usd}); rc != code.ConfigManagedElsewhere {
		t.Errorf("通用修改接口改 currency.base 应回 %d，得到 %d", code.ConfigManagedElsewhere, rc)
	}
	if _, rc := Get().DeleteConfig(ctx, app.NewContext(0), &admin_config.DeleteConfigReq{Key: key}); rc != code.ConfigManagedElsewhere {
		t.Errorf("通用删除接口删 currency.base 应回 %d，得到 %d", code.ConfigManagedElsewhere, rc)
	}
	var after string
	var deleted bool
	_ = pool.QueryRow(ctx, `SELECT value, deleted_at IS NOT NULL FROM config WHERE key = $1`, key).Scan(&after, &deleted)
	if after != cur || deleted {
		t.Errorf("被拒的修改 / 删除不该动库：value %q → %q，deleted=%v", cur, after, deleted)
	}
	// 新建：这个键已经有了要拒，没有也要拒（不能先删后建绕过去）——用别的受管键测「没有」的情况
	if _, rc := Get().CreateConfig(ctx, app.NewContext(0), &admin_config.CreateConfigReq{
		Key: "update.channel", Value: "beta", Description: "x", Title: "x", Type: "string"}); rc != code.ConfigManagedElsewhere {
		t.Errorf("通用新建接口建受管键应回 %d，得到 %d", code.ConfigManagedElsewhere, rc)
	}
	// 每个受管键都拦（键名前后带空格也一样）
	for k := range managedElsewhere {
		if _, rc := Get().UpdateConfig(ctx, app.NewContext(0), &admin_config.UpdateConfigReq{Key: " " + k + " ", Value: &usd}); rc != code.ConfigManagedElsewhere {
			t.Errorf("%s 应被拦，得到 %d", k, rc)
		}
	}
}

// 普通的键照常能改（别把系统配置页整个改坏了）。
func TestUnmanagedKeyStillEditable(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	const key = "fixtest.unmanaged"
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM config WHERE key = $1`, key) })
	if _, err := pool.Exec(ctx, `INSERT INTO config (key, value, title, description, user_visible, type)
		VALUES ($1, '1', '普通键', '', false, 'text') ON CONFLICT (key) DO UPDATE SET value = '1', deleted_at = NULL`, key); err != nil {
		t.Fatal(err)
	}
	v := "2"
	if _, rc := Get().UpdateConfig(ctx, app.NewContext(0), &admin_config.UpdateConfigReq{Key: key, Value: &v}); rc != code.Success {
		t.Fatalf("普通键应能改，得到 %d", rc)
	}
	var got string
	_ = pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1`, key).Scan(&got)
	if got != "2" {
		t.Errorf("改完应是 2，得到 %q", got)
	}
}

// 演示站保护（#124 cont-10）：演示模式下 ListConfig 必须把 admin.entry_code 掩码，
// 正式站不受影响。
func TestListConfig_MasksEntryCodeInDemoMode(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	pool := globals.DB.Pool
	const key = "admin.entry_code"
	var had bool
	var oldVal string
	if err := pool.QueryRow(ctx, `SELECT value FROM config WHERE key = $1 AND deleted_at IS NULL`, key).Scan(&oldVal); err == nil {
		had = true
	}
	t.Cleanup(func() {
		bg := context.Background()
		if had {
			_, _ = pool.Exec(bg, `UPDATE config SET value = $2, deleted_at = NULL WHERE key = $1`, key, oldVal)
		} else {
			_, _ = pool.Exec(bg, `DELETE FROM config WHERE key = $1`, key)
		}
	})
	if _, err := pool.Exec(ctx, `INSERT INTO config (key, value, title, description, user_visible, config_group, type)
		VALUES ($1, 'demo_secret_entry_99', '后台入口码', '', false, 'security', 'string')
		ON CONFLICT (key) DO UPDATE SET value = 'demo_secret_entry_99', deleted_at = NULL`, key); err != nil {
		t.Fatal(err)
	}

	findEntry := func() string {
		t.Helper()
		resp, rc := Get().ListConfig(ctx, app.NewContext(0), &admin_config.ListConfigReq{Page: 1, Limit: 500})
		if rc != code.Success || resp == nil {
			t.Fatalf("ListConfig 失败: rc=%d", rc)
		}
		for _, item := range resp.List {
			if item != nil && item.Key == key {
				return item.Value
			}
		}
		t.Fatalf("ListConfig 未返回 %s", key)
		return ""
	}

	// 1. 演示模式：值必须被掩码
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{license.FeatureDemo}})
	defer license.SetStatusForTest(nil)
	if v := findEntry(); v != "******" {
		t.Errorf("演示模式 ListConfig 应掩码 admin.entry_code，实际 %q", v)
	}

	// 2. 正式客户站：原值不受影响
	license.SetStatusForTest(&license.Status{State: license.StateActive, Features: []string{"epay"}})
	if v := findEntry(); v != "demo_secret_entry_99" {
		t.Errorf("正式站 ListConfig 不应掩码 admin.entry_code，实际 %q", v)
	}
}
