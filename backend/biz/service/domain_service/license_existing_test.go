package domain_service

// 授权不可用时收费的注册商插件（西部数码）：只挡新注册 / 转入，已有域名照常续费、改 DNS、同步（复查 smart-2）。
//
// 以前注册商拿不到就整个停：已经付了钱的续费、改 DNS 任务一直「稍后重试」，客户在授权恢复前也续不了费，
// 授权一直不恢复的话域名会在注册局那边到期。和开通类插件的 Q71（只挡新开通，已开通的实例照常）一个道理。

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
	regplugin "Printf/backend_template/plugins/registrar"
)

// paidMockRegistrar 把测试注册商标成收费插件（像西部数码那样清单写了 RequiresLicense）。
type paidMockRegistrar struct{ plugin.RegistrarPlugin }

func (p paidMockRegistrar) Manifest() plugin.Manifest {
	m := p.RegistrarPlugin.Manifest()
	m.RequiresLicense = true
	return m
}

func TestLicenseUnavailable_ExistingDomainsKeepWorking_NewRegistrationBlocked(t *testing.T) {
	ctx := needDB(t)
	prev := registrarOverride
	registrarOverride = map[string]plugin.RegistrarPlugin{regplugin.MockName: paidMockRegistrar{prev[regplugin.MockName]}}
	t.Cleanup(func() { registrarOverride = prev; license.SetStatusForTest(nil) })
	licensed := func(ok bool) {
		st := license.StateActive
		if !ok {
			st = license.StateUnavailable
		}
		license.SetStatusForTest(&license.Status{State: st, Features: []string{regplugin.MockName}})
	}

	licensed(true)
	prepareSuffixes(t, ctx)
	f := seed(t, ctx, "2000.00")
	cid := approvedContact(t, ctx, f)
	d := registerDomain(t, ctx, f, cid, fmt.Sprintf("dt%dlic.com", f.ts), 1)
	exp0 := time.Time(d.ExpiresAt)

	// 授权正常时下了一张新注册单、钱付了，任务还没提交上游
	pendingName := fmt.Sprintf("dt%dlicnew.com", f.ts)
	addCart(t, ctx, f, map[string]any{"name": pendingName, "years": 1})
	res, rc := checkout(t, ctx, f, map[string]any{"contact_id": cid}, "")
	if rc != code.CartSuccess {
		t.Fatalf("checkout code=%d", rc)
	}
	newOrder := orderIDOf(t, res)

	if st := Availability(ctx); !st.Available || !st.Entry {
		t.Fatalf("授权正常时域名产品线应能卖、有入口: %+v", st)
	}

	// 授权不可用（吊销 / 连续约 14 天连不上 / 域名不符）
	licensed(false)

	// 0. 产品线：不能卖了，但客户中心的入口留着（「我的域名」里续费、改解析，主人 Q84）
	if st := Availability(ctx); st.Available || !st.Entry {
		t.Errorf("授权不可用时域名产品线应「不能卖、入口留着」（available=false、entry=true），得到 %+v", st)
	}
	if v := lineView(ctx, "domain"); v == nil || v.Available || !v.Entry {
		t.Errorf("GET /product-lines 里的域名线应 available=false、entry=true，得到 %+v", v)
	}

	// 1. 新注册挡住：加车回「暂停销售」
	if _, rc := cart_service.ExtAddForTenant(ctx, f.tenantID, &cart_service.ExtAddReq{Items: []cart_service.ExtAddItem{{Kind: CartKind,
		Payload: map[string]any{"name": fmt.Sprintf("dt%dlic2.com", f.ts), "years": 1}}}}); rc != code.DomainSuffixUnsupported {
		t.Errorf("授权不可用时新注册应被挡（%d），得到 %d", code.DomainSuffixUnsupported, rc)
	}

	// 2. 已有域名续费：能建单、付了能续上
	co, e := CreateRenewOrder(ctx, f.tenantID, []int64{d.Id}, 1, "")
	if e != nil {
		t.Fatalf("授权不可用时已有域名应能续费，建单失败: %+v", e)
	}
	if rc := payOnly(ctx, co.OrderID); rc != code.OrderSuccess {
		t.Fatalf("续费单余额支付失败 code=%d", rc)
	}
	runTasks(ctx, f.tenantID)
	if d2, _ := loadDomain(ctx, f.tenantID, d.Id); time.Time(d2.ExpiresAt).Before(exp0.AddDate(1, 0, -1)) {
		t.Errorf("授权不可用时付了钱的续费应照常办完，到期时间 %v → %v；任务：%s", exp0, time.Time(d2.ExpiresAt), taskState(t, f.tenantID, entity.DomainActionRenew))
	}

	// 3. 已有域名改 DNS：照常
	ns, e := SetNameServers(ctx, f.tenantID, []int64{d.Id}, "custom", []string{"ns1.example.org", "ns2.example.org"}, UserActor(f.userID))
	if e != nil || len(ns) != 1 || !ns[0].OK {
		t.Errorf("授权不可用时已有域名应能改 DNS: %v %+v", e, ns)
	} else {
		runTasks(ctx, f.tenantID)
		if v, _ := GetDomain(ctx, f.tenantID, d.Id); v == nil || v.DnsMode != "custom" {
			t.Errorf("授权不可用时改 DNS 任务应照常办完: %+v；任务：%s", v, taskState(t, f.tenantID, entity.DomainActionNameServers))
		}
	}

	// 4. 同步状态：照常
	if _, e := SyncDomain(ctx, f.tenantID, d.Id); e != nil {
		t.Errorf("授权不可用时已有域名应能同步状态: %+v", e)
	}

	// 5. 授权不可用前付了钱的新注册：任务等着（不判失败），说明是授权原因
	if rc := payOnly(ctx, newOrder); rc != code.OrderSuccess {
		t.Fatalf("新注册单余额支付失败 code=%d", rc)
	}
	runTasks(ctx, f.tenantID)
	var st, lastErr string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT status, COALESCE(last_error, '') FROM domain_tasks WHERE tenant_id = $1 AND name = $2 ORDER BY id DESC LIMIT 1`,
		f.tenantID, pendingName).Scan(&st, &lastErr)
	if st != entity.DomainTaskQueued || !strings.Contains(lastErr, "授权不可用") {
		t.Errorf("授权不可用时新注册任务应等着、写明授权原因：status=%s last_error=%q", st, lastErr)
	}

	// 授权恢复：新注册自动接着办
	licensed(true)
	runAll(t, ctx, f.tenantID)
	if nd := domainByName(t, ctx, f.tenantID, pendingName); nd.Status != entity.DomainStatusActive {
		t.Errorf("授权恢复后新注册应接着办完：%s", nd.Status)
	}
}

// lineView 产品线接口（GET /api/v1/product-lines 的固定线来源）里的一条。
func lineView(ctx context.Context, key string) *productline.Status {
	for _, v := range productline.List(ctx) {
		if v.Key == key {
			st := v.Status
			return &st
		}
	}
	return nil
}

func payOnly(ctx context.Context, orderID int64) int {
	return order_service.PayOrderByBalanceSystem(ctx, orderID, "测试余额支付")
}

// runTasks 把本租户到期的任务跑几轮（不要求全部跑完：被挡的任务会留着）。
func runTasks(ctx context.Context, tid int64) {
	for i := 0; i < 8; i++ {
		_, _ = globals.DB.Pool.Exec(ctx, `UPDATE domain_tasks SET next_run_at = NOW() WHERE tenant_id = $1 AND status IN ('queued','polling')`, tid)
		RunDueTasks(ctx)
	}
}

// taskState 某类任务的状态，失败时打出来看。
func taskState(t *testing.T, tid int64, action string) string {
	t.Helper()
	rows, err := globals.DB.Pool.Query(context.Background(),
		`SELECT task_no, status, COALESCE(last_error, '') FROM domain_tasks WHERE tenant_id = $1 AND action = $2 ORDER BY id`, tid, action)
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
