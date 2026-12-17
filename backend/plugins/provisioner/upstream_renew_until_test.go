package provisioner

// 通用上游「先看上游到期日，不够才续」（复查 M3）：读开放 API 的 expire_at；上游已经够了不续；
// 只续差的期数（一次下单带期数）；续到一半失败 / 付款成功回包丢了，重试不重复续；读不到不盲续；超上限转人工。

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

// fakeUpstreamRenew 有状态的假上游（只管实例到期和续费；不验签名，签名在 newUpstreamServer 里测）。
type fakeUpstreamRenew struct {
	mu               sync.Mutex
	expire           time.Time              // 实例到期时间
	expireRaw        any                    // 非 nil 时 expire_at 原样回它（续费后不会变）
	expireFormat     func(time.Time) string // 非 nil 时 expire_at 按它回当前到期时间（续费后跟着变）
	omit             bool                   // 不给 expire_at
	upMonths         int                    // 上游一期几个月
	pendingPeriods   map[int64]int
	nextOrder        int64
	renewedPeriods   int // 已经在上游续上的期数合计
	renewOrders      int // 续费下单次数
	failPayOnce      bool
	dropPayRespOnce  bool
	fixedDays        int  // >0：上游一期按固定天数往后推（不按日历月）
	freezeExpire     bool // 付款成功但到期时间不变（没生效 / 不马上更新）
	failReadAfterPay bool // 付款后下一次读实例失败
	failReadOnce     bool
	lagReads         int       // >0：付款后的新到期时间要再被读这么多次才看得到（模拟上游开了消息队列、后台异步延长）
	pendingExpire    time.Time // 已付款、还没生效的新到期时间
	lagLeft          int
	reads            int // 读实例次数
}

