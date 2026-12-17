package mail_service

// 授权不可用时收费的邮箱服务商插件（西部数码企业邮局）：只挡新开通，已开通的邮箱照常续费、加用户、同步（复查 smart-2）。
//
// 以前服务商拿不到就整个停：已经付了钱的续费任务一直「稍后重试」，客户在授权恢复前也续不了费。
// 和开通类插件的 Q71（只挡新开通，已开通的实例照常）一个道理。

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/cart_service"
	"Printf/backend_template/biz/service/order_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/license"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/productline"
	mailplugin "Printf/backend_template/plugins/mailprovider"
)

// paidMockProvider 把测试服务商标成收费插件（像西部数码企业邮局那样清单写了 RequiresLicense）。
type paidMockProvider struct{ plugin.MailProviderPlugin }

func (p paidMockProvider) Manifest() plugin.Manifest {
	m := p.MailProviderPlugin.Manifest()
	m.RequiresLicense = true
	return m
}

func TestLicenseUnavailable_ExistingMailboxesKeepWorking_NewOpeningBlocked(t *testing.T) {
	ctx := needDB(t)
	prev := providerOverride
	providerOverride = map[string]plugin.MailProviderPlugin{mailplugin.MockName: paidMockProvider{prev[mailplugin.MockName]}}
	t.Cleanup(func() { providerOverride = prev; license.SetStatusForTest(nil); invalidateEditionCache() })
	licensed := func(ok bool) {
		st := license.StateActive
		if !ok {
			st = license.StateUnavailable
		}
		license.SetStatusForTest(&license.Status{State: st, Features: []string{mailplugin.MockName}})
		invalidateEditionCache()
	}

	licensed(true)
	ids := prepareEditions(t, ctx)
	f := seed(t, ctx, "10000.00")
	mb := openMailbox(t, ctx, f, ids["standard"], 5, 1, fmt.Sprintf("mt%dlic.example.com", f.ts))
	exp0 := time.Time(mb.ExpiresAt)

	// 授权正常时下了一张新开通单、钱付了，任务还没提交上游
	newDomain := fmt.Sprintf("mt%dlicnew.example.com", f.ts)
	addCart(t, ctx, f, map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1, "domain": newDomain})
	res, rc := checkout(t, ctx, f, map[string]any{})
	if rc != code.CartSuccess {
		t.Fatalf("checkout code=%d", rc)
	}
	newOrder := orderIDOf(t, res)

	if st := Availability(ctx); !st.Available || !st.Entry {
		t.Fatalf("授权正常时企业邮箱产品线应能卖、有入口: %+v", st)
	}

	licensed(false)

	// 0. 产品线：不能卖了，但客户中心的入口留着（「我的邮箱」里续费、加用户，主人 Q84）
	if st := Availability(ctx); st.Available || !st.Entry {
		t.Errorf("授权不可用时企业邮箱产品线应「不能卖、入口留着」（available=false、entry=true），得到 %+v", st)
	}
	for _, v := range productline.List(ctx) {
		if v.Key == "mail" && (v.Available || !v.Entry) {
			t.Errorf("GET /product-lines 里的企业邮箱线应 available=false、entry=true，得到 %+v", v.Status)
		}
	}

	// 1. 新开通挡住：加车失败
	if _, rc := cart_service.ExtAddForTenant(ctx, f.tenantID, &cart_service.ExtAddReq{Items: []cart_service.ExtAddItem{{Kind: CartKind,
		Payload: map[string]any{"edition_id": ids["standard"], "users": 5, "years": 1, "domain": fmt.Sprintf("mt%dlic2.example.com", f.ts)}}}}); rc == code.CartSuccess {
		t.Errorf("授权不可用时新开通应被挡，加车却成功了")
	}

	// 2. 已开通邮箱续费：能建单、付了能续上
	co, e := CreateRenewOrder(ctx, f.tenantID, []int64{mb.Id}, 1, "")
	if e != nil {
		t.Fatalf("授权不可用时已开通的邮箱应能续费，建单失败: %+v", e)
	}
	if rc := order_service.PayOrderByBalanceSystem(ctx, co.OrderID, "测试余额支付"); rc != code.OrderSuccess {
		t.Fatalf("续费单余额支付失败 code=%d", rc)
	}
	runMailTasks(ctx, f.tenantID)
	mb2, _ := loadMailbox(ctx, 0, mb.Id)
	if time.Time(mb2.ExpiresAt).Before(exp0.AddDate(1, 0, -1)) {
		t.Errorf("授权不可用时付了钱的续费应照常办完：到期 %v → %v；任务：%s", exp0, time.Time(mb2.ExpiresAt), mailTaskState(f.tenantID, entity.MailActionRenew))
	}

	// 3. 加用户：照常
	if co, e := CreateAddUsersOrder(ctx, f.tenantID, mb.Id, 2, ""); e != nil {
		t.Errorf("授权不可用时已开通的邮箱应能加用户: %+v", e)
	} else {
		_ = order_service.PayOrderByBalanceSystem(ctx, co.OrderID, "测试余额支付")
		runMailTasks(ctx, f.tenantID)
		if mb3, _ := loadMailbox(ctx, 0, mb.Id); mb3.Users != 7 {
			t.Errorf("授权不可用时加用户应照常办完：用户数 %d；任务：%s", mb3.Users, mailTaskState(f.tenantID, entity.MailActionAddUsers))
		}
	}

	// 4. 详情里照常给续费价、能力开关
	if v, e := GetMailbox(ctx, f.tenantID, mb.Id); e != nil || v.RenewPrice == "" {
		t.Errorf("授权不可用时邮箱详情应照常给续费价: %v %+v", e, v)
	}

	// 5. 授权不可用前付了钱的新开通：任务等着（不判失败），说明是授权原因
	if rc := order_service.PayOrderByBalanceSystem(ctx, newOrder, "测试余额支付"); rc != code.OrderSuccess {
		t.Fatalf("新开通单余额支付失败 code=%d", rc)
	}
	runMailTasks(ctx, f.tenantID)
	var st, lastErr string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status, COALESCE(last_error, '') FROM mail_tasks WHERE tenant_id = $1 AND domain = $2 ORDER BY id DESC LIMIT 1`,
		f.tenantID, newDomain).Scan(&st, &lastErr)
	if st != entity.MailTaskQueued || !strings.Contains(lastErr, "授权不可用") {
		t.Errorf("授权不可用时新开通任务应等着、写明授权原因：status=%s last_error=%q", st, lastErr)
	}

	// 授权恢复：新开通自动接着办
	licensed(true)
	runAll(t, ctx, f.tenantID)
}

func runMailTasks(ctx context.Context, tid int64) {
	for i := 0; i < 8; i++ {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE mail_tasks SET next_run_at = NOW() WHERE tenant_id = $1 AND status IN ('queued','polling')`, tid)
		RunDueTasks(ctx)
	}
}

func mailTaskState(tid int64, action string) string {
	rows, err := globals.DB.Pool.Query(context.Background(),
		`SELECT task_no, status, COALESCE(last_error, '') FROM mail_tasks WHERE tenant_id = $1 AND action = $2 ORDER BY id`, tid, action)
	if err != nil {
		return err.Error()
	}
	defer rows.Close()
	var b strings.Builder
	for rows.Next() {
		var no, st, le string
		if rows.Scan(&no, &st, &le) == nil {
			fmt.Fprintf(&b, "[%s %s %q] ", no, st, le)
		}
	}
	return b.String()
}
