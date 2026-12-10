package app

import (
	"Printf/backend_template/internal/config"
	"Printf/backend_template/pkg/postgres/migrate"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 可选功能模块——全仓唯一的"可整块剔除的功能"登记机制。
//
// 每个模块一个注册文件，在 init() 里 registerOptionalModule 登记自己的 HTTP 路由、
// 迁移实体和定时任务；要从某个构建里剔除，给那个注册文件加 build tag 即可：
//
//	commercial_modules.go  商业版：访问密钥放开、客户自助实例过户
//	domain_module.go       商业版：域名
//	mail_module.go         商业版：企业邮箱（另有 mail_domain_bridge.go、westcn_plugin.go，见各自文件头）
//	console_modules.go     新控制台配套：全局搜索、产品线、跨实例操作记录、工单附件（社区版也有，不剔除）
//	delivery_module.go     交付：接入点测试与探测、地域与可用区、镜像、开通任务（社区版也有，按 edition.DeliveryHas 决定每个接口）
//	finance_module.go      财务：审批中心、对账（社区版也有，按 edition.FinanceHas 决定每个接口）
//
// 核心文件里只有三处接入：BuiltinHTTPModules / FullMigrationEntities 各 append 一下，
// New() 里调一次 startOptionalJobs。剔除清单见各注册文件的文件头注释。

// optionalModule 一个可选模块。
type optionalModule struct {
	http     HTTPModule
	entities []migrate.Entity
	enabled  func(cfg *config.Config) bool
	// jobs 登记定时任务（调度器随应用统一启停），返回任务名
	jobs func(rt *Runtime) []string
}

var optionalModules []optionalModule

func registerOptionalModule(m optionalModule) { optionalModules = append(optionalModules, m) }

// optionalHTTPModules 全部可选模块的 HTTP 部分（启停由各自的 enabled 决定）。
func optionalHTTPModules() []HTTPModule {
	out := make([]HTTPModule, 0, len(optionalModules))
	for _, m := range optionalModules {
		if m.http != nil {
			out = append(out, m.http)
		}
	}
	return out
}

// optionalMigrationEntities 全部可选模块的表。模块关着也建表：开关是运行时的，
// 表结构跟着二进制走，免得「开了开关才发现缺表」。
func optionalMigrationEntities() []migrate.Entity {
	var out []migrate.Entity
	for _, m := range optionalModules {
		out = append(out, m.entities...)
	}
	return out
}

// startOptionalJobs 启用的可选模块登记定时任务。
func startOptionalJobs(rt *Runtime) {
	if rt == nil || rt.CronScheduler == nil {
		return
	}
	for _, m := range optionalModules {
		if m.jobs == nil || (m.enabled != nil && !m.enabled(rt.Config)) {
			continue
		}
		if names := m.jobs(rt); len(names) > 0 {
			hlog.Infof("可选模块定时任务: %v", names)
		}
	}
}