func (f *fakeUpstreamRenew) handler(w http.ResponseWriter, r *http.Request) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ok := func(data any) {
		b, _ := sonic.Marshal(map[string]any{"code": 10000, "success": true, "data": data})
		_, _ = w.Write(b)
	}
	fail := func(msg string) {
		b, _ := sonic.Marshal(map[string]any{"code": 50000, "success": false, "message": msg})
		_, _ = w.Write(b)
	}
	switch {
	case r.URL.Path == "/api/open/v1/instances/501" && r.Method == http.MethodGet:
		f.reads++
		if f.failReadOnce {
			f.failReadOnce = false
			fail("系统繁忙")
			return
		}
		if !f.pendingExpire.IsZero() {
			if f.lagLeft == 0 {
				f.expire, f.pendingExpire = f.pendingExpire, time.Time{}
			} else {
				f.lagLeft--
			}
		}
		inst := map[string]any{"id": 501, "status": 1, "expire_at": f.expire.In(cstZone).Format("2006-01-02 15:04:05")}
		if f.expireFormat != nil {
			inst["expire_at"] = f.expireFormat(f.expire)
		}
		if f.expireRaw != nil {
			inst["expire_at"] = f.expireRaw
		}
		if f.omit {
			delete(inst, "expire_at")
		}
		ok(inst)
	case r.URL.Path == "/api/open/v1/instances/501/renew" && r.Method == http.MethodPost:
		var body struct {
			Periods int `json:"periods"`
		}
		_ = sonic.ConfigDefault.NewDecoder(r.Body).Decode(&body)
		f.nextOrder++
		f.renewOrders++
		f.pendingPeriods[f.nextOrder] = body.Periods
		ok(map[string]any{"order_id": f.nextOrder})
	case strings.HasPrefix(r.URL.Path, "/api/open/v1/orders/") && strings.HasSuffix(r.URL.Path, "/pay"):
		var id int64
		for oid := range f.pendingPeriods {
			if r.URL.Path == "/api/open/v1/orders/"+itoa64(oid)+"/pay" {
				id = oid
			}
		}
		n, exists := f.pendingPeriods[id]
		if !exists {
			fail("订单不存在")
			return
		}
		if f.failPayOnce {
			f.failPayOnce = false
			fail("余额不足")
			return
		}
		delete(f.pendingPeriods, id)
		switch {
		case f.freezeExpire:
		case f.lagReads > 0:
			f.pendingExpire, f.lagLeft = f.expire.AddDate(0, n*f.upMonths, 0), f.lagReads
		case f.fixedDays > 0:
			f.expire = f.expire.Add(time.Duration(n*f.fixedDays) * 24 * time.Hour)
		default:
			f.expire = f.expire.AddDate(0, n*f.upMonths, 0)
		}
		f.renewedPeriods += n
		if f.failReadAfterPay {
			f.failReadOnce = true
		}
		if f.dropPayRespOnce {
			f.dropPayRespOnce = false
			w.WriteHeader(http.StatusBadGateway) // 付款已经生效，回包丢了
			return
		}
		ok(map[string]any{"pay_status": "paid"})
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

func itoa64(n int64) string {
	b, _ := sonic.Marshal(n)
	return string(b)
}

func TestUpstreamRenewUntil(t *testing.T) {
	start := time.Date(2026, 9, 17, 0, 0, 0, 0, cstZone)
	f := &fakeUpstreamRenew{expire: start, upMonths: 3, pendingPeriods: map[int64]int{}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	p := newTestUpstream(srv.URL)
	ref := plugin.ResourceRef{ExternalID: "501"}
	ctx := context.Background()
	quarterly := map[string]any{"billing_type": "1", "billing_cycle": "2"} // 上游预付费、季付
	target := func(until time.Time, periods int) plugin.RenewTarget {
		return plugin.RenewTarget{Until: until, BillingCycle: "monthly", Periods: periods, Params: quarterly}
	}

	// 1. 上游已经够了（上游自己续过）：不续
	if out, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 0, -1), 1)); err != nil || out.Periods != 0 || f.renewOrders != 0 {
		t.Fatalf("上游已经够了不应续: out=%+v err=%v orders=%d", out, err, f.renewOrders)
	}
	// 2. 本地到期比上游晚 7 个月：上游季付，续 3 期（9 个月），一次下单
	out, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 7, 0), 7))
	if err != nil || out.Periods != 3 || f.renewedPeriods != 3 || f.renewOrders != 1 || !out.UpstreamBefore.Equal(start) {
		t.Fatalf("差 7 个月应续 3 个季度: out=%+v err=%v renewed=%d orders=%d", out, err, f.renewedPeriods, f.renewOrders)
	}
	// 3. 付款失败（没生效）→ 重试只续差的那几期
	f.failPayOnce = true
	until := f.expire.AddDate(0, 1, 0)
	if _, err := p.RenewUntil(ctx, ref, target(until, 1)); err == nil || f.renewedPeriods != 3 {
		t.Fatalf("付款失败应报错且没续上: err=%v renewed=%d", err, f.renewedPeriods)
	}
	if out, err := p.RenewUntil(ctx, ref, target(until, 1)); err != nil || out.Periods != 1 || f.renewedPeriods != 4 {
		t.Fatalf("重试应只续 1 期: out=%+v err=%v renewed=%d", out, err, f.renewedPeriods)
	}
	// 4. 付款成功但回包丢了 → 重试读到上游已延期，不重复续
	f.dropPayRespOnce = true
	until = f.expire.AddDate(0, 1, 0)
	if _, err := p.RenewUntil(ctx, ref, target(until, 1)); err == nil || f.renewedPeriods != 5 {
		t.Fatalf("回包丢了应报错、上游其实已续上: err=%v renewed=%d", err, f.renewedPeriods)
	}
	if out, err := p.RenewUntil(ctx, ref, target(until, 1)); err != nil || out.Periods != 0 || f.renewedPeriods != 5 {
		t.Fatalf("重试时上游已延期，不应再续: out=%+v err=%v renewed=%d", out, err, f.renewedPeriods)
	}
	// 5. 超上限（复查 N3 按时间算）：上游比本地续费前的到期早 13 个月 → 不续，转人工
	if _, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: f.expire.AddDate(0, 14, 0), LocalFrom: f.expire.AddDate(0, 13, 0),
		BillingCycle: "monthly", Periods: 1, Params: quarterly}); !errors.Is(err, plugin.ErrNeedsManual) || f.renewedPeriods != 5 {
		t.Fatalf("上游落后 13 个月应转人工且不续: err=%v", err)
	}
	// 5a. 本地一次续 5 年、上游季付（对齐）：照常自动续 20 期（原来「最多 36 个月」会转人工）
	if out, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: f.expire.AddDate(5, 0, 0), LocalFrom: f.expire,
		BillingCycle: "annually", Periods: 5, Params: quarterly}); err != nil || out.Periods != 20 || f.renewedPeriods != 25 {
		t.Fatalf("本地续 5 年、上游季付应自动续 20 期: out=%+v err=%v renewed=%d", out, err, f.renewedPeriods)
	}
	// 5b. 第一次同步不多续（复查 N1）：上游服务器在 UTC，expire_at 读出来早 8 小时；纯日期按当天 0 点算
	for _, format := range []func(time.Time) string{
		func(t time.Time) string { return t.In(time.UTC).Format("2006-01-02 15:04:05") },
		func(t time.Time) string { return t.In(cstZone).Format("2006-01-02") },
	} {
		f.expireFormat = format
		renewed := f.renewedPeriods
		if out, err := p.RenewUntil(ctx, ref, target(f.expire.AddDate(0, 3, 0), 1)); err != nil || out.Periods != 1 || f.renewedPeriods != renewed+1 {
			t.Fatalf("expire_at=%q 续 1 个季度应只续 1 期: out=%+v err=%v", format(f.expire), out, err)
		}
	}
	f.expireFormat = nil
	// 6. 读不到：没有 expire_at / 格式认不出 → 转人工不续；空值 = 一次性，不续；后付费不读也不续
	f.omit = true
	if _, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(3, 0, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("没有 expire_at 应转人工: %v", err)
	}
	f.omit, f.expireRaw = false, "2026/09/17"
	if _, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(3, 0, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("expire_at 认不出应转人工: %v", err)
	}
	// 远得不合理（复查 N4）→ 转人工、不当成「已经够了」
	f.expireRaw = "9999-12-31 23:59:59"
	if _, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(0, 1, 0), 1)); !errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("expire_at 远得不合理应转人工: %v", err)
	}
	f.expireRaw = ""
	if out, err := p.RenewUntil(ctx, ref, target(time.Now().AddDate(3, 0, 0), 1)); err != nil || !out.NoExpiry {
		t.Fatalf("expire_at 为空（一次性）应不续: out=%+v err=%v", out, err)
	}
	f.expireRaw = nil
	orders := f.renewOrders
	if out, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: time.Now().AddDate(3, 0, 0), BillingCycle: "monthly", Periods: 1}); err != nil || !out.NoExpiry || f.renewOrders != orders {
		t.Fatalf("后付费不应续: out=%+v err=%v", out, err)
	}
	if f.renewOrders != orders {
		t.Fatalf("读不到到期日时不应下续费单: %d → %d", orders, f.renewOrders)
	}
}

