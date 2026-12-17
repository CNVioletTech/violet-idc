package provisioner

// 上游时区（复查第四轮 N-2）：老魔方财务、通用上游不带时区的时间按接入点配置的「上游时区」解析，没配按东八区。
//
// 上游服务器在 UTC 时，东八区 0–8 点到期的机器，上游给的是前一天的日期；按东八区 0 点算比真实到期早 1 天多，
// 第一次续费同步多续一期。配成 UTC 后按 UTC 解析，东八区 0 点、7 点、9 点到期的都只续 1 期。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestUpstreamLocation(t *testing.T) {
	for _, c := range []struct {
		in     string
		offset int // 秒
		ok     bool
	}{
		{"", 8 * 3600, true}, {"+08:00", 8 * 3600, true}, {"UTC+8", 8 * 3600, true},
		{"+00:00", 0, true}, {"UTC", 0, true}, {"z", 0, true}, {"GMT", 0, true},
		{"+09:00", 9 * 3600, true}, {"-05:00", -5 * 3600, true}, {"+05:30", 5*3600 + 1800, true}, {"-0800", -8 * 3600, true},
		{"+15:00", 0, false}, {"+08:75", 0, false}, {"Mars/Base", 0, false}, {"东八区", 0, false},
	} {
		loc, err := upstreamLocation(c.in)
		if (err == nil) != c.ok {
			t.Errorf("upstreamLocation(%q) err=%v，想要 ok=%v", c.in, err, c.ok)
			continue
		}
		if c.ok {
			if _, off := time.Date(2027, 1, 10, 0, 0, 0, 0, loc).Zone(); off != c.offset {
				t.Errorf("upstreamLocation(%q) 偏移 %d 秒，想要 %d", c.in, off, c.offset)
			}
		}
	}
	// IANA 名：主机装了时区库就认（macOS / 常见 Linux 都有）
	if loc, err := upstreamLocation("Asia/Tokyo"); err == nil {
		if _, off := time.Date(2027, 1, 10, 0, 0, 0, 0, loc).Zone(); off != 9*3600 {
			t.Errorf("Asia/Tokyo 偏移应是 +9，得到 %d", off)
		}
	}
	// 配置项的每个选项都认得出，默认值是东八区
	for _, m := range []plugin.Manifest{(&mofangFinancePlugin{}).Manifest(), (&upstreamPlugin{}).Manifest()} {
		var f *plugin.ConfigField
		for i := range m.ConfigSchema {
			if m.ConfigSchema[i].Key == upstreamTZKey {
				f = &m.ConfigSchema[i]
			}
		}
		if f == nil || f.Required || f.Default != "+08:00" {
			t.Fatalf("%s 接入点配置应有可选的「上游时区」、默认 +08:00: %+v", m.Name, f)
		}
		for _, o := range f.Options {
			if _, err := upstreamLocation(o.Value); err != nil {
				t.Errorf("%s 上游时区选项 %q 认不出: %v", m.Name, o.Value, err)
			}
		}
	}
}

func TestParseWithUpstreamTimezone(t *testing.T) {
	utc := time.UTC
	// 纯日期按上游时区的当天 0 点
	if got, ok := financeDueDate("2027-01-09", utc); !ok || !got.Equal(time.Date(2027, 1, 9, 0, 0, 0, 0, utc)) {
		t.Fatalf("纯日期按 UTC 0 点: %v %v", got, ok)
	}
	// 带时间的按上游时区
	if got, ok := financeDueDate("2027-01-09 23:02:00", utc); !ok || !got.Equal(time.Date(2027, 1, 10, 7, 2, 0, 0, cstZone)) {
		t.Fatalf("带时间按 UTC: %v %v", got, ok)
	}
	// Unix 秒不受时区影响
	if got, ok := financeDueDate(float64(1800000000), utc); !ok || got.Unix() != 1800000000 {
		t.Fatalf("Unix 秒不受时区影响: %v %v", got, ok)
	}
	if got, ok := upstreamTime("2027-01-09 23:02:00", utc); !ok || !got.Equal(time.Date(2027, 1, 10, 7, 2, 0, 0, cstZone)) {
		t.Fatalf("通用上游带时间按 UTC: %v %v", got, ok)
	}
	// RFC3339 自带时区，不看配置
	if got, ok := upstreamTime("2027-01-10T07:02:00+08:00", utc); !ok || !got.Equal(time.Date(2027, 1, 10, 7, 2, 0, 0, cstZone)) {
		t.Fatalf("RFC3339 不看配置: %v %v", got, ok)
	}
	// 老财务监控图的时间也按上游时区（以前按本站进程的时区）
	if got := mfChartTime("2027-01-09 23:02:00", utc); got != time.Date(2027, 1, 10, 7, 2, 0, 0, cstZone).Unix() {
		t.Fatalf("监控图时间按 UTC: %v", time.Unix(got, 0))
	}
}

