package delivery_service

// 安全检查第 3 条（错误回显那一半）：测试连接、测试未保存的配置、上游位置候选、镜像导入回给界面的错误里带着上游
// 响应体原文。原来只在「http 状态码后面跟着 { [ <」时去掉，而且正则不跨行；「响应不是 JSON」「解析失败」这类
// 分支、纯文本 / 多行的响应体都会原样带回界面。现在回给界面的一律不带响应体，响应体只写日志，日志里也去掉密钥。

import (
	"bytes"
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

const bodyMark = "BODY-LEAK-7c1"

func TestUpstreamErrTextDropsBody(t *testing.T) {
	cases := map[string]string{
		// 状态码后面：JSON、HTML、纯文本、多行
		`proxmox GET nodes: http 500 {"errors":"` + bodyMark + `"}`:                        "proxmox GET nodes: http 500",
		"upstream GET /instances: http 502 <html>\n<body>" + bodyMark + "</body>\n</html>": "upstream GET /instances: http 502",
		`mofang create failed: http 400 Bad Request ` + bodyMark:                           "mofang create failed: http 400",
		"mofang login failed: http 401 \n" + bodyMark:                                      "mofang login failed: http 401（认证失败：检查账号、密码或密钥）",
		// 我们自己写在状态码后面的说明照旧留着
		`httpdriver /health: 上游返回 http 404（服务能连上，但没有实现 GET /health，或地址填错了）`: `httpdriver /health: 上游返回 http 404（服务能连上，但没有实现 GET /health，或地址填错了）`,
		// 「响应解析失败 / 响应不是 JSON / 没返回……」这类分支后面接的原文
		`proxmox /nodes: 响应解析失败: ` + bodyMark:                        "proxmox /nodes: 响应解析失败",
		`upstream /instances: 响应解析失败: <html>` + bodyMark:             "upstream /instances: 响应解析失败",
		"xinssl /order: 响应不是 JSON: " + bodyMark + "\nmore":           "xinssl /order: 响应不是 JSON",
		`mofang ip list: 响应不是 JSON: ` + bodyMark:                     "mofang ip list: 响应不是 JSON",
		`mfapi GET console/v1/host: 响应不是 JSON 对象: ` + bodyMark:       "mfapi GET console/v1/host: 响应不是 JSON 对象",
		`mofang login: 未返回 access-token: {"msg":"` + bodyMark + `"}`: "mofang login: 未返回 access-token",
		`mfapi login: 上游未返回 jwt: ` + bodyMark:                        "mfapi login: 上游未返回 jwt",
		`upstream 读实例失败: 响应解析不了: ` + bodyMark:                        "upstream 读实例失败: 响应解析不了",
		`mofang create: 响应里没有实例 id: {"x":"` + bodyMark + `"}`:        "mofang create: 响应里没有实例 id",
		`西部数码返回的不是 JSON：` + bodyMark:                                 "西部数码返回的不是 JSON",
		// 兜底：没有已知标记，但后面接了 JSON / HTML / 多行
		`something odd: {"token":"` + bodyMark + `"}`: "something odd",
		"first line\n" + bodyMark:                     "first line",
		// 普通错误不受影响
		`dial tcp 10.0.0.1:8006: connect: connection refused`: `dial tcp 10.0.0.1:8006: connect: connection refused`,
		`upstream /instances: code=500 余额不足`:                  `upstream /instances: code=500 余额不足`,
	}
	for in, want := range cases {
		got := upstreamErrText(errors.New(in))
		if got != want {
			t.Errorf("upstreamErrText(%q)\n got %q\nwant %q", in, got, want)
		}
		if strings.Contains(got, bodyMark) || strings.ContainsAny(got, "\r\n") {
			t.Errorf("回给界面的错误里还有响应体或换行：%q", got)
		}
	}
}

func TestRedactForLog(t *testing.T) {
	in := `upstream POST https://203.0.113.10/orders: http 401 {"api_secret":"SEC-1","password":"PW-2"} token=TK-3&x=1 Authorization: Bearer BR-4 cfg=CFG-5`
	out := redactForLog(in, map[string]string{"base_url": "https://203.0.113.10", "api_secret": "CFG-5", "api_key": "k"})
	for _, s := range []string{"SEC-1", "PW-2", "TK-3", "BR-4", "CFG-5"} {
		if strings.Contains(out, s) {
			t.Errorf("日志里还有密钥 %s：%s", s, out)
		}
	}
	if !strings.Contains(out, "http 401") || !strings.Contains(out, "https://203.0.113.10") {
		t.Errorf("非密钥内容要留着，得到 %s", out)
	}
}

// bodyLeakProbe 探测失败时把上游的多行响应体（里面还回显了配置里的密钥）带进错误的假插件。
type bodyLeakProbe struct{ cfg map[string]string }

const bodyLeakName = "bodyleakfake"

func (*bodyLeakProbe) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: bodyLeakName, Type: plugin.TypeProvisioner, Title: "leak", Version: "0",
		ConfigSchema: []plugin.ConfigField{{Key: "base_url"}, {Key: "api_secret", Secret: true}}}
}
func (*bodyLeakProbe) WithConfig(cfg map[string]string) plugin.Plugin {
	return &bodyLeakProbe{cfg: cfg}
}
func (p *bodyLeakProbe) ProbeEndpoint(context.Context) error {
	return errors.New("bodyleak GET /api/ping: http 502 <html>\n<body>" + bodyMark + " echo secret=" + p.cfg["api_secret"] + "</body>\n</html>")
}
func (*bodyLeakProbe) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*bodyLeakProbe) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*bodyLeakProbe) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*bodyLeakProbe) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*bodyLeakProbe) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*bodyLeakProbe) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{}, nil
}

func init() { plugin.Register(&bodyLeakProbe{}) }

func TestConfigErrorHasNoBodyAndLogHasNoSecret(t *testing.T) {
	f := setup(t)
	const secret = "CFG-SECRET-7731"
	var buf bytes.Buffer
	hlog.SetOutput(&buf)
	hlog.SetLevel(hlog.LevelInfo)
	defer hlog.SetOutput(os.Stderr)

	r, fl := TestConfig(f.ctx, bodyLeakName, map[string]string{"base_url": "https://203.0.113.10", "api_secret": secret}, 0)
	if fl != nil {
		t.Fatal(fl)
	}
	if r.OK || r.Error == "" {
		t.Fatalf("应探测失败，得到 %+v", r)
	}
	if strings.Contains(r.Error, bodyMark) || strings.Contains(r.Error, secret) || strings.ContainsAny(r.Error, "\r\n") {
		t.Fatalf("回给界面的错误里有响应体 / 密钥 / 换行：%q", r.Error)
	}
	if r.Error != "bodyleak GET /api/ping: http 502" {
		t.Fatalf("回给界面的错误应只留「哪个接口、什么状态码」，得到 %q", r.Error)
	}
	logs := buf.String()
	if !strings.Contains(logs, bodyMark) {
		t.Fatalf("响应体原文要写进日志（排查用），日志里没有：%s", logs)
	}
	if strings.Contains(logs, secret) {
		t.Fatalf("日志里不能有密钥：%s", logs)
	}
}
