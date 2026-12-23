package provisioner

// 魔方云的流量用量：逐台现查 GET v1/net_info?host_id={机器 id}。
//
// 不能用机器列表（GET v1/clouds）里的 traffic_used / traffic_percent：2026-12-22 对着真魔方云核对，
// 列表给 0 的机器 net_info 里有 6.8 GB。官方 mf_cloud 模块也从来不读这两个字段，算法照它的 CloudLogic::flowDetail：
//
//	{meta: {traffic_quota, tmp_traffic, traffic_type, traffic_package: {total_size}}, info: {"30_day": {accept, send, total}}}
//
//   - 已用 = info.30_day 的字节数 ÷ 1024³；traffic_type 1 取 accept（进）、2 取 send（出）、其它取 total（进 + 出）；
//   - 额度（GB）= traffic_quota + tmp_traffic + 流量包 total_size；traffic_quota 为 0 是不限。
//
// 没有按天的数据（按小时的曲线在 MetricsHistory）。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"Printf/backend_template/pkg/plugin"
)

var _ plugin.TrafficUsageSource = (*mofangPlugin)(nil)

// TrafficUsage 实现 plugin.TrafficUsageSource。读不出已用量时报错，不当成 0。
func (p *mofangPlugin) TrafficUsage(ctx context.Context, ref plugin.ResourceRef, _ plugin.TrafficQuery) (*plugin.TrafficUsage, error) {
	id := strings.TrimSpace(ref.ExternalID)
	if id == "" {
		return nil, errors.New("mofang net_info: 实例没有魔方云机器 id")
	}
	data, status, err := p.httpDo(ctx, http.MethodGet, "v1/net_info?host_id="+url.QueryEscape(id), nil)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("mofang net_info %s: http %d %s", id, status, truncate(data))
	}
	u, err := parseMofangNetInfo(data)
	if err != nil {
		return nil, fmt.Errorf("mofang net_info %s: %w", id, err)
	}
	return u, nil
}

func parseMofangNetInfo(data []byte) (*plugin.TrafficUsage, error) {
	var root map[string]any
	if err := json.Unmarshal(data, &root); err != nil {
		return nil, errors.New("响应不是 JSON 对象")
	}
	if d, ok := root["data"].(map[string]any); ok {
		root = d // 兼容外面再套一层 data
	}
	meta, _ := root["meta"].(map[string]any)
	info, _ := root["info"].(map[string]any)
	cycle, _ := info["30_day"].(map[string]any)
	key := "total"
	switch int(anyToFloat(meta["traffic_type"])) {
	case 1:
		key = "accept"
	case 2:
		key = "send"
	}
	used, ok := mofangBytes(cycle[key])
	if !ok {
		return nil, fmt.Errorf("响应里没有 info.30_day.%s", key)
	}
	out := &plugin.TrafficUsage{UsedGB: used / (1 << 30), Daily: []plugin.TrafficDay{}}
	if quota := anyToFloat(meta["traffic_quota"]); quota > 0 {
		pkg, _ := meta["traffic_package"].(map[string]any)
		out.QuotaGB = quota + math.Max(0, anyToFloat(meta["tmp_traffic"])) + math.Max(0, anyToFloat(pkg["total_size"]))
	}
	return out, nil
}

// mofangBytes 字节数：数字或数字字符串；没有、不是数字、负数都算读不出（不能当 0）。
func mofangBytes(v any) (float64, bool) {
	var f float64
	switch x := v.(type) {
	case float64:
		f = x
	case string:
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return 0, false
		}
		f = n
	default:
		return 0, false
	}
	if math.IsNaN(f) || math.IsInf(f, 0) || f < 0 {
		return 0, false
	}
	return f, true
}
