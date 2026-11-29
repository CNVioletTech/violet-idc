package observability

import (
	"crypto/subtle"
	"fmt"
	"net"
	"net/http"
	"strconv"

	"Printf/backend_template/internal/config"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/cloudwego/hertz/pkg/common/tracer"
	prometheus "github.com/hertz-contrib/monitor-prometheus"
	prom "github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promhttp"
)

// SetupMetrics 配置 Prometheus 指标收集和暴露
// 返回 tracer.Tracer 供 Hertz 服务器通过 server.WithTracer() 注册
//
// 与直接用 monitor-prometheus 自带的 HTTP 服务的两点差别：
//
//  1. **绑定地址可配，默认只绑回环**。库里那条 http.ListenAndServe 收的是
//     ":9090"，即 0.0.0.0 —— 任何能路由过来的人都能匿名读走全部指标
//     （接口路径清单、调用量、Go 版本与内存布局、以及业务侧的资金失败计数）。
//     指标端口从来不该和业务端口同等暴露。
//  2. **可选 Basic Auth**。容器化部署里 Prometheus 常常在另一个容器/另一台机器，
//     只绑回环就抓不到；那种场景要显式绑 0.0.0.0，此时必须有一道口令。
//
// 顺带把 registry 换成 prometheus 的**默认** registry：库的 defaultConfig()
// 用的是 prom.NewRegistry() 新建的独立 registry，而 pkg/alert 的
// billing_money_critical_failures_total 走 promauto 注册在默认 registry 上
// —— 两者不是同一个，那个计数器此前根本不会出现在 /metrics 里，
// 而运维配的告警规则正是 rate(billing_money_critical_failures_total) > 0。
func SetupMetrics(cfg *config.Config) (tracer.Tracer, error) {
	if !cfg.Observability.Metrics.Enabled {
		return nil, nil
	}

	m := cfg.Observability.Metrics
	host := m.Host
	if host == "" {
		host = "127.0.0.1"
	}
	path := m.Path
	if path == "" {
		path = "/metrics"
	}
	addr := net.JoinHostPort(host, strconv.Itoa(m.Port))
	authEnabled := m.Username != "" && m.Password != ""

	// 非回环绑定 + 没有完整口令 = 拒绝启动。
	//
	// 原来这里只打一条 WARN 就继续跑。日志里的 WARN 在容器启动刷屏时没人看得见，
	// 结果就是一个对外开放、匿名可读的 /metrics 悄悄上线：接口路径清单、
	// 各接口调用量、Go 运行时信息，以及 billing_money_critical_failures_total
	// 这类业务计数器，全都是免鉴权的。这是配置错误而不是运行时异常，
	// 让它在启动时就失败、由部署方显式做选择（配口令，或改回绑 127.0.0.1），
	// 比"带着一个开放端点跑三个月"要好。
	if !isLoopbackHost(host) && !authEnabled {
		return nil, fmt.Errorf("[METRICS] /metrics 绑在 %s（非回环）但未配置 Basic Auth："+
			"请设 APP_OBSERVABILITY_METRICS_USERNAME 与 APP_OBSERVABILITY_METRICS_PASSWORD，"+
			"或把 APP_OBSERVABILITY_METRICS_HOST 改回 127.0.0.1", addr)
	}

	// 默认 registry：与 pkg/alert 的 promauto 计数器同一个（见函数注释）。
	registry, ok := prom.DefaultRegisterer.(*prom.Registry)
	if !ok {
		// 理论上不会发生（DefaultRegisterer 就是 *Registry）；真发生了就退回
		// 库的默认行为，指标少一部分总好过启动失败。
		registry = prom.NewRegistry()
	}

	t := prometheus.NewServerTracer("", path,
		prometheus.WithRegistry(registry),
		// 关掉库自带的那个 0.0.0.0 服务，下面自己起一个受控的。
		prometheus.WithDisableServer(true),
		// **不要**再打开 WithEnableGoCollector：上面换成了 prometheus 的默认
		// registry，而默认 registry 在包初始化时就已经注册过 GoCollector 与
		// ProcessCollector 了。库里那个开关走的是 MustRegister，重复注册直接
		// panic —— 也就是说"打开指标"这件事本身会让进程起不来
		// （METRICS_ENABLED 默认 false，所以一直没人踩到）。
		// Go 运行时指标不会因此缺失：默认 registry 里本来就有。
	)

	mux := http.NewServeMux()
	handler := promhttp.HandlerFor(registry, promhttp.HandlerOpts{ErrorHandling: promhttp.ContinueOnError})
	if authEnabled {
		handler = basicAuth(handler, m.Username, m.Password)
	}
	mux.Handle(path, handler)

	go func() {
		hlog.Infof("[METRICS] 指标端点已启动: http://%s%s (basic_auth=%v)", addr, path, authEnabled)
		// 不用 hlog.Fatal：指标端口起不来（端口被占）不该把整个业务进程带走。
		if err := http.ListenAndServe(addr, mux); err != nil { //nolint:gosec // 指标端点，无需 ReadHeaderTimeout
			hlog.Errorf("[METRICS] 指标端点启动失败 addr=%s: %v", addr, err)
		}
	}()

	return t, nil
}

// basicAuth 给 /metrics 加一道 HTTP Basic Auth。
//
// 用 subtle.ConstantTimeCompare 而不是 ==：口令比较的耗时若与匹配前缀长度相关，
// 就可以被逐字节试出来。这里请求不限速（指标端点通常也不该限速），
// 时序侧信道是实打实可利用的。
func basicAuth(next http.Handler, username, password string) http.Handler {
	wantUser := []byte(username)
	wantPass := []byte(password)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		user, pass, ok := r.BasicAuth()
		// 两个比较都要跑完，不能因为用户名先错就短路返回——那本身就是一个时序信号。
		userOK := subtle.ConstantTimeCompare([]byte(user), wantUser) == 1
		passOK := subtle.ConstantTimeCompare([]byte(pass), wantPass) == 1
		if !ok || !userOK || !passOK {
			w.Header().Set("WWW-Authenticate", `Basic realm="metrics"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// isLoopbackHost 判断绑定地址是否只对本机可见。
func isLoopbackHost(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}