func TestUpstreamTime(t *testing.T) {
	want := time.Date(2026, 9, 17, 8, 30, 0, 0, cstZone)
	for _, s := range []string{"2026-09-17 08:30:00", "2026-09-17T08:30:00+08:00", "2026-09-17T00:30:00Z"} {
		if got, ok := upstreamTime(s, cstZone); !ok || !got.Equal(want) {
			t.Errorf("upstreamTime(%q, cstZone) = %v %v，想要 %v", s, got, ok, want)
		}
	}
	for _, s := range []string{"2026/09/17", "next week", ""} {
		if _, ok := upstreamTime(s, cstZone); ok {
			t.Errorf("upstreamTime(%q, cstZone) 应认不出", s)
		}
	}
}

// 通用上游一次调用带期数，续完重读一次 expire_at 核对（复查第三轮 S-B）：对得上照常；上游按固定天数续、
// 续完还不够，或者到期时间没变，转待人工（不自动再续）；重读失败是普通错误，重试时先读再续，不会重复续。
func TestUpstreamRenewVerify(t *testing.T) {
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "501"}
	quarterly := map[string]any{"billing_type": "1", "billing_cycle": "2"}
	newCase := func(start time.Time) (*fakeUpstreamRenew, *upstreamPlugin) {
		f := &fakeUpstreamRenew{expire: start, upMonths: 3, pendingPeriods: map[int64]int{}}
		srv := httptest.NewServer(http.HandlerFunc(f.handler))
		t.Cleanup(srv.Close)
		return f, newTestUpstream(srv.URL)
	}
	start := time.Date(2027, 7, 1, 14, 30, 0, 0, cstZone)
	target := func(until time.Time) plugin.RenewTarget {
		return plugin.RenewTarget{Until: until, LocalFrom: start, BillingCycle: "quarterly", Periods: 1, Params: quarterly}
	}

	// 上游按日历季度续：对得上，结果里的新到期是重读到的
	f, p := newCase(start)
	if out, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 3, 0))); err != nil || out.Periods != 1 || !out.UpstreamAfter.Equal(f.expire) {
		t.Fatalf("按日历续应对得上: out=%+v err=%v", out, err)
	}

	// 上游按 90 天一期续：07-01 起一个季度 92 天，续完还差 2 天 → 转待人工，不自动再续
	f, p = newCase(start)
	f.fixedDays = 90
	if _, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 3, 0))); !errors.Is(err, plugin.ErrNeedsManual) || f.renewOrders != 1 {
		t.Fatalf("续完还不够应转人工、只下 1 次单: orders=%d err=%v", f.renewOrders, err)
	}

	// 付了款到期时间一直没变：隔一会儿重读几次仍没变，转待人工
	shortSettle(t)
	f, p = newCase(start)
	f.freezeExpire = true
	if _, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 3, 0))); !errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("到期时间没变应转人工: %v", err)
	}

	// 续完重读失败：普通错误；重试先读到已续上的，不再续
	f, p = newCase(start)
	f.failReadAfterPay = true
	if _, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 3, 0))); err == nil || errors.Is(err, plugin.ErrNeedsManual) {
		t.Fatalf("重读失败应是普通错误: %v", err)
	}
	f.failReadAfterPay = false
	if out, err := p.RenewUntil(ctx, ref, target(start.AddDate(0, 3, 0))); err != nil || out.Periods != 0 || f.renewOrders != 1 {
		t.Fatalf("重试时上游已续上，不应再续: out=%+v orders=%d err=%v", out, f.renewOrders, err)
	}
}

