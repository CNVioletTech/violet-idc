package provisioner

// #113 魔方云：
//   - 变配只认 CPU / 内存；一个认得的键都没有（流量超额的 net_rate_mbps 限速）时如实报「不支持」，不再回成功；
//   - 批量指标翻页拉完 GET v1/clouds（page / per_page，响应 {data:[...], meta:{total}}，写法对照官方 mf_cloud 模块）。
// 假上游见 mofang_vmextras_test.go 的 fakeMofang，不连真魔方云。

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"Printf/backend_template/pkg/plugin"
)

func TestMofangChangePlanUnsupportedKeys(t *testing.T) {
	f, p := newFakeMofang(t, map[string]any{"PUT /v1/clouds/42": map[string]any{"taskid": 1}})
	ref := plugin.ResourceRef{ExternalID: "42", InstanceNo: "INS1"}
	err := p.ChangePlan(context.Background(), ref, map[string]any{"net_rate_mbps": "10"})
	if err == nil {
		t.Fatal("只给 net_rate_mbps（魔方云变配不认）应报不支持，得到 nil（上层会当成已限速）")
	}
	if !errors.Is(err, plugin.ErrNeedsManual) {
		t.Errorf("不支持应包 ErrNeedsManual（不自动重试、转待人工）：%v", err)
	}
	if f.has("PUT /v1/clouds/42") {
		t.Error("一个认得的键都没有时不该发 PUT")
	}
	t.Logf("不支持时的错误：%v", err)
	if err := p.ChangePlan(context.Background(), ref, map[string]any{"cpu": 2, "net_rate_mbps": "10"}); err != nil {
		t.Fatalf("有 CPU 的照常变配：%v", err)
	}
	if b := f.body["PUT /v1/clouds/42"]; b["cpu"] != float64(2) || b["net_rate_mbps"] != nil {
		t.Fatalf("PUT 体只带认得的键：%v", b)
	}
}

// clouds 造一页列表：id 从 from 到 to（含）。traffic_used / traffic_percent 故意给非 0：采样不该取它们。
func mofangCloudsPage(from, to int, total int) map[string]any {
	items := make([]map[string]any, 0, to-from+1)
	for i := from; i <= to; i++ {
		items = append(items, map[string]any{"id": i, "cpu_usage": 1.5, "traffic_used": float64(i) / 10, "traffic_percent": 12.5})
	}
	out := map[string]any{"data": items}
	if total >= 0 {
		out["meta"] = map[string]any{"total": total}
	}
	return out
}

func cloudsKey(page, perPage int) string {
	return fmt.Sprintf("GET /v1/clouds?page=%d&per_page=%d", page, perPage)
}

func TestMofangBatchMetricsPaging(t *testing.T) {
	ctx := context.Background()
	per := mofangCloudsPerPage

	// 1. 两页：第一页满 500，第二页 200，meta.total=700
	f, p := newFakeMofang(t, map[string]any{
		cloudsKey(1, per): mofangCloudsPage(1, per, per+200),
		cloudsKey(2, per): mofangCloudsPage(per+1, per+200, per+200),
	})
	ms, err := p.BatchMetrics(ctx)
	if err != nil || len(ms) != per+200 {
		t.Fatalf("两页应拉到 %d 台，得到 %d 台 err=%v；调用：%v", per+200, len(ms), err, f.calls)
	}
	if ms[0].ExternalID != "1" || ms[0].TrafficUsedGB != 0 || ms[0].TrafficPercent != 0 || ms[0].CPUUsage != 1.5 {
		t.Fatalf("字段取值不对：%+v", ms[0])
	}
	if last := ms[len(ms)-1]; last.ExternalID != fmt.Sprint(per+200) {
		t.Fatalf("最后一台应是 %d：%+v", per+200, last)
	}
	if f.has(cloudsKey(3, per)) {
		t.Fatal("拉够 total 就该停，不该再要第 3 页")
	}

	// 2. 上游把每页压成 100 台（不认 per_page=500），靠 meta.total 接着翻：250 台 = 3 页
	f, p = newFakeMofang(t, map[string]any{
		cloudsKey(1, per): mofangCloudsPage(1, 100, 250),
		cloudsKey(2, per): mofangCloudsPage(101, 200, 250),
		cloudsKey(3, per): mofangCloudsPage(201, 250, 250),
	})
	if ms, err = p.BatchMetrics(ctx); err != nil || len(ms) != 250 {
		t.Fatalf("每页被压成 100 台时应靠 total 翻完 250 台，得到 %d 台 err=%v；调用：%v", len(ms), err, f.calls)
	}

	// 3. 没有 meta、一页不满：一次就停
	f, p = newFakeMofang(t, map[string]any{cloudsKey(1, per): mofangCloudsPage(1, 3, -1)})
	if ms, err = p.BatchMetrics(ctx); err != nil || len(ms) != 3 || len(f.calls) != 1 {
		t.Fatalf("一页不满应只调一次：%d 台 err=%v 调用=%v", len(ms), err, f.calls)
	}

	// 4. 上游不认 page（每页都回第一页，也没有 meta）：第二页一台新的都没有就停，不重复、不死循环
	same := mofangCloudsPage(1, per, -1)
	f, p = newFakeMofang(t, map[string]any{cloudsKey(1, per): same, cloudsKey(2, per): same, cloudsKey(3, per): same})
	if ms, err = p.BatchMetrics(ctx); err != nil || len(ms) != per || f.has(cloudsKey(3, per)) {
		t.Fatalf("上游不认 page 时应拉到 %d 台后停：%d 台 err=%v 调用=%v", per, len(ms), err, f.calls)
	}

	// 5. 安全上限：上游说有 10 万台、每页都是新的，翻到上限为止，已拉到的照样返回
	old := mofangCloudsMaxPages
	mofangCloudsMaxPages = 3
	defer func() { mofangCloudsMaxPages = old }()
	resp := map[string]any{}
	for pg := 1; pg <= 4; pg++ {
		resp[cloudsKey(pg, per)] = mofangCloudsPage((pg-1)*per+1, pg*per, 100000)
	}
	f, p = newFakeMofang(t, resp)
	if ms, err = p.BatchMetrics(ctx); err != nil || len(ms) != 3*per || f.has(cloudsKey(4, per)) {
		t.Fatalf("翻到安全上限 3 页应停在 %d 台：%d 台 err=%v", 3*per, len(ms), err)
	}

	// 6. 第二页出错：第一页的照样返回，同时报错（采集那边把这个接入点记成「没拉全」）
	f, p = newFakeMofang(t, map[string]any{cloudsKey(1, per): mofangCloudsPage(1, per, per+10)})
	f.fail = cloudsKey(2, per)
	ms, err = p.BatchMetrics(ctx)
	if err == nil || len(ms) != per {
		t.Fatalf("第二页出错应返回第一页 %d 台 + 错误：%d 台 err=%v", per, len(ms), err)
	}
	// 7. 第一页就出错：只报错
	f, p = newFakeMofang(t, nil)
	f.fail = cloudsKey(1, per)
	if ms, err = p.BatchMetrics(ctx); err == nil || len(ms) != 0 {
		t.Fatalf("第一页出错应只报错：%d 台 err=%v", len(ms), err)
	}
}
