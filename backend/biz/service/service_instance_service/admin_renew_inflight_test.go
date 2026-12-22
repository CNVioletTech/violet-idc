package service_instance_service

// 后台手工续费防重复提交（代码审查 2026-12-10 renew-02）。
//
// 手工续费先在本地延长到期，再当场同步上游（最长 10 分钟，超过 nginx 的 180 秒给浏览器 504）。
// 管理员看到 504、弹窗还开着就再点一次：第二次本地再续一遍、上游排队等第一次做完再按新的本地到期补——
// 本地、上游都续了两遍（手工续费不收客户的钱，多出来的是白送，上游那份是站长付的）。
// 现在同一台机器的手工续费还在进行中时，再提交直接拒绝（防重键放在缓存里，多副本共用 Redis 时也挡得住），
// 第一次做完以后照常可以再续。
//
// 插件用 provision_task_claim_test.go 的 claimRaceFake。需要真实 PostgreSQL（APP_DATABASE_URL）；连不上就跳过。

import (
	"testing"
	"time"

	"Printf/backend_template/biz/model/hertz/service_instance"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
)

func TestAdminRenewRejectsResubmitWhileInProgress(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(claimRaceName)
	ep := f.endpoint(claimRaceName, true)
	crReset()
	si := f.buyActive(f.product(claimRaceName, ep))
	ext := crExt(si)
	l0 := time.Now().Add(240 * time.Hour).Truncate(time.Second)
	hold := make(chan struct{})
	crMu.Lock()
	crDue[ext] = l0
	crHold[ext] = hold // 上游很慢：第一次续费一直不回，直到放行
	crMu.Unlock()
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, si.Id, l0)
	periods := int32(1)
	req := &service_instance.AdminRenewServiceInstanceReq{Id: si.Id, BillingCycle: 1, Periods: &periods}
	expires := func() time.Time {
		var e time.Time
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT expires_at FROM service_instances WHERE id = $1`, si.Id).Scan(&e)
		return e
	}

	// 第一次点「续费」：请求挂在上游（浏览器那边 180 秒后 504，后端接着等）
	done1 := make(chan int, 1)
	go func() {
		c1, _ := WithSyncNotice(ctx)
		_, rc := Get().AdminRenewServiceInstance(c1, app.NewContext(0), req)
		done1 <- rc
	}()
	crWaitEnter(t, ext, 10*time.Second)

	// 管理员看到 504，再点一次
	c2, _ := WithSyncNotice(ctx)
	_, rc2 := Get().AdminRenewServiceInstance(c2, app.NewContext(0), req)
	exp2 := expires()

	close(hold) // 上游回来了
	if rc1 := <-done1; rc1 != code.Success {
		t.Fatalf("第一次续费应成功，得到 %d", rc1)
	}
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var open int
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM provision_tasks WHERE service_instance_id = $1 AND verb = 'renew' AND status IN ('queued','running')`, si.Id).Scan(&open)
		if open == 0 {
			break
		}
		time.Sleep(50 * time.Millisecond)
	}
	crMu.Lock()
	paid := crPaid[ext]
	crMu.Unlock()
	t.Logf("第二次提交 code=%d；本地到期 %s → %s；上游一共续了 %d 期", rc2, l0.Format("2006-01-02"), exp2.Format("2006-01-02"), paid)
	if rc2 != code.AdminRenewInProgress {
		t.Errorf("第一次还在进行中，第二次提交应被拒绝（%d），得到 %d", code.AdminRenewInProgress, rc2)
	}
	if !exp2.Equal(l0.AddDate(0, 1, 0)) || paid != 1 {
		t.Fatalf("管理员本意续 1 个月：本地应到 %s、上游续 1 期；实际本地到 %s、上游续 %d 期",
			l0.AddDate(0, 1, 0).Format("2006-01-02"), exp2.Format("2006-01-02"), paid)
	}

	// 第一次做完以后，再续是正常操作，照常放行
	c3, _ := WithSyncNotice(ctx)
	if _, rc3 := Get().AdminRenewServiceInstance(c3, app.NewContext(0), req); rc3 != code.Success {
		t.Fatalf("上一次续费做完以后再续应成功，得到 %d", rc3)
	}
	if e := expires(); !e.Equal(l0.AddDate(0, 2, 0)) {
		t.Fatalf("再续 1 个月后本地应到 %s，得到 %s", l0.AddDate(0, 2, 0).Format("2006-01-02"), e.Format("2006-01-02"))
	}
}

