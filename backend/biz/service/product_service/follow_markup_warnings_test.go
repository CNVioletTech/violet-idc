package product_service

// R5（2.6.3.1）：「改加价规则」接口的结果里要带 warnings，「售价为负、已按 0 处理」这类会把某个周期变成 0 元在卖的提醒
// 一定要在里面——前端据此弹框列给运营看（以前前端只弹「已重算：N 处」，提醒被吞掉）。这里确认后端这一半，连库。

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
)

func TestSetFollowMarkup_ReturnsWarnings(t *testing.T) {
	tc, s, ctx, _ := setupProductTest(t)
	defer teardownProductTest(tc)
	fc := &fakeCatalog{cpu2Month: "18.00", std: true} // 上游给了官网标准价：按标准价打折才允许负的加价
	old := resolveCatalog
	resolveCatalog = func(ctx context.Context, resourceTypeID int64, params map[string]any) (plugin.ProductCatalogSource, error) {
		return fc, nil
	}
	defer func() { resolveCatalog = old }()
	res, err := s.ImportUpstreamProduct(ctx, &ImportUpstreamReq{
		Name: "R5 加价规则提醒", CategoryID: tc.childID, ResourceTypeID: tc.crtID, Status: 1,
		ProvisionParams: map[string]string{"upstream_product_id": "4"},
		Markup:          map[string]any{"type": "percent", "value": "10"},
	})
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	defer cleanupFollowProduct(context.Background(), res.ID)

	// 按上游标准价、固定减 99999：两个周期的售价都算成负数，按 0 处理
	rs, err := SetFollowMarkup(ctx, res.ID, map[string]any{"type": "fixed", "value": "-99999", "rounding": "cent", "basis": BasisStandard})
	if err != nil {
		t.Fatalf("set markup: %v", err)
	}
	neg := 0
	for _, w := range rs.Warnings {
		if strings.Contains(w, "售价为负，已按 0 处理") {
			neg++
		}
	}
	if neg != 2 {
		t.Errorf("月付、年付都按 0 处理了，warnings 里应各有一条「售价为负，已按 0 处理」：%v", rs.Warnings)
	}
	var base string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT base_price::text FROM pricing_plans WHERE product_id = $1 AND billing_cycle = 'monthly' AND status = 1`, res.ID).Scan(&base)
	if !numEq(base, "0") {
		t.Errorf("月付基础价应已按 0 写进库：%q", base)
	}
	// 回包里 warnings 是数组（没有提醒时也是 []，不是 null），前端直接列
	raw, _ := sonic.Marshal(rs)
	if !strings.Contains(string(raw), `"warnings":["`) {
		t.Errorf("回包里应带 warnings 数组：%s", raw)
	}
	rs, err = SetFollowMarkup(ctx, res.ID, map[string]any{"type": "percent", "value": "10", "rounding": "cent"})
	if err != nil {
		t.Fatal(err)
	}
	if raw, _ := sonic.Marshal(rs); !strings.Contains(string(raw), `"warnings":[`) {
		t.Errorf("没有提醒时 warnings 也应是数组：%s", raw)
	}
}