// 上游开了消息队列、续费在后台异步处理（复查第四轮 N-1）：付完款马上读还是旧值，隔一会儿再读才变。
// 前两次读到旧值、第三次读到新值 → 算续上了，不转人工；一直是旧值 → 读满次数后转人工；两种都只下 1 次单。
func TestUpstreamRenewWaitsForAsyncUpstream(t *testing.T) {
	shortSettle(t)
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "501"}
	quarterly := map[string]any{"billing_type": "1", "billing_cycle": "2"}
	start := time.Date(2027, 7, 1, 14, 30, 0, 0, cstZone)
	target := plugin.RenewTarget{Until: start.AddDate(0, 3, 0), LocalFrom: start, BillingCycle: "quarterly", Periods: 1, Params: quarterly}
	newCase := func() (*fakeUpstreamRenew, *upstreamPlugin) {
		f := &fakeUpstreamRenew{expire: start, upMonths: 3, pendingPeriods: map[int64]int{}}
		srv := httptest.NewServer(http.HandlerFunc(f.handler))
		t.Cleanup(srv.Close)
		return f, newTestUpstream(srv.URL)
	}

	// 前两次读到旧值、第三次读到新值
	f, p := newCase()
	f.lagReads = 2
	out, err := p.RenewUntil(ctx, ref, target)
	if err != nil || out.Periods != 1 || !out.UpstreamAfter.Equal(start.AddDate(0, 3, 0)) || f.renewOrders != 1 {
		t.Fatalf("隔一会儿读到新值应算续上: out=%+v err=%v orders=%d", out, err, f.renewOrders)
	}
	if f.reads != 1+3 { // 续之前读 1 次 + 续完读 3 次
		t.Fatalf("续完应读到第 3 次才看到新值，共读 4 次，实际 %d 次", f.reads)
	}

	// 一直是旧值：续完读 1 + 间隔数 次后转人工
	f, p = newCase()
	f.freezeExpire = true
	if _, err := p.RenewUntil(ctx, ref, target); !errors.Is(err, plugin.ErrNeedsManual) || f.renewOrders != 1 {
		t.Fatalf("一直是旧值应转人工、只下 1 次单: orders=%d err=%v", f.renewOrders, err)
	}
	if want := 1 + 1 + len(plugin.RenewSettleDelays); f.reads != want {
		t.Fatalf("续完应重读 %d 次后才判，共读 %d 次，实际 %d 次", 1+len(plugin.RenewSettleDelays), want, f.reads)
	}
}
