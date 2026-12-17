package provisioner

// 老财务上游的流量用量（2.6.1 #110 B5）。12-11 用 API 令牌实测：
//
//	GET host/header?host_id=                          → data.host_data.bwusage（已用 GB）/ bwlimit（额度 GB）
//	GET host/trafficusage?id=&start=YYYY-MM-DD&end=   → data = [{time: "2026-12-01", in: 15.13, out: 15.31}]（GB）

import (
	"context"
	"math"
	"net/http"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.TrafficUsageSource = (*mofangFinancePlugin)(nil)

// TrafficUsage 实现 plugin.TrafficUsageSource。
func (p *mofangFinancePlugin) TrafficUsage(ctx context.Context, ref plugin.ResourceRef, q plugin.TrafficQuery) (*plugin.TrafficUsage, error) {
	c, err := p.api()
	if err != nil {
		return nil, err
	}
	hd, err := p.hostHeader(ctx, c, ref.ExternalID)
	if err != nil {
		return nil, err
	}
	out := &plugin.TrafficUsage{
		UsedGB:         math.Max(0, anyToFloat(hd["bwusage"])),
		QuotaGB:        math.Max(0, anyToFloat(hd["bwlimit"])),
		DailySupported: true,
		Daily:          []plugin.TrafficDay{},
	}
	if !q.Daily {
		return out, nil
	}
	form := map[string]any{"id": strings.TrimSpace(ref.ExternalID)}
	if q.Start != "" {
		form["start"] = q.Start
	}
	if q.End != "" {
		form["end"] = q.End
	}
	r, err := c.Call(ctx, http.MethodGet, "host/trafficusage", form)
	if err != nil {
		return nil, err
	}
	if !r.OK() {
		return nil, r.Error("mofang_finance: 读取每日流量失败")
	}
	for _, itAny := range r.List("data") {
		it, _ := itAny.(map[string]any)
		if it == nil {
			continue
		}
		day := strings.TrimSpace(anyToStr(it["time"]))
		if len(day) > 10 {
			day = day[:10]
		}
		if day == "" {
			continue
		}
		out.Daily = append(out.Daily, plugin.TrafficDay{Date: day, InGB: math.Max(0, anyToFloat(it["in"])), OutGB: math.Max(0, anyToFloat(it["out"]))})
	}
	return out, nil
}
