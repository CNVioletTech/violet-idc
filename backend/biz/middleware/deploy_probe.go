package middleware

import (
	"context"
	"strings"
	"sync"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
)

// 部署自检：从真实流量里认出"反向代理少配了一行"。
//
// 单文件部署（宝塔面板等）时 nginx 配置是客户自己拼的，我们控制不到。
// 少一行的后果都不是报错，而是某个功能安静地坏掉：
//
//   - 少 X-Forwarded-Proto：站点是 https，程序却以为自己在明文上 ——
//     登录 Cookie 不带 Secure、支付回调地址拼成 http。表现是"偶尔掉登录"
//     和"支付回调收不到"，没人会想到是反代少了一行。
//   - 少 WebSocket 升级头：控制台的实时刷新退回 60 秒轮询（页面"有点卡"），
//     noVNC 远程控制台直接连不上。浏览器控制台里是一条 400，服务端什么都不打。
//
// 这两件事在服务端是**看得出来的**，那就不该让客户去猜：
//
//   - https 页面发来的请求（Referer/Origin 是 https 且同主机）却没有
//     X-Forwarded-Proto: https → 反代没传协议头；
//   - 打到 WebSocket 路由上的请求没有 Upgrade: websocket → 反代把升级头吃了。
//
// 都是提示不是判定（curl 一下 ws 路径也会命中），所以用 24 小时滚动窗口计数，
// 配好之后提示自然消失。展示在管理端首页的部署引导条里。
const (
	// DeployIssueForwardedProto 反代没传 X-Forwarded-Proto
	DeployIssueForwardedProto = "forwarded_proto"
	// DeployIssueWebSocket 反代没传 WebSocket 升级头
	DeployIssueWebSocket = "websocket_upgrade"
)

// wsPaths 需要 WebSocket 升级的路由前缀，与 deploy/docker/nginx-site.conf
// 里单独开升级头的那几个 location 一一对应。加新的 ws 路由要同步这里，
// 否则客户的反代漏配时这里探不到。
var wsPaths = []string{"/api/v1/ws", "/api/v1/admin/ws", "/api/v1/console/ws/"}

// DeployProbe 记录上面两类反代配置缺失。只观察，不拦截。
func DeployProbe() app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		path := string(c.Path())

		// ① WebSocket 路由却没有升级头
		if isWSPath(path) && !strings.EqualFold(string(c.GetHeader("Upgrade")), "websocket") {
			deployProbe.record(DeployIssueWebSocket, path)
		}

		// ② 页面在 https 上，转发过来却没说协议
		if !strings.EqualFold(string(c.GetHeader("X-Forwarded-Proto")), "https") {
			if ref := httpsOrigin(c); ref != "" {
				deployProbe.record(DeployIssueForwardedProto, ref)
			}
		}

		c.Next(ctx)
	}
}

func isWSPath(p string) bool {
	for _, w := range wsPaths {
		if p == w || strings.HasPrefix(p, w+"/") || (strings.HasSuffix(w, "/") && strings.HasPrefix(p, w)) {
			return true
		}
	}
	return false
}

// httpsOrigin 判断这次请求是不是从本站的 https 页面发出来的，是则返回那个来源。
//
// 只认**同主机**的 Referer/Origin：别的站点跳过来的链接说明不了本站的部署形态，
// 而浏览器不允许 https 页面向 http 接口发 XHR（混合内容会被直接拦掉），
// 所以"来源是本站 https 页面"基本等价于"这次请求在 TLS 后面"。
func httpsOrigin(c *app.RequestContext) string {
	host := string(c.Host())
	for _, h := range []string{"Origin", "Referer"} {
		v := strings.TrimSpace(string(c.GetHeader(h)))
		if !strings.HasPrefix(strings.ToLower(v), "https://") {
			continue
		}
		rest := v[len("https://"):]
		if i := strings.IndexAny(rest, "/?#"); i >= 0 {
			rest = rest[:i]
		}
		if rest != "" && strings.EqualFold(rest, host) {
			return v
		}
	}
	return ""
}

// DeploySignal 一类问题的观测结果。
type DeploySignal struct {
	Key      string `json:"key"`
	Count    int64  `json:"count"`
	LastSeen string `json:"last_seen"`
	Sample   string `json:"sample"`
}

type deployProbeState struct {
	mu   sync.Mutex
	sigs map[string]*deploySignalState
}

type deploySignalState struct {
	count     int64
	firstSeen time.Time
	lastSeen  time.Time
	sample    string
}

var deployProbe = deployProbeState{sigs: map[string]*deploySignalState{}}

const deployProbeWindow = 24 * time.Hour

func (p *deployProbeState) record(key, sample string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := time.Now()
	s := p.sigs[key]
	if s == nil {
		s = &deploySignalState{firstSeen: now}
		p.sigs[key] = s
	}
	// 24 小时滚动窗口：改好配置之后提示会自然消失，不用重启也不用手动点掉
	if now.Sub(s.firstSeen) > deployProbeWindow {
		s.firstSeen, s.count = now, 0
	}
	s.count++
	s.lastSeen = now
	if len(sample) > 200 {
		sample = sample[:200]
	}
	s.sample = sample
}

// DeployProbeRead 读取当前窗口内命中的问题；没有则返回空切片。
func DeployProbeRead() []DeploySignal {
	deployProbe.mu.Lock()
	defer deployProbe.mu.Unlock()
	out := []DeploySignal{}
	for key, s := range deployProbe.sigs {
		if s.count == 0 || time.Since(s.firstSeen) > deployProbeWindow {
			continue
		}
		out = append(out, DeploySignal{
			Key:      key,
			Count:    s.count,
			LastSeen: s.lastSeen.Format(time.RFC3339),
			Sample:   s.sample,
		})
	}
	return out
}

// DeployProbeReset 清空观测（测试用，也给"我已经改好了，马上看结果"留个口子）。
func DeployProbeReset() {
	deployProbe.mu.Lock()
	deployProbe.sigs = map[string]*deploySignalState{}
	deployProbe.mu.Unlock()
}
