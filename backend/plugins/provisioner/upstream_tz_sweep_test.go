package provisioner

// 上游时区全钟点扫描（复查第四轮 N-2 的补充自测）：上游服务器在 UTC / UTC+9 / UTC-5 / 东八区，按自己的时区给到期日
// （纯日期或不带时区的时间），接入点配成同一个时区。本地到期在东八区 0:30–23:30 的每个整点半，月付、季付、年付
// 第一次同步都只续 1 期；续完上游真实到期不比本地新到期早超过 1 天；读到的到期日只会偏早、不会偏晚。

import (
	"context"
	"testing"
	"time"

	"Printf/backend_template/pkg/plugin"
)

func TestUpstreamTimezoneSweep(t *testing.T) {
	zones := []struct {
		cfg string
		loc *time.Location
	}{
		{"+00:00", time.UTC},
		{"+09:00", time.FixedZone("UTC+9", 9*3600)},
		{"-05:00", time.FixedZone("UTC-5", -5*3600)},
		{"+08:00", cstZone},
	}
	formats := []struct {
		name   string
		layout string
		parse  func(string, *time.Location) (time.Time, bool)
	}{
		{"老财务纯日期", "2006-01-02", func(s string, l *time.Location) (time.Time, bool) { return financeDueDate(s, l) }},
		{"通用上游带时间", "2006-01-02 15:04:05", upstreamTime},
	}
	misread := 0 // 对照：上游在 UTC、接入点没配（按东八区解析）时，纯日期第一次同步多续的钟点数
	for _, z := range zones {
		loc, err := upstreamLocation(z.cfg)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range formats {
			for _, c := range []struct {
				name   string
				months int
			}{{"月付", 1}, {"季付", 3}, {"年付", 12}} {
				for h := 0; h < 24; h++ {
					local := time.Date(2027, 1, 10, h, 30, 0, 0, cstZone)
					trueDue := local.Add(2 * time.Minute) // 上游比本地晚 2 分钟下单
					// 上游按自己时区的日历续一期，按自己的时区显示
					show := func(t time.Time) string { return t.In(z.loc).Format(f.layout) }
					read := func(l *time.Location) func() (time.Time, error) {
						return func() (time.Time, error) {
							got, ok := f.parse(show(trueDue), l)
							if !ok {
								t.Fatalf("解析不了 %q", show(trueDue))
							}
							if got.After(trueDue) {
								t.Fatalf("%s/%s：读到的 %s 比真实到期 %s 晚（应只偏早）", z.cfg, f.name, got, trueDue)
							}
							return got, nil
						}
					}
					renewOne := func() error { trueDue = trueDue.In(z.loc).AddDate(0, c.months, 0); return nil }
					until := local.AddDate(0, c.months, 0)
					from, _ := read(loc)()
					at := plugin.MonthsStep(from, c.months)
					out, err := plugin.RenewOneByOne(context.Background(), from, plugin.RenewTarget{Until: until, LocalFrom: local}, at, read(loc), renewOne)
					if err != nil || out.Periods != 1 {
						t.Errorf("上游在 %s、%s、%s、东八区 %02d:30 到期：第一次同步应只续 1 期，得到 %+v err=%v", z.cfg, f.name, c.name, h, out, err)
						continue
					}
					if early := until.Sub(trueDue); early > plugin.RenewTolerance {
						t.Errorf("上游在 %s、%s、%s、东八区 %02d:30 到期：续完上游比本地早停 %s，超过 1 天", z.cfg, f.name, c.name, h, early)
					}

					// 对照：上游在 UTC、给纯日期，接入点没配时区（按东八区解析）
					if z.cfg == "+00:00" && f.layout == "2006-01-02" && c.months == 1 {
						trueDue = local.Add(2 * time.Minute)
						wrong := func() (time.Time, error) { got, _ := f.parse(show(trueDue), cstZone); return got, nil }
						from, _ := wrong()
						if out, err := plugin.RenewOneByOne(context.Background(), from, plugin.RenewTarget{Until: until, LocalFrom: local},
							plugin.MonthsStep(from, 1), wrong, renewOne); err == nil && out.Periods > 1 {
							misread++
						}
					}
				}
			}
		}
	}
	if misread != 8 {
		t.Fatalf("对照：上游在 UTC 而按东八区解析时，应正好是东八区 0–7 点那 8 个钟点多续一期，得到 %d 个", misread)
	}
	t.Logf("对照：没配上游时区时，东八区 0–7 点到期的 %d 个钟点第一次同步多续一期；配对了全部只续 1 期", misread)
}
