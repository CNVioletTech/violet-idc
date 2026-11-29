// Package specrules 规格的显示/生效条件（spec_templates.depends_on，接口字段 when）在服务端的裁决。
//
// 前端只把「显示中」的规格送去询价/下单，但接口是公开的：直接调 API、或表单模型里
// 残留的隐藏项默认值，都会把不该生效的规格一起提交。按线路出的带宽档位
// （bw / bw_l2 …）就是典型：两份都收费，开通时又只有一份能发给上游、发哪份看 map 遍历顺序。
// 所以算价与下单前一律按条件再筛一遍，条件不满足的规格当没提交。
package specrules

import (
	"context"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// InactiveCodes 返回 selected 里「显示条件不满足」的规格编码。
// 没有条件的规格永远生效；查不到规格定义（老商品/查询失败）时不裁剪，交给原有白名单校验。
func InactiveCodes(ctx context.Context, productID int64, selected map[string]any) map[string]bool {
	out := map[string]bool{}
	if productID <= 0 || len(selected) == 0 || globals.DB == nil || globals.DB.Pool == nil {
		return out
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT code, depends_on::text FROM spec_templates
		WHERE product_id = $1 AND status = 1 AND deleted_at IS NULL
		  AND depends_on IS NOT NULL AND depends_on::text NOT IN ('null', '{}')`, productID)
	if err != nil {
		hlog.CtxWarnf(ctx, "specrules: load spec conditions failed product=%d: %v", productID, err)
		return out
	}
	defer rows.Close()
	for rows.Next() {
		var code, raw string
		if rows.Scan(&code, &raw) != nil {
			continue
		}
		if _, submitted := selected[code]; !submitted {
			continue
		}
		var cond map[string]any
		if sonic.UnmarshalString(raw, &cond) != nil || len(cond) == 0 {
			continue
		}
		sp := plugin.ProductSpec{Code: code, When: map[string]string{}}
		for k, v := range cond {
			sp.When[k] = plugin.FmtAny(v)
		}
		if !sp.WhenMatches(selected) {
			out[code] = true
		}
	}
	return out
}

// Prune 把条件不满足的规格从 specs 里删掉，返回删掉的编码（记日志用）。
func Prune(ctx context.Context, productID int64, specs map[string]any) []string {
	var dropped []string
	for code := range InactiveCodes(ctx, productID, specs) {
		delete(specs, code)
		dropped = append(dropped, code)
	}
	if len(dropped) > 0 {
		hlog.CtxInfof(ctx, "specrules: product=%d 忽略显示条件不满足的规格 %v", productID, dropped)
	}
	return dropped
}
