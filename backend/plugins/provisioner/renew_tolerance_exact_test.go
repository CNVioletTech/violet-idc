package provisioner

// #100 第 4 项（#40 调研第五节）：到期时间是 Unix 秒的上游——魔方 V10 的 due_time、老魔方财务的 nextduedate
// （真实站点实测 Unix 秒、带时分秒）——判断「上游已经够了」的容差从 24 小时收到 1 小时（plugin.RenewToleranceExact）；
// 老财务的 Unix 秒不看接入点的「上游时区」。字符串时间（通用上游、老财务万一给的日期字符串）照旧 24 小时。
//
// 假上游走进程内的 handlerTransport（塞进插件的 mfapi 客户端），不起 TCP 端口、不连任何真实上游。

import (
	"context"
	"errors"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestV10RenewToleranceOneHour(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	f, srv := newFakeZJMF(t)
	p := (&zjmfPlugin{}).WithConfig(zjmfTestConfig(srv.URL, false)).(*zjmfPlugin)
	c, err := p.api()
	if err != nil {
		t.Fatal(err)
	}
	c.Transport = handlerTransport{srv.Config.Handler}
	if _, err := p.Provision(ctx, zjmfTestRequest("INS-ZJMF-TOL")); err != nil {
		t.Fatal(err)
	}
	h := f.hosts[456]
	ref := plugin.ResourceRef{ExternalID: "456"}
	due := func() time.Time { return time.Unix(h.dueTime(), 0) }
	renew := func(until time.Time) (*plugin.RenewOutcome, error) {
		return p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: until, BillingCycle: "monthly", Periods: 1})
	}

	// 上游只比本地新到期早 30 分钟：在 1 小时以内，算够，不续
	if out, err := renew(due().Add(30 * time.Minute)); err != nil || out.Periods != 0 || h.renewed != 0 {
		t.Fatalf("早 30 分钟应算够、不续: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	// 上游比本地新到期早 12 小时：以前 1 天以内都算够（上游早停 12 小时），现在再续一期
	out, err := renew(due().Add(12 * time.Hour))
	t.Logf("早 12 小时：out=%+v err=%v renewed=%d", out, err, h.renewed)
	if err != nil || out.Periods != 1 || h.renewed != 1 {
		t.Fatalf("早 12 小时（due_time 是 Unix 秒）应再续一期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
}

func TestFinanceRenewToleranceOneHour(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "321"}
	local := time.Date(2027, 1, 10, 14, 30, 0, 0, cstZone) // 本地新到期
	run := func(h *ffHost, cfgPatch map[string]string) (*plugin.RenewOutcome, error) {
		t.Helper()
		f, srv := newFakeFinance(t)
		f.hosts[h.id] = h
		cfg := financeTestConfig(srv.URL, false)
		for k, v := range cfgPatch {
			cfg[k] = v
		}
		p := (&mofangFinancePlugin{}).WithConfig(cfg).(*mofangFinancePlugin)
		c, err := p.api()
		if err != nil {
			t.Fatal(err)
		}
		c.Transport = handlerTransport{srv.Config.Handler}
		return p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: local, LocalFrom: local.AddDate(0, -1, 0), BillingCycle: "monthly", Periods: 1})
	}

	// nextduedate 是 Unix 秒、比本地新到期早 30 分钟：算够，不续
	h := &ffHost{id: 321, status: "Active", paid: true, due: local.Add(-30 * time.Minute)}
	if out, err := run(h, nil); err != nil || out.Periods != 0 || h.renewed != 0 {
		t.Fatalf("Unix 秒早 30 分钟应算够: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	// Unix 秒、早 12 小时：再续一期（以前算够，上游早停 12 小时）
	h = &ffHost{id: 321, status: "Active", paid: true, due: local.Add(-12 * time.Hour)}
	out, err := run(h, nil)
	t.Logf("Unix 秒早 12 小时：out=%+v err=%v renewed=%d", out, err, h.renewed)
	if err != nil || out.Periods != 1 || h.renewed != 1 {
		t.Fatalf("Unix 秒早 12 小时应再续一期: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	// Unix 秒不看「上游时区」：那一项配错了也照常续费同步（以前转待人工）
	h = &ffHost{id: 321, status: "Active", paid: true, due: local.Add(-30 * time.Minute)}
	if out, err := run(h, map[string]string{upstreamTZKey: "Mars/Base"}); err != nil || errors.Is(err, plugin.ErrNeedsManual) || out.Periods != 0 {
		t.Fatalf("Unix 秒不该因为上游时区配置认不出转人工: out=%+v err=%v", out, err)
	}
	// 日期字符串（兼容）：照旧按 24 小时容差、看上游时区——只给日期、早 14.5 小时算够
	h = &ffHost{id: 321, status: "Active", paid: true, due: local, dueFormat: "2006-01-02"}
	if out, err := run(h, nil); err != nil || out.Periods != 0 || h.renewed != 0 {
		t.Fatalf("日期字符串照旧按 1 天容差算够: out=%+v err=%v renewed=%d", out, err, h.renewed)
	}
	h = &ffHost{id: 321, status: "Active", paid: true, due: local, dueFormat: "2006-01-02"}
	if _, err := run(h, map[string]string{upstreamTZKey: "Mars/Base"}); !errors.Is(err, plugin.ErrNeedsManual) || h.renewed != 0 {
		t.Fatalf("日期字符串时上游时区认不出照旧转人工: err=%v renewed=%d", err, h.renewed)
	}
}