// 老魔方财务：上游服务器在 UTC、只给日期，接入点配成 UTC，东八区 0 点、7 点、9 点到期的机器第一次同步都只续 1 期。
func TestFinance_RenewUpstreamTimezoneUTC(t *testing.T) {
	shortReplayWindow(t)
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "321"}
	run := func(tz string, clock int, cycle string, months int) (*plugin.RenewOutcome, int, error) {
		f, srv := newFakeFinance(t)
		local := time.Date(2027, 1, 10, clock, 0, 0, 0, cstZone) // 本地原到期（东八区）
		h := &ffHost{id: 321, status: "Active", paid: true, due: local.Add(2 * time.Minute), dueFormat: "2006-01-02", dueLoc: time.UTC}
		f.hosts[h.id] = h
		cfg := financeTestConfig(srv.URL, false)
		if tz != "" {
			cfg[upstreamTZKey] = tz
		}
		p := (&mofangFinancePlugin{}).WithConfig(cfg).(*mofangFinancePlugin)
		out, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: local.AddDate(0, months, 0), LocalFrom: local, BillingCycle: cycle, Periods: 1})
		return out, h.renewed, err
	}
	for _, clock := range []int{0, 7, 9} {
		for _, c := range []struct {
			cycle  string
			months int
		}{{"monthly", 1}, {"annually", 12}} {
			name := fmt.Sprintf("东八区 %02d:00 到期、%s", clock, c.cycle)
			out, renewed, err := run("+00:00", clock, c.cycle, c.months)
			if err != nil || out.Periods != 1 || renewed != 1 {
				t.Errorf("%s：接入点配成 UTC，第一次同步应只续 1 期，得到 %d 期 out=%+v err=%v", name, renewed, out, err)
			}
		}
	}
	// 对照：同样的上游，接入点没配时区（按东八区解析），东八区 7 点到期的第一次同步多续一期——这就是要配时区的原因
	if out, renewed, err := run("", 7, "monthly", 1); err != nil || renewed != 2 {
		t.Errorf("没配时区时应能看到多续一期（对照）: renewed=%d out=%+v err=%v", renewed, out, err)
	}
	// 时区配置认不出：转待人工，不续（不悄悄按东八区续）
	if _, renewed, err := run("Mars/Base", 7, "monthly", 1); !errors.Is(err, plugin.ErrNeedsManual) || renewed != 0 {
		t.Errorf("时区配置认不出应转人工、不续: renewed=%d err=%v", renewed, err)
	}
}

// 通用上游：上游服务器在 UTC，expire_at 不带时区按 UTC 格式化；接入点配成 UTC，东八区 0 点、7 点、9 点到期的都只续 1 期，
// 读到的上游到期就是真实时刻（不再差 8 小时）。
func TestUpstreamRenewUpstreamTimezoneUTC(t *testing.T) {
	ctx := context.Background()
	ref := plugin.ResourceRef{ExternalID: "501"}
	quarterly := map[string]any{"billing_type": "1", "billing_cycle": "2"}
	for _, format := range []struct {
		name string
		fn   func(time.Time) string
	}{
		{"带时间", func(t time.Time) string { return t.In(time.UTC).Format("2006-01-02 15:04:05") }},
		{"纯日期", func(t time.Time) string { return t.In(time.UTC).Format("2006-01-02") }},
	} {
		for _, clock := range []int{0, 7, 9} {
			local := time.Date(2027, 1, 10, clock, 0, 0, 0, cstZone)
			f := &fakeUpstreamRenew{expire: local.Add(2 * time.Minute), upMonths: 3, pendingPeriods: map[int64]int{}, expireFormat: format.fn}
			srv := httptest.NewServer(http.HandlerFunc(f.handler))
			p := newTestUpstream(srv.URL)
			p.cfgOverride[upstreamTZKey] = "+00:00"
			out, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: local.AddDate(0, 3, 0), LocalFrom: local, BillingCycle: "quarterly", Periods: 1, Params: quarterly})
			srv.Close()
			name := fmt.Sprintf("%s、东八区 %02d:00 到期", format.name, clock)
			if err != nil || out.Periods != 1 || f.renewedPeriods != 1 {
				t.Errorf("%s：接入点配成 UTC，第一次同步应只续 1 期，得到 %d 期 err=%v", name, f.renewedPeriods, err)
				continue
			}
			if format.name == "带时间" && !out.UpstreamBefore.Equal(local.Add(2*time.Minute)) {
				t.Errorf("%s：读到的上游原到期应是真实时刻 %s，得到 %s", name, local.Add(2*time.Minute), out.UpstreamBefore)
			}
		}
	}
	// 时区配置认不出：转待人工，不续
	f := &fakeUpstreamRenew{expire: time.Date(2027, 1, 10, 7, 2, 0, 0, cstZone), upMonths: 3, pendingPeriods: map[int64]int{}}
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	defer srv.Close()
	p := newTestUpstream(srv.URL)
	p.cfgOverride[upstreamTZKey] = "东八区"
	if _, err := p.RenewUntil(ctx, ref, plugin.RenewTarget{Until: f.expire.AddDate(0, 3, 0), BillingCycle: "quarterly", Periods: 1, Params: quarterly}); !errors.Is(err, plugin.ErrNeedsManual) || f.renewOrders != 0 {
		t.Errorf("时区配置认不出应转人工、不续: orders=%d err=%v", f.renewOrders, err)
	}
}
