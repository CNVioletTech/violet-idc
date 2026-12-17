package realname

import (
	"context"
	"crypto"
	"crypto/rand"
	"crypto/rsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/plugin"
)

// 本测试**绝不触碰真实支付宝**：起一个本地 httptest 网关冒充支付宝，
// 用测试内现生成的 RSA 密钥对签响应。支付宝身份认证按次真实扣费，
// 任何指向 openapi.alipay.com 的调用都不允许出现在自动化测试里。

// memStore 内存版插件状态存储，避免测试依赖数据库。
type memStore struct{ states map[string]plugin.State }

func (m *memStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m.states, nil }
func (m *memStore) Save(_ context.Context, s plugin.State) error {
	m.states[s.Name] = s
	return nil
}

// mockGateway 冒充支付宝网关：按 method 参数返回预置的、已签名的响应。
type mockGateway struct {
	priv     *rsa.PrivateKey // 「支付宝私钥」，用来签响应
	bodies   map[string]string
	lastForm url.Values
}

func (g *mockGateway) handler(w http.ResponseWriter, r *http.Request) {
	_ = r.ParseForm()
	g.lastForm = r.Form
	method := r.Form.Get("method")
	biz, ok := g.bodies[method]
	if !ok {
		http.Error(w, "unexpected method "+method, http.StatusBadRequest)
		return
	}
	// 签名针对的是响应里业务节点的**原始字节**（见 alipay.Client.decode），
	// 所以先定字符串、再对同一份字符串签名、最后原样拼进响应。
	sum := sha256.Sum256([]byte(biz))
	sig, err := rsa.SignPKCS1v15(rand.Reader, g.priv, crypto.SHA256, sum[:])
	if err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	field := strings.ReplaceAll(method, ".", "_") + "_response"
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write([]byte(`{"` + field + `":` + biz + `,"sign":"` +
		base64.StdEncoding.EncodeToString(sig) + `"}`))
}

// setupPlugin 起 mock 网关并把插件配置指过去，返回插件与网关。
func setupPlugin(t *testing.T, bodies map[string]string) (alipayPlugin, *mockGateway) {
	t.Helper()

	appKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成应用私钥失败: %v", err)
	}
	aliKey, err := rsa.GenerateKey(rand.Reader, 2048)
	if err != nil {
		t.Fatalf("生成支付宝密钥失败: %v", err)
	}
	appPriv, err := x509.MarshalPKCS8PrivateKey(appKey)
	if err != nil {
		t.Fatalf("编码应用私钥失败: %v", err)
	}
	aliPub, err := x509.MarshalPKIXPublicKey(&aliKey.PublicKey)
	if err != nil {
		t.Fatalf("编码支付宝公钥失败: %v", err)
	}

	gw := &mockGateway{priv: aliKey, bodies: bodies}
	srv := httptest.NewServer(http.HandlerFunc(gw.handler))
	t.Cleanup(srv.Close)

	// 网关地址里带 sandbox：pkg/alipay.ClientFor 据此走非生产分支，
	// 从根上杜绝任何走到真实支付宝域名的可能。
	gatewayURL := srv.URL + "/sandbox/gateway.do"

	store := &memStore{states: map[string]plugin.State{
		"alipay_realname": {
			Name:    "alipay_realname",
			Enabled: true,
			Config: map[string]string{
				"app_id":            "2021000000000000",
				"private_key":       base64.StdEncoding.EncodeToString(appPriv),
				"alipay_public_key": base64.StdEncoding.EncodeToString(aliPub),
				"gateway_url":       gatewayURL,
				"biz_code":          "FACE",
				"return_url":        "https://console.example.com/finance/account",
			},
		},
	}}
	mgr, err := plugin.NewManager(context.Background(), store)
	if err != nil {
		t.Fatalf("初始化插件管理器失败: %v", err)
	}
	old := globals.PluginManager
	globals.PluginManager = mgr
	t.Cleanup(func() { globals.PluginManager = old })

	return alipayPlugin{}, gw
}

