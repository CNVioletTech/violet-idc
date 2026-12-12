package service_instance_service

// 实例流量用量（2.6.1 #110 B5）：已用 / 额度（GB）+ 按天进 / 出（GB）。两版都有。
//
//   - 渠道实现 plugin.TrafficUsageSource（老魔方财务）：现查上游，source=upstream；
//   - 渠道实现 plugin.TrafficReporter（魔方云，批量指标里报本周期已用）：已用取本地采集表最近一次采样，
//     额度取实例规格 traffic_quota_gb，没有按天，source=metrics；没有采样但配了额度时只回额度、已用为 null，
//     source=quota_only（新实例的 identifier 是 INS 编号，本地采集对不上，主人 12-12 定这版不修采集）；
//   - 其余渠道（Proxmox / pvecloud 只报带宽）：没有。

import (
	"context"
	"errors"
	"math"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// TrafficMaxDays 按天数据一次最多查几天。
const TrafficMaxDays = 92

// TrafficView GET /:id/traffic 的响应。拿不到已用量时 UsedGB / RemainingGB / UsedPercent 为 null。
type TrafficView struct {
	Source         string              `json:"source"` // upstream / metrics / quota_only
	UsedGB         *float64            `json:"used_gb"`
	QuotaGB        float64             `json:"quota_gb"`
	RemainingGB    *float64            `json:"remaining_gb"`
	UsedPercent    *float64            `json:"used_percent"`
	UpdatedAt      string              `json:"updated_at"`
	DailySupported bool                `json:"daily_supported"`
	Start          string              `json:"start"`
	End            string              `json:"end"`
	Daily          []plugin.TrafficDay `json:"daily"`
}

// ErrTrafficRange 查询区间不对（格式、先后、跨度）。
var ErrTrafficRange = errors.New("traffic: bad range")

// ResolveTrafficRange 填默认值并校验：start / end 是 YYYY-MM-DD，默认本月 1 号到今天；start ≤ end，跨度 ≤ 92 天。
func ResolveTrafficRange(start, end string, now time.Time) (string, string, error) {
	const layout = "2006-01-02"
	var s, e time.Time
	var err error
	if end == "" {
		e = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
	} else if e, err = time.Parse(layout, end); err != nil {
		return "", "", ErrTrafficRange
	}
	if start == "" {
		s = time.Date(e.Year(), e.Month(), 1, 0, 0, 0, 0, time.UTC)
	} else if s, err = time.Parse(layout, start); err != nil {
		return "", "", ErrTrafficRange
	}
	if s.After(e) || e.Sub(s) > (TrafficMaxDays-1)*24*time.Hour {
		return "", "", ErrTrafficRange
	}
	return s.Format(layout), e.Format(layout), nil
}

func round2(v float64) float64 { return math.Round(v*100) / 100 }

// trafficSample 本地采集表里这台实例最近一次的「本周期已用」。
func trafficSample(ctx context.Context, siID int64) (usedGB float64, at time.Time, ok bool) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return 0, time.Time{}, false
	}
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT traffic_used_gb::float8, collected_at FROM instance_metrics
		 WHERE service_instance_id = $1 ORDER BY collected_at DESC LIMIT 1`, siID).Scan(&usedGB, &at)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) {
			hlog.CtxWarnf(ctx, "traffic: sample si=%d: %v", siID, err)
		}
		return 0, time.Time{}, false
	}
	return usedGB, at, true
}

// specFloat 实例规格里的数字（缺省 0）。
func specFloat(si *entity.ServiceInstance, key string) float64 {
	m, ok := any(si.Specs).(map[string]any)
	if !ok {
		return 0
	}
	switch v := m[key].(type) {
	case float64:
		return v
	case int64:
		return float64(v)
	case int:
		return float64(v)
	case string:
		if f, err := strconv.ParseFloat(strings.TrimSpace(v), 64); err == nil {
			return f
		}
	}
	return 0
}

// trafficCapable 这台实例有没有流量用量（/capabilities 的 traffic）。pp 是已解析好的渠道。
func trafficCapable(ctx context.Context, si *entity.ServiceInstance, pp plugin.ProvisionerPlugin) bool {
	if _, ok := pp.(plugin.TrafficUsageSource); ok {
		return true
	}
	if tr, ok := pp.(plugin.TrafficReporter); ok && tr.ReportsTrafficUsed() {
		if specFloat(si, "traffic_quota_gb") > 0 {
			return true
		}
		_, _, has := trafficSample(ctx, si.Id)
		return has
	}
	return false
}

// VMTraffic 查流量用量。start / end 由 ResolveTrafficRange 校验过。
func VMTraffic(ctx context.Context, si *entity.ServiceInstance, start, end string, daily bool) (*TrafficView, int) {
	pp, ref, ret := boundPlugin(ctx, si)
	if ret != code.Success {
		return nil, ret
	}
	view := &TrafficView{Start: start, End: end, Daily: []plugin.TrafficDay{}}
	setUsed := func(used float64) {
		u := round2(math.Max(0, used))
		view.UsedGB = &u
		rem, pct := 0.0, 0.0
		if view.QuotaGB > 0 {
			rem = round2(math.Max(0, view.QuotaGB-u))
			pct = round2(math.Min(100, u/view.QuotaGB*100))
		}
		view.RemainingGB, view.UsedPercent = &rem, &pct
	}
	if src, ok := pp.(plugin.TrafficUsageSource); ok {
		tu, err := src.TrafficUsage(ctx, ref, plugin.TrafficQuery{Start: start, End: end, Daily: daily})
		if err != nil {
			noteChannelErr(ctx, err)
			hlog.CtxWarnf(ctx, "traffic: si=%d: %v", si.Id, err)
			return nil, code.VMStatusFailed
		}
		view.Source = "upstream"
		view.QuotaGB = round2(math.Max(0, tu.QuotaGB))
		setUsed(tu.UsedGB)
		view.UpdatedAt = time.Now().Format(time.RFC3339)
		view.DailySupported = tu.DailySupported
		if daily {
			for _, d := range tu.Daily {
				view.Daily = append(view.Daily, plugin.TrafficDay{Date: d.Date, InGB: round2(d.InGB), OutGB: round2(d.OutGB)})
			}
		}
		return view, code.Success
	}
	tr, ok := pp.(plugin.TrafficReporter)
	if !ok || !tr.ReportsTrafficUsed() {
		return nil, code.VMFeatureUnsupported
	}
	view.QuotaGB = round2(math.Max(0, specFloat(si, "traffic_quota_gb")))
	used, at, has := trafficSample(ctx, si.Id)
	switch {
	case has:
		view.Source = "metrics"
		setUsed(used)
		view.UpdatedAt = at.Format(time.RFC3339)
	case view.QuotaGB > 0:
		view.Source = "quota_only" // 拿不到已用量：只回额度，已用 / 剩余 / 百分比为 null
	default:
		return nil, code.VMFeatureUnsupported
	}
	return view, code.Success
}
