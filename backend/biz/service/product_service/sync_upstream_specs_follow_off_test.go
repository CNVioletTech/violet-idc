package product_service

// V-1（2.6.3.1）：跟随上游的老财务商品转成自定价以后，单个「从上游同步规格」不能把默认配置的钱收两次。
//
// 跟随上游时，方案基础价是上游的整机价（已经含了默认配置：1 个 IP 的钱），档位价是相对默认配置的差价；
// 转成自定价只是以后不再被同步覆盖，价格原样留着。以前单个同步规格对所有自定价商品一律按「绝对价」写
// （把并进整机价的默认部分加回每一档），这类商品默认的那个 IP 在基础价里收一次、在计价项里又收一次。
// 走真 mofang_finance 插件 + 测试桩（同 sync_upstream_specs_finance_test.go），只借 seedLegacyCustomFinance 的接入点和资源类型。

import (
	"context"
	"strconv"
	"strings"
	"testing"
)

func TestSyncUpstreamSpecs_FollowTurnedCustom_NoDoubleCharge(t *testing.T) {
	tc, s, ctx, c := setupProductTest(t)
	t.Cleanup(func() { teardownProductTest(tc) }) // 晚于商品的清理（t.Cleanup 后进先出）
	fx := seedLegacyCustomFinance(t, ctx, c, tc.childID)

	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "V-1 老财务跟随上游", CategoryID: tc.childID, ResourceTypeID: fx.rtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_pid": "1203", "endpoint_id": strconv.FormatInt(fx.endpointID, 10)},
		Markup:          map[string]any{"type": "percent", "value": "0"},
	})
	if err != nil {
		t.Fatalf("导入跟随上游商品: %v", err)
	}
	t.Cleanup(func() { cleanupFollowProduct(context.Background(), res.ID) })
	p := &customFinance{t: t, ctx: ctx, c: c, id: res.ID}

	type cs struct {
		name  string
		cycle int32
		cfg   map[string]any
	}
	cases := []cs{
		{"月付默认配置", 1, finDefaultCfg},
		{"月付 3 个 IP", 1, finThreeIPCfg},
		{"年付默认配置", 4, finDefaultCfg},
		{"年付 3 个 IP", 4, finThreeIPCfg},
	}
	before := map[string]string{}
	for _, k := range cases {
		before[k.name] = p.quote(k.cycle, k.cfg)
	}
	// 跟随上游、加价 0：月付默认配置 = 上游整机价 20（基础 10 + 默认 1 个 IP 10），3 个 IP = 40
	if before["月付默认配置"] != "20.00" || before["月付 3 个 IP"] != "40.00" {
		t.Fatalf("前提：跟随上游（加价 0）应和上游一样，月付默认 20、3 个 IP 40：%v", before)
	}

	if err := SwitchFollowOff(ctx, res.ID); err != nil {
		t.Fatal(err)
	}
	sr, err := SyncUpstreamSpecs(ctx, res.ID)
	if err != nil {
		t.Fatalf("转自定价后同步规格: %v", err)
	}
	for _, k := range cases {
		if got := p.quote(k.cycle, k.cfg); got != before[k.name] {
			t.Errorf("%s：转自定价、同步规格后客户的价不该变（%s），得到 %s", k.name, before[k.name], got)
		}
	}
	noted := false
	for _, w := range sr.Warnings {
		if strings.Contains(w, "从「跟随上游」转为自定价") {
			noted = true
		}
	}
	if !noted {
		t.Errorf("结果里要说明这类商品的档位价按差价写：%v", sr.Warnings)
	}
}
