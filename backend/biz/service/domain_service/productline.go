package domain_service

import (
	"context"
	"strings"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/productline"
)

// LineStatus 域名产品线当前是否可用（前端据此决定菜单、入口、购买页显不显示）。
type LineStatus struct {
	// Available 能不能卖：有能接新单的注册商、有在售后缀（查询、加车、访客页头的「注册域名」看它）
	Available bool `json:"available"`
	// Entry 客户中心的入口在不在：能卖，或者注册商开着、只是授权停了（已有域名照常续费、改解析，主人 Q84）
	Entry  bool   `json:"entry"`
	Reason string `json:"reason,omitempty"`
	// SuffixCount 在售后缀数
	SuffixCount int `json:"suffix_count"`
	// Features 已启用注册商的能力并集（某个具体域名支持什么看域名详情里的 features）
	Features Features `json:"features"`
	// TestMode 当前只有测试用注册商（registrar_mock）：前端可以显示「测试环境」提示
	TestMode bool `json:"test_mode"`
}

// usableRegistrars 能卖货的注册商：已启用；生产环境里测试插件不算（除非它自己的配置放开了）。
func usableRegistrars(ctx context.Context) []Registrar {
	var out []Registrar
	for _, r := range enabledRegistrars(ctx) {
		if r.Info.TestOnly && isProduction() && !testAllowedInProd(r.Name) {
			continue
		}
		out = append(out, r)
	}
	return out
}

func testAllowedInProd(name string) bool {
	if globals.PluginManager == nil {
		return false
	}
	v := strings.ToLower(strings.TrimSpace(globals.PluginManager.Config(name)["allow_production"]))
	return v == "1" || v == "true" || v == "on"
}

// lineAvailable 计算产品线状态。
func lineAvailable(ctx context.Context) LineStatus {
	st := lineSellable(ctx)
	if !st.Available && anySuspendedRegistrar() {
		// 收费注册商授权停了：不能卖，入口留着（主人 Q84）
		st.Entry = true
		st.Reason = "注册商插件授权不可用：暂停新注册和转入，已有域名照常续费、改解析和管理"
	}
	return st
}

// lineSellable 能不能卖（有入口一定能卖）。
func lineSellable(ctx context.Context) LineStatus {
	st := LineStatus{}
	regs := usableRegistrars(ctx)
	if len(regs) == 0 {
		st.Reason = "没有已启用的注册商插件"
		return st
	}
	names := map[string]bool{}
	allTest := true
	for _, r := range regs {
		names[r.Name] = true
		if !r.Info.TestOnly {
			allTest = false
		}
		r := r
		f := featuresOf(ctx, &r)
		st.Features.Transfer = st.Features.Transfer || f.Transfer
		st.Features.Redeem = st.Features.Redeem || f.Redeem
		st.Features.ChangeContact = st.Features.ChangeContact || f.ChangeContact
		st.Features.TransferOut = st.Features.TransferOut || f.TransferOut
		st.Features.DNS = st.Features.DNS || f.DNS
	}
	st.TestMode = allTest
	for _, row := range loadSuffixes(ctx) {
		if row.Enabled && names[row.Registrar] && !(row.IsTest && isProduction()) {
			st.SuffixCount++
		}
	}
	if st.SuffixCount == 0 {
		st.Reason = "还没有在售的域名后缀"
		return st
	}
	st.Available = true
	st.Entry = true
	return st
}

// Availability 域名产品线是否可用（接口用）。
func Availability(ctx context.Context) LineStatus { return lineAvailable(ctx) }

func init() {
	productline.Register(productline.Line{
		Key: "domain", Title: "域名", Sort: 100,
		Status: func(ctx context.Context) productline.Status {
			st := lineAvailable(ctx)
			return productline.Status{Available: st.Available, Entry: st.Entry, Reason: st.Reason, Detail: st}
		},
		Count:      func(ctx context.Context, tenantID int64) int64 { return countDomains(ctx, tenantID) },
		AdminCount: func(ctx context.Context) int64 { return countDomains(ctx, 0) },
	})
}

// countDomains 产品线上显示的域名数：注册失败（已退款）和已删除的不算。tenantID = 0 算全平台。
func countDomains(ctx context.Context, tenantID int64) int64 {
	if !dbReady() {
		return 0
	}
	sql := `SELECT COUNT(*) FROM domain_names WHERE status NOT IN ('failed', 'deleted')`
	args := []any{}
	if tenantID > 0 {
		sql += ` AND tenant_id = $1`
		args = append(args, tenantID)
	}
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&n); err != nil {
		return 0
	}
	return n
}
