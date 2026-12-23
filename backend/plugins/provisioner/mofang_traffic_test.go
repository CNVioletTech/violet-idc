package provisioner

// 魔方云已用流量：GET v1/net_info?host_id= 的取数（写法对照官方 mf_cloud 模块 CloudLogic::flowDetail，
// 响应形状取自 2026-12-22 对真魔方云的一次只读核对）。假上游见 mofang_vmextras_test.go，不连真魔方云。

import (
	"context"
	"math"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func mofangNetInfo(meta map[string]any, accept, send, total any) map[string]any {
	return map[string]any{
		"meta": meta,
		"info": map[string]any{
			"to_day": map[string]any{"accept": 1, "send": 1, "total": 2, "float": 0},
			"30_day": map[string]any{"accept": accept, "send": send, "total": total, "float": 0},
		},
	}
}

func TestMofangTrafficUsage(t *testing.T) {
	const gb = 1 << 30
	ref := plugin.ResourceRef{ExternalID: "1039", InstanceNo: "INS1"}
	const call = "GET /v1/net_info?host_id=1039"
	pkg := func(n int) map[string]any { return map[string]any{"total_size": n, "used_size": 0, "leave_size": n} }
	cases := []struct {
		name        string
		resp        map[string]any
		used, quota float64
	}{
		{"真机样本：进加出、不限额度", mofangNetInfo(map[string]any{"traffic_type": 3, "traffic_quota": 0, "tmp_traffic": 0, "traffic_package": pkg(0)},
			4185808926, 3166220416, 7352029342), 6.847, 0},
		{"只算进", mofangNetInfo(map[string]any{"traffic_type": 1, "traffic_quota": 100}, 2*gb, 5*gb, 7*gb), 2, 100},
		{"只算出", mofangNetInfo(map[string]any{"traffic_type": 2, "traffic_quota": 100}, 2*gb, 5*gb, 7*gb), 5, 100},
		{"没给计费方向按进加出", mofangNetInfo(map[string]any{"traffic_quota": 100}, 2*gb, 5*gb, 7*gb), 7, 100},
		{"额度加上临时流量和流量包", mofangNetInfo(map[string]any{"traffic_type": 3, "traffic_quota": 100, "tmp_traffic": 20, "traffic_package": pkg(30)}, 1*gb, 1*gb, 2*gb), 2, 150},
		{"不限额度时不加临时流量和流量包", mofangNetInfo(map[string]any{"traffic_type": 3, "traffic_quota": 0, "tmp_traffic": 20, "traffic_package": pkg(30)}, 1*gb, 1*gb, 2*gb), 2, 0},
		{"没有流量包这一项", mofangNetInfo(map[string]any{"traffic_type": 3, "traffic_quota": 50, "tmp_traffic": 5}, 0, 0, 0), 0, 55},
		{"数字给成字符串", mofangNetInfo(map[string]any{"traffic_type": "2", "traffic_quota": "100"}, "0", "1073741824", "1073741824"), 1, 100},
		{"外面多套一层 data", map[string]any{"data": mofangNetInfo(map[string]any{"traffic_type": 3, "traffic_quota": 10}, 1*gb, 1*gb, 2*gb)}, 2, 10},
	}
	for _, c := range cases {
		f, p := newFakeMofang(t, map[string]any{call: c.resp})
		u, err := p.TrafficUsage(context.Background(), ref, plugin.TrafficQuery{Daily: true})
		if err != nil {
			t.Errorf("%s：%v", c.name, err)
			continue
		}
		if math.Abs(u.UsedGB-c.used) > 0.001 || u.QuotaGB != c.quota {
			t.Errorf("%s：应已用 %v、额度 %v，得到 %v、%v", c.name, c.used, c.quota, u.UsedGB, u.QuotaGB)
		}
		if u.DailySupported || u.Daily == nil || len(u.Daily) != 0 {
			t.Errorf("%s：魔方云没有按天数据：%+v", c.name, u)
		}
		n := 0
		for _, k := range f.calls {
			if strings.Contains(k, "net_info") {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s：一次查询只该调一次 net_info，调了 %d 次：%v", c.name, n, f.calls)
		}
	}
}

// 读不出已用量一律报错，不能当成 0。
func TestMofangTrafficUsageUnreadable(t *testing.T) {
	ref := plugin.ResourceRef{ExternalID: "1039"}
	const call = "GET /v1/net_info?host_id=1039"
	meta := map[string]any{"traffic_type": 1, "traffic_quota": 100}
	for name, resp := range map[string]map[string]any{
		"空对象":         {},
		"没有 info":     {"meta": meta},
		"没有 30_day":   {"meta": meta, "info": map[string]any{"to_day": map[string]any{"accept": 1}}},
		"没有这个方向的数":    {"meta": meta, "info": map[string]any{"30_day": map[string]any{"send": 1, "total": 1}}},
		"给的是 null":    mofangNetInfo(meta, nil, 1, 1),
		"给的是「-」（取不到）": mofangNetInfo(meta, "-", 1, 1),
		"负数":          mofangNetInfo(meta, -5, 1, 1),
	} {
		_, p := newFakeMofang(t, map[string]any{call: resp})
		if u, err := p.TrafficUsage(context.Background(), ref, plugin.TrafficQuery{}); err == nil {
			t.Errorf("%s：应报错，得到 %+v", name, u)
		}
	}
	for name, body := range map[string]string{"不是 JSON": "<html>403</html>", "是数组": "[]", "空的": ""} {
		if u, err := parseMofangNetInfo([]byte(body)); err == nil {
			t.Errorf("%s：应报错，得到 %+v", name, u)
		}
	}
	f, p := newFakeMofang(t, map[string]any{})
	if _, err := p.TrafficUsage(context.Background(), plugin.ResourceRef{ExternalID: " "}, plugin.TrafficQuery{}); err == nil || len(f.calls) != 0 {
		t.Errorf("没有机器 id 应直接报错、不发请求：err=%v calls=%v", err, f.calls)
	}
}