func TestAlipayInitializeAndCertifyURL(t *testing.T) {
	p, gw := setupPlugin(t, map[string]string{
		"alipay.user.certify.open.initialize": `{"code":"10000","msg":"Success","certify_id":"cert_20260727_test001"}`,
	})
	ctx := context.Background()

	res, err := p.Initialize(ctx, plugin.RealNameInitRequest{
		OuterOrderNo: "rn260727aabbccddeeff00112233",
		CertName:     "张三",
		CertNo:       "110101199001011234",
	})
	if err != nil {
		t.Fatalf("Initialize 失败: %v", err)
	}
	if res.CertifyID != "cert_20260727_test001" {
		t.Fatalf("certify_id 不符，got %q", res.CertifyID)
	}

	// 发出去的 biz_content 必须带支付宝要求的固定字段，否则线上直接被拒
	biz := gw.lastForm.Get("biz_content")
	for _, want := range []string{
		`"outer_order_no":"rn260727aabbccddeeff00112233"`,
		`"biz_code":"FACE"`,
		`"identity_type":"CERT_INFO"`,
		`"cert_type":"IDENTITY_CARD"`,
		`"cert_name":"张三"`,
		`"cert_no":"110101199001011234"`,
		`"return_url":"https://console.example.com/finance/account"`,
	} {
		if !strings.Contains(biz, want) {
			t.Errorf("biz_content 缺少 %s\n实际: %s", want, biz)
		}
	}
	if got := gw.lastForm.Get("method"); got != "alipay.user.certify.open.initialize" {
		t.Errorf("method 不符: %s", got)
	}

	// CertifyURL 只在本地拼签名 URL，不发请求、不产生费用
	u, err := p.CertifyURL(ctx, res.CertifyID)
	if err != nil {
		t.Fatalf("CertifyURL 失败: %v", err)
	}
	parsed, err := url.Parse(u)
	if err != nil {
		t.Fatalf("CertifyURL 返回的不是合法 URL: %v", err)
	}
	q := parsed.Query()
	if q.Get("method") != "alipay.user.certify.open.certify" {
		t.Errorf("跳转 URL method 不符: %s", q.Get("method"))
	}
	if !strings.Contains(q.Get("biz_content"), res.CertifyID) {
		t.Errorf("跳转 URL 未携带 certify_id: %s", q.Get("biz_content"))
	}
	if q.Get("sign") == "" {
		t.Error("跳转 URL 没有签名")
	}
}

func TestAlipayQueryPassed(t *testing.T) {
	p, _ := setupPlugin(t, map[string]string{
		"alipay.user.certify.open.query": `{"code":"10000","msg":"Success","passed":"T","identity_info":"{\"cert_name\":\"张三\"}"}`,
	})
	res, err := p.Query(context.Background(), "cert_20260727_test001")
	if err != nil {
		t.Fatalf("Query 失败: %v", err)
	}
	if !res.Done || !res.Passed {
		t.Fatalf("应为已完成且通过，got done=%v passed=%v", res.Done, res.Passed)
	}
	if res.IdentityInfo == "" {
		t.Error("identity_info 未透传")
	}
}

func TestAlipayQueryNotPassed(t *testing.T) {
	p, _ := setupPlugin(t, map[string]string{
		"alipay.user.certify.open.query": `{"code":"10000","msg":"Success","passed":"F","sub_msg":"人脸比对不通过"}`,
	})
	res, err := p.Query(context.Background(), "cert_x")
	if err != nil {
		t.Fatalf("Query 失败: %v", err)
	}
	if !res.Done || res.Passed {
		t.Fatalf("应为已完成且未通过，got done=%v passed=%v", res.Done, res.Passed)
	}
	if res.FailReason != "人脸比对不通过" {
		t.Errorf("未通过原因不符: %q", res.FailReason)
	}
}

// 用户还没走完流程：必须降级成「进行中」，而不是当成故障——
// 当成故障就会把用户卡在审核中且前端报错，正是这次要修的病。
func TestAlipayQueryInProgress(t *testing.T) {
	p, _ := setupPlugin(t, map[string]string{
		"alipay.user.certify.open.query": `{"code":"40004","msg":"Business Failed","sub_code":"CERTIFY_NOT_FINISH","sub_msg":"认证未完成"}`,
	})
	res, err := p.Query(context.Background(), "cert_x")
	if err != nil {
		t.Fatalf("进行中不应报错: %v", err)
	}
	if res.Done {
		t.Fatal("进行中不应标记为已完成")
	}
}

