package seedmenu

import "strings"

// communityExcludedPrefixes 社区版构建里不注册的后台接口（商业版独有功能，路由在 internal/app/pro_routes.go）。
// 对应的权限点不种：种了也勾不出用处，还会让角色权限树里多出一堆点了没反应的项。
// 与路由逐条对得上由 biz/middleware/authority_coverage_test.go 在社区版构建下检查。
var communityExcludedPrefixes = []string{
	"/api/v1/admin/risk",                             // 风控
	"/api/v1/admin/products/:id/sync-upstream-specs", // 上游对接：转售与跟随定价
	"/api/v1/admin/products/upstream-preview",
	"/api/v1/admin/products/import-upstream",
	"/api/v1/admin/products/:id/resync-upstream",
	"/api/v1/admin/products/:id/markup",
	"/api/v1/admin/products/:id/follow-off",
	"/api/v1/admin/products/upstream-resync",
	"/api/v1/admin/contracts",                  // 电子合同
	"/api/v1/admin/real-name",                  // 实名认证
	"/api/v1/admin/reals",                      // 实名 KYC
	"/api/v1/admin/tenants/:id/referral",       // 推广关系
	"/api/v1/admin/tenants/:id/legacy-records", // 数据迁移的历史记录
	"/api/v1/admin/membership-levels",          // 会员
	"/api/v1/admin/level-discounts",
	"/api/v1/admin/referral", // 推广返佣
	"/api/v1/admin/open-api", // 代理分销与开放供货 API
	"/api/v1/admin/reseller-statements",
	"/api/v1/admin/resellers",
	"/api/v1/admin/reseller-levels",
	"/api/v1/admin/insight", // 数据分析：资源洞察
	"/api/v1/admin/health",  // 数据分析：客户健康分
	"/api/v1/admin/reports", // 数据分析：经营报表
	"/api/v1/admin/channel-codes",
	"/api/v1/admin/platform-api-keys",
	"/api/v1/admin/fapiao-requests", // 电子发票
	"/api/v1/admin/migration",       // 数据迁移
}

// editionMenus 社区版：去掉商业版独有接口的权限点。
func editionMenus(m []Menu) []Menu {
	out := m[:0:0]
	for _, it := range m {
		if !communityExcluded(it.Path) {
			out = append(out, it)
		}
	}
	return out
}

func communityExcluded(path string) bool {
	for _, p := range communityExcludedPrefixes {
		if path == p || strings.HasPrefix(path, p+"/") {
			return true
		}
	}
	return false
}
