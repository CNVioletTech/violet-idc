package domain_service

import (
	"context"
	"fmt"

	"Printf/backend_template/biz/service/extplugin_service"
)

func sprintf(format string, args ...any) string { return fmt.Sprintf(format, args...) }

// RegistrarView 管理端注册商列表（启用 / 配置走现有「插件管理」，这里只给域名业务关心的信息）。
type RegistrarView struct {
	Name     string   `json:"name"`
	Title    string   `json:"title"`
	Version  string   `json:"version"`
	Enabled  bool     `json:"enabled"`
	External bool     `json:"external"`
	Offline  bool     `json:"offline"` // 外部插件最近一次探活失败
	TestOnly bool     `json:"test_only"`
	Features Features `json:"features"`
	// ContactVerification 该注册商要交实名证件
	ContactVerification bool     `json:"contact_verification"`
	DefaultNameServers  []string `json:"default_name_servers"`
	TestSuffixes        []string `json:"test_suffixes"`
	SuffixCount         int      `json:"suffix_count"` // 归属它的后缀数（含停售）
	Consent             *Consent `json:"consent"`
}

// AdminListRegistrars 全部注册商插件。
func AdminListRegistrars(ctx context.Context) []RegistrarView {
	counts := map[string]int{}
	for _, row := range loadSuffixes(ctx) {
		counts[row.Registrar]++
	}
	out := []RegistrarView{}
	for _, r := range allRegistrars(ctx) {
		r := r
		v := RegistrarView{Name: r.Name, Title: r.Title, Version: r.Version, Enabled: r.Enabled, External: r.External,
			TestOnly: r.Info.TestOnly, Features: featuresOf(ctx, &r), ContactVerification: r.Info.Features.ContactVerification,
			DefaultNameServers: nonNilStrings(r.Info.DefaultNameServers), TestSuffixes: nonNilStrings(r.Info.TestSuffixes),
			SuffixCount: counts[r.Name]}
		if r.External {
			v.Offline = extplugin_service.IsOffline(r.Name)
		}
		if c, e := ConsentStatus(ctx, r.Name); e == nil {
			v.Consent = c
		}
		out = append(out, v)
	}
	return out
}