func TestAlipayQueryRealFailure(t *testing.T) {
	p, _ := setupPlugin(t, map[string]string{
		"alipay.user.certify.open.query": `{"code":"40004","msg":"Business Failed","sub_code":"CERTIFY_NOT_EXIST","sub_msg":"认证记录不存在"}`,
	})
	if _, err := p.Query(context.Background(), "cert_x"); err == nil {
		t.Fatal("真实业务失败必须报错，交给上层保持审核中 + 人工兜底")
	}
}

// 未配置凭据时必须给出明确报错，不能把「没配」伪装成渠道故障。
func TestAlipayNotConfigured(t *testing.T) {
	store := &memStore{states: map[string]plugin.State{}}
	mgr, err := plugin.NewManager(context.Background(), store)
	if err != nil {
		t.Fatal(err)
	}
	old := globals.PluginManager
	globals.PluginManager = mgr
	t.Cleanup(func() { globals.PluginManager = old })

	if _, err := (alipayPlugin{}).Initialize(context.Background(), plugin.RealNameInitRequest{
		CertName: "张三", CertNo: "110101199001011234",
	}); err == nil {
		t.Fatal("未配置凭据时 Initialize 应报错")
	}
}

// 微信占位插件不能被注册进 registry：注册了运营就能在后台点「启用」，
// 一启用所有实名请求全挂。
func TestWechatPlaceholderNotRegistered(t *testing.T) {
	if _, ok := plugin.Get("wechat_realname"); ok {
		t.Fatal("微信实名占位插件不应被注册")
	}
	for _, p := range plugin.ByType(plugin.TypeRealName) {
		if p.Manifest().Name == "wechat_realname" {
			t.Fatal("微信实名占位插件出现在 realname 插件列表里")
		}
	}
}

// passed=F 且没有任何失败原因 = 用户还没走完流程，不是认证失败。
//
// 这个用例来自线上真实故障：用户在电脑上点了认证但完不成（认证页是 alipays://
// 深度链接，桌面浏览器唤不起支付宝 App），query 返回 passed=F 且无 sub_msg，
// 被判成「未通过」。代价不只是状态错——「未通过」不是「进行中」，
// 复用窗口失效，用户每重试一次就真调一次 initialize（按次计费），
// 实测连续产生了 4 次计费调用。
func TestAlipayQueryNotFinishedIsNotFailure(t *testing.T) {
	p, _ := setupPlugin(t, map[string]string{
		"alipay.user.certify.open.query": `{"code":"10000","msg":"Success","passed":"F"}`,
	})
	res, err := p.Query(context.Background(), "cert_20260729_unfinished")
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	if res.Done {
		t.Errorf("无失败原因的 passed=F 应视为尚未完成(Done=false)，got Done=%v passed=%v reason=%q",
			res.Done, res.Passed, res.FailReason)
	}
}

// 有具体失败原因时才算真的没通过 —— 这条守住上面那条改动的边界，
// 避免把「确实认证失败」也一并当成「还没做完」而永远停在进行中。
func TestAlipayQueryFailedWithReasonStaysFailed(t *testing.T) {
	p, _ := setupPlugin(t, map[string]string{
		"alipay.user.certify.open.query": `{"code":"10000","msg":"Success","passed":"F","sub_msg":"身份证号与姓名不一致"}`,
	})
	res, err := p.Query(context.Background(), "cert_20260729_failed")
	if err != nil {
		t.Fatalf("不该报错: %v", err)
	}
	if !res.Done || res.Passed {
		t.Fatalf("带失败原因应为已完成且未通过，got done=%v passed=%v", res.Done, res.Passed)
	}
	if res.FailReason != "身份证号与姓名不一致" {
		t.Errorf("失败原因未透传: %q", res.FailReason)
	}
}
