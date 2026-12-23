// Package specrules 规格的显示/生效条件（spec_templates.depends_on，接口字段 when）在服务端的裁决。
//
// 前端只把「显示中」的规格送去询价/下单，但接口是公开的：直接调 API、或表单模型里
// 残留的隐藏项默认值，都会把不该生效的规格一起提交。按线路出的带宽档位
// （bw / bw_l2 …）就是典型：两份都收费，开通时又只有一份能发给上游、发哪份看 map 遍历顺序。
// 所以算价与下单前一律按条件再筛一遍，条件不满足的规格当没提交。
package specrules

import (
	"Printf/backend_template/pkg/specrule"
)

// prune 把显示条件不满足的规格从 m 里删掉，返回删掉的编码。条件按取值比、一层一层往下算（specrule.Visible）。
// 不是规格模板的键（镜像、插件的客户参数、只有计价项的规格）不动。
func prune(specs []specrule.Spec, m map[string]any, shown map[string]bool) (dropped []string) {
	for _, sp := range specs {
		if _, has := m[sp.Code]; has && !shown[sp.Code] {
			delete(m, sp.Code)
			dropped = append(dropped, sp.Code)
		}
	}
	return dropped
}
