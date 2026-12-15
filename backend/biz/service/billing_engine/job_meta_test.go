package billing_engine

import (
	"testing"

	"Printf/backend_template/internal/config"
	pkgcron "Printf/backend_template/pkg/cron"

	"github.com/robfig/cron/v3"
)

// 三份清单必须对得上：RegisterJobs 的调度表、jobRegistry 的补跑表、jobMetas 的展示表。
// 漏一处的后果都很隐蔽：
//   - 少在 jobMetas → 后台显示任务名而不是中文标题
//   - 少在 jobRegistry → 后台列出来了但补跑按钮报 "unknown billing job"
func TestJobMetasCoverRegistry(t *testing.T) {
	reg := jobRegistry()
	metas := map[string]JobMeta{}
	for _, m := range JobMetas() {
		if _, dup := metas[m.Name]; dup {
			t.Errorf("jobMetas 里 %q 重复", m.Name)
		}
		metas[m.Name] = m
	}
	for name := range reg {
		if _, ok := metas[name]; !ok {
			t.Errorf("%q 可补跑但 jobMetas 里没有，后台会显示任务名而不是标题", name)
		}
	}
	for name := range metas {
		if _, ok := reg[name]; !ok {
			t.Errorf("%q 在 jobMetas 里但 jobRegistry 没有，补跑会报 unknown job", name)
		}
	}
}

// cron 表达式必须能被解析：写错了任务根本不会注册，
// 而 RegisterJobs 只打一行 error 日志，很容易被忽略过去。
func TestJobMetaSpecsParse(t *testing.T) {
	parser := cron.NewParser(cron.Second | cron.Minute | cron.Hour |
		cron.Dom | cron.Month | cron.Dow | cron.Descriptor)
	for _, m := range JobMetas() {
		if m.Spec == "" {
			t.Errorf("%q 缺 cron 表达式", m.Name)
			continue
		}
		if _, err := parser.Parse(m.Spec); err != nil {
			t.Errorf("%q 的表达式 %q 非法: %v", m.Name, m.Spec, err)
		}
	}
}

func TestJobMetaTitlesFilled(t *testing.T) {
	for _, m := range JobMetas() {
		if m.Title == "" || m.Desc == "" {
			t.Errorf("%q 的标题或说明为空", m.Name)
		}
	}
}

// 到期处理每分钟跑一次（#116 R1）：没开自动续费的到期一分钟内停机，自动续费提前 24 小时扣。
// 后台任务页显示的表达式（jobMetas）和实际注册的必须一致，否则运维照着后台看会以为还是每天 00:05。
func TestBillingCycleCheckRunsEveryMinute(t *testing.T) {
	s := pkgcron.New()
	cfg := &config.Config{}
	cfg.Billing.JobsEnabled = true
	RegisterJobs(s, cfg)
	registered := map[string]string{}
	for _, j := range s.Jobs() {
		registered[j.Name] = j.Spec
	}
	if got := registered["billing_cycle_check"]; got != "0 * * * * *" {
		t.Errorf("billing_cycle_check 应每分钟跑（0 * * * * *），注册的是 %q", got)
	}
	for _, m := range JobMetas() {
		if spec, ok := registered[m.Name]; ok && spec != m.Spec {
			t.Errorf("%q 后台显示 %q，实际注册 %q", m.Name, m.Spec, spec)
		}
	}
}