// 后台手工续费带上弹窗里看到的到期日（expected_expire_at，renew-02 第二轮）：和库里当前到期日按秒比较，
// 一致才续；不一致（上一次其实已经续上了、管理员没刷新又点一次）就拒绝；不带这个字段照旧续（API、脚本兼容）。
// 前端传的是打开弹窗时管理端实例接口给的 expire_at 原文（「2006-01-02 15:04:05」），也接受 RFC 3339。
func TestAdminRenewExpectedExpireAt(t *testing.T) {
	f := newLifecycleFixture(t)
	ctx := f.ctx
	f.enablePlugin(claimRaceName)
	ep := f.endpoint(claimRaceName, true)
	crReset()
	si := f.buyActive(f.product(claimRaceName, ep))
	// 起始到期日固定成明年的 12-31 10:00（和今天几号无关，永远在未来）：以前用「今天 + 10 天」，落在月末的那几天
	// 期望值和逐月续的结果对不上，这条测试按日期间歇失败。固定在月末，每次都把月末顺延这个最容易错的情况走一遍。
	l0 := time.Date(time.Now().Year()+1, time.December, 31, 10, 0, 0, 0, time.Local)
	crMu.Lock()
	crDue[crExt(si)] = l0
	crMu.Unlock()
	f.exec(`UPDATE service_instances SET expires_at = $2 WHERE id = $1`, si.Id, l0)
	periods := int32(1)
	req := &service_instance.AdminRenewServiceInstanceReq{Id: si.Id, BillingCycle: 1, Periods: &periods}
	// 打开续费弹窗时，管理端实例接口给的到期时间
	shown := func() string {
		info, rc := Get().AdminGetServiceInstance(ctx, app.NewContext(0), &service_instance.AdminGetServiceInstanceReq{Id: si.Id})
		if rc != code.Success || info == nil {
			t.Fatalf("读实例详情失败 rc=%d", rc)
		}
		return info.ExpireAt
	}
	renew := func(body string) int {
		c := app.NewContext(0)
		c.Request.Header.SetContentTypeBytes([]byte("application/json"))
		c.Request.SetBody([]byte(body))
		cc, _ := WithSyncNotice(ctx)
		_, rc := Get().AdminRenewServiceInstance(cc, c, req)
		return rc
	}
	expires := func() time.Time {
		var e time.Time
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT expires_at FROM service_instances WHERE id = $1`, si.Id).Scan(&e)
		return e
	}

	// 1. 弹窗里看到的到期日和库里一致：照常续
	opened := shown()
	if rc := renew(`{"billing_cycle":1,"periods":1,"expected_expire_at":"` + opened + `"}`); rc != code.Success {
		t.Fatalf("到期日一致应能续，得到 %d", rc)
	}
	if e := expires(); !e.Equal(l0.AddDate(0, 1, 0)) {
		t.Fatalf("续 1 个月后应到 %s，得到 %s", l0.AddDate(0, 1, 0), e)
	}
	// 2. 管理员没刷新，拿着同一个弹窗再点一次：到期日已经变了，拒绝，不再续
	if rc := renew(`{"billing_cycle":1,"periods":1,"expected_expire_at":"` + opened + `"}`); rc != code.AdminRenewExpiryChanged {
		t.Fatalf("到期日已经变了应拒绝（%d），得到 %d", code.AdminRenewExpiryChanged, rc)
	}
	if e := expires(); !e.Equal(l0.AddDate(0, 1, 0)) {
		t.Fatalf("被拒绝时到期不应再变，得到 %s", e)
	}
	// 3. 刷新后（RFC 3339 也认）再续：一致，照常续
	now := expires()
	if rc := renew(`{"billing_cycle":1,"periods":1,"expected_expire_at":"` + now.Format(time.RFC3339) + `"}`); rc != code.Success {
		t.Fatalf("RFC 3339 的到期日一致应能续，得到 %d", rc)
	}
	// 4. 不带这个字段：照旧续（API、脚本兼容）
	if rc := renew(`{"billing_cycle":1,"periods":1}`); rc != code.Success {
		t.Fatalf("不带 expected_expire_at 应照旧续，得到 %d", rc)
	}
	// 一次一个月地续了 3 次：月末会顺延（12-31 → 1-31 → 3-3 → 4-3，闰年 3-2 → 4-2），不等于一次加 3 个月（3-31）
	three := monthsAfter(l0, 3)
	if three.Equal(l0.AddDate(0, 3, 0)) {
		t.Fatalf("起始到期日 %s 应落在会顺延的月末", l0)
	}
	if e := expires(); !e.Equal(three) {
		t.Fatalf("一共续了 3 次，应到 %s，得到 %s", three, e)
	}
	// 5. 格式认不出：按参数错误拒绝，不续
	if rc := renew(`{"billing_cycle":1,"periods":1,"expected_expire_at":"明天"}`); rc != code.InvalidRequest {
		t.Fatalf("认不出的到期日应按参数错误拒绝，得到 %d", rc)
	}
	if e := expires(); !e.Equal(three) {
		t.Fatalf("参数错误时到期不应变，得到 %s", e)
	}
	t.Logf("弹窗里看到的到期日 %q；最后到期 %s", opened, expires().Format("2006-01-02 15:04:05"))
}
