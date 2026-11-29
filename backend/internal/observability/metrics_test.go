package observability

import (
	"strings"
	"testing"

	"Printf/backend_template/internal/config"
)

// 开启指标就 panic 的回归用例。
//
// 曾经的形态：registry 换成了 prom.DefaultRegisterer（为了让 pkg/alert 的
// promauto 计数器出现在 /metrics 里），却仍然传 WithEnableGoCollector(true)。
// 默认 registry 在包初始化时已经注册过 GoCollector，库里那次注册走 MustRegister，
// 于是 SetupMetrics 一调用就 panic —— 也就是「打开 METRICS_ENABLED 进程就起不来」。
// 因为默认值是 false，这条路径从来没被走过。
func TestSetupMetrics_NoPanicWhenEnabled(t *testing.T) {
	cfg := &config.Config{}
	cfg.Observability.Metrics.Enabled = true
	cfg.Observability.Metrics.Host = "127.0.0.1"
	cfg.Observability.Metrics.Port = 0 // 随机端口，避免与其它测试/本机服务撞
	cfg.Observability.Metrics.Path = "/metrics"

	tr, err := SetupMetrics(cfg)
	if err != nil {
		t.Fatalf("SetupMetrics 失败: %v", err)
	}
	if tr == nil {
		t.Fatal("开启指标时应返回 tracer")
	}
}

// 注意：一个进程里只能成功调用一次 SetupMetrics —— monitor-prometheus 的
// NewServerTracer 会把自己那几个 hertz 指标 MustRegister 到 registry 上，
// 第二次必然撞重复注册。生产路径本来就只调一次（server.New），
// 所以这里不去把它做成幂等，只是提醒后续加用例的人别再调第二次。

// 绑非回环地址又没配口令时必须**拒绝启动**，而不是打条 WARN 继续跑：
// 那样等于让一个匿名可读的 /metrics 悄悄上线。
func TestSetupMetrics_RejectsPublicBindWithoutAuth(t *testing.T) {
	cfg := &config.Config{}
	cfg.Observability.Metrics.Enabled = true
	cfg.Observability.Metrics.Host = "0.0.0.0"
	cfg.Observability.Metrics.Port = 0

	_, err := SetupMetrics(cfg)
	if err == nil {
		t.Fatal("非回环绑定且无 Basic Auth 必须返回 error")
	}
	if !strings.Contains(err.Error(), "Basic Auth") {
		t.Errorf("错误信息应说明原因，实际: %v", err)
	}

	// 只配了用户名（口令为空）同样不算配了鉴权
	cfg.Observability.Metrics.Username = "prom"
	if _, err := SetupMetrics(cfg); err == nil {
		t.Fatal("口令为空时不能算作已鉴权")
	}
	// 只配了口令、没配用户名，同理
	cfg.Observability.Metrics.Username = ""
	cfg.Observability.Metrics.Password = "s3cret"
	if _, err := SetupMetrics(cfg); err == nil {
		t.Fatal("用户名为空时不能算作已鉴权")
	}
	// 配齐之后放行的分支不在这里断言：SetupMetrics 成功会注册指标，
	// 一个进程里只能来一次（见上面那条注释）。
}

func TestIsLoopbackHost(t *testing.T) {
	for _, h := range []string{"127.0.0.1", "localhost", "::1", "127.5.6.7"} {
		if !isLoopbackHost(h) {
			t.Errorf("%s 应判为回环", h)
		}
	}
	for _, h := range []string{"0.0.0.0", "10.0.0.5", "example.com", ""} {
		if isLoopbackHost(h) {
			t.Errorf("%s 不该判为回环", h)
		}
	}
}
