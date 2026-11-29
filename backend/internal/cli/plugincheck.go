package cli

import (
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/wasmhost"
	"Printf/backend_template/pkg/wasmplugin"
	"context"
	"fmt"
	"github.com/bytedance/sonic"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/httpx"
)

// PluginCheck `smart plugin-check <base_url> <secret> [--smoke]`
//
// 开发者本地自检一个进程外插件服务，不需要装数据库、不需要起主程序：
//  1. 清单：能拉到、契约版本对、字段合法；
//  2. 健康：/health 2xx；
//  3. 签名：用错误密钥请求必须被拒（否则任何人都能调你的插件）；
//  4. 重放：同一份签名再发一次必须被拒（nonce 去重）；
//  5. --smoke：按类型真的调一遍动词（支付会创建一张测试支付单，只对沙箱环境用）。
//
// config 是 --config k=v 传进来的后台配置，冒烟时随请求下发（如商户号、测试密钥）。
func PluginCheck(baseURL, secret string, smoke bool, config map[string]string) int {
	if strings.HasSuffix(strings.ToLower(baseURL), ".wasm") {
		return WasmCheck(baseURL, smoke, config)
	}
	ok := true
	step := func(name string, err error) {
		if err != nil {
			ok = false
			fmt.Printf("  ✗ %s：%v\n", name, err)
		} else {
			fmt.Printf("  ✓ %s\n", name)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	base, err := extplugin.ValidateBaseURL(baseURL, true)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	fmt.Printf("插件自检 %s\n", base)
	// plugin-check 是开发者本机跑的自检工具，目标多半是 localhost：不拦内网，但仍钉 IP、不跟随重定向
	c := &extplugin.Client{BaseURL: base, Secret: secret, AllowPrivate: true}

	mf, err := c.FetchManifest(ctx)
	step("读取清单 GET /manifest", err)
	if err != nil {
		return 1
	}
	step("清单校验", mf.Validate())
	fmt.Printf("    name=%s type=%s version=%s contract=%d capabilities=%v config=%d 项\n",
		mf.Name, mf.Type, mf.Version, mf.Contract, mf.Capabilities, len(mf.ConfigSchema))

	step("健康检查 GET /health", c.Health(ctx))

	// 错误密钥必须被拒
	bad := &extplugin.Client{BaseURL: base, Secret: secret + "x", AllowPrivate: true}
	if _, err := bad.FetchManifest(ctx); err == nil {
		step("签名校验（错误密钥应被拒）", fmt.Errorf("用错误的密钥也能读到清单：插件没有校验签名"))
	} else {
		step("签名校验（错误密钥应被拒）", nil)
	}

	// 重放：同一份 ts/nonce/签名再发一次
	step("重放拒绝（同一 nonce 第二次应被拒）", replayCheck(ctx, base, secret))

	if smoke && mf.Type == plugin.TypeProvisioner {
		// 开通类动词就是 HTTP 开通驱动契约：这里只探 /status（不建资源）
		_, err := c.Call(ctx, "/status", map[string]any{"instance_no": "plugin-check", "external_id": ""})
		step("动词冒烟（/status）", err)
	} else if smoke {
		p, err := extplugin.New(mf, c, func(string) map[string]string { return config })
		if err != nil {
			step("构造适配器", err)
			return 1
		}
		step("动词冒烟", smokePlugin(ctx, p, mf))
	} else {
		fmt.Println("  - 动词冒烟未运行（加 --smoke 会真的调用一遍，支付类会创建测试支付单）")
	}
	if !ok {
		fmt.Println("结果：有未通过项，请按上面的提示修正后再提交审核")
		return 1
	}
	fmt.Println("结果：全部通过")
	return 0
}

func replayCheck(ctx context.Context, base, secret string) error {
	ts := strconv.FormatInt(time.Now().Unix(), 10)
	nonce, _ := extplugin.NewNonce()
	do := func() (int, error) {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, base+extplugin.PathManifest, nil)
		req.Header.Set("X-Smart-Contract", strconv.Itoa(extplugin.ContractVersion))
		req.Header.Set("X-Smart-Timestamp", ts)
		req.Header.Set("X-Smart-Nonce", nonce)
		req.Header.Set("X-Smart-Signature", extplugin.Sign(secret, ts, http.MethodGet, req.URL.EscapedPath(), nonce, nil))
		resp, err := (&http.Client{Timeout: 10 * time.Second, CheckRedirect: httpx.NoRedirect}).Do(req)
		if err != nil {
			return 0, err
		}
		defer resp.Body.Close()
		_, _ = httpx.ReadLimited(resp.Body, 1<<20)
		return resp.StatusCode, nil
	}
	first, err := do()
	if err != nil {
		return err
	}
	if first < 200 || first >= 300 {
		return fmt.Errorf("第一次请求就被拒（HTTP %d），无法验证重放", first)
	}
	second, err := do()
	if err != nil {
		return err
	}
	if second >= 200 && second < 300 {
		return fmt.Errorf("同一 nonce 第二次请求仍被接受（HTTP %d）：插件没有做 nonce 去重", second)
	}
	return nil
}

// WasmCheck `smart plugin-check <file.wasm> [--smoke] [--config k=v]`：
// 编译、读清单、校验；--smoke 在沙箱里真的调一遍动词（宿主 http 放行清单 host_allow 与本机地址）。
func WasmCheck(path string, smoke bool, config map[string]string) int {
	return wasmCheck(path, smoke, config, false)
}

// WasmManifestJSON `plugin-check x.wasm --json`：只把清单以 JSON 打到 stdout（发布脚本用）。
func WasmManifestJSON(path string) int { return wasmCheck(path, false, nil, true) }

func wasmCheck(path string, smoke bool, config map[string]string, jsonOnly bool) int {
	ok := true
	step := func(name string, err error) {
		if err != nil {
			ok = false
			fmt.Printf("  ✗ %s：%v\n", name, err)
		} else {
			fmt.Printf("  ✓ %s\n", name)
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	if !jsonOnly {
		fmt.Printf("WASM 插件自检 %s\n", path)
	}
	wasm, err := os.ReadFile(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 2
	}
	if !jsonOnly {
		fmt.Printf("    文件 %d 字节\n", len(wasm))
	}
	rt := wasmhost.New(ctx)
	defer rt.Close(ctx)
	mod, err := rt.Compile(ctx, wasm)
	if jsonOnly && err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !jsonOnly {
		step("编译并检查导出（smart_alloc / smart_call）", err)
	}
	if err != nil {
		return 1
	}
	mf, err := wasmplugin.ReadManifest(ctx, mod)
	if jsonOnly {
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		b, _ := sonic.MarshalIndent(mf, "", "  ")
		fmt.Println(string(b))
		return 0
	}
	step("读取并校验清单（manifest 动词）", err)
	if err != nil {
		return 1
	}
	fmt.Printf("    name=%s type=%s version=%s contract=%d capabilities=%v host_allow=%v config=%d 项\n",
		mf.Name, mf.Type, mf.Version, mf.Contract, mf.Capabilities, mf.HostAllow, len(mf.ConfigSchema))
	if len(mf.HostAllow) == 0 {
		fmt.Println("    提示：host_allow 为空，插件将无法发出任何 HTTP 请求")
	}
	if smoke {
		env := &wasmhost.Env{Plugin: mf.Name, KV: wasmhost.NewMemKV(), AllowPrivate: true,
			AllowHosts: append(append([]string{}, mf.HostAllow...), "127.0.0.1", "localhost"),
			Log:        func(l, m string) { fmt.Printf("    [log %s] %s\n", l, m) }}
		p, err := wasmplugin.New(mod, mf, func(string) map[string]string { return config }, func() *wasmhost.Env { return env })
		if err != nil {
			step("构造适配器", err)
			return 1
		}
		step("动词冒烟", smokePlugin(ctx, p, mf))
	} else {
		fmt.Println("  - 动词冒烟未运行（加 --smoke 会在沙箱里真的调用一遍）")
	}
	if !ok {
		fmt.Println("结果：有未通过项，请按上面的提示修正后再提交审核")
		return 1
	}
	fmt.Println("结果：全部通过")
	return 0
}

// smokePlugin 按类型通过 Go 接口调一遍（HTTP 与 WASM 插件共用）。
func smokePlugin(ctx context.Context, p plugin.Plugin, mf *extplugin.Manifest) error {
	var errs []string
	try := func(name string, fn func() error) {
		if err := fn(); err != nil {
			errs = append(errs, name+": "+err.Error())
		} else {
			fmt.Printf("    ✓ %s\n", name)
		}
	}
	switch v := p.(type) {
	case plugin.PaymentPlugin:
		no := "CHK" + strconv.FormatInt(time.Now().UnixNano(), 10)
		try("payment/create", func() error {
			_, err := v.CreatePayment(ctx, plugin.PaymentRequest{Subject: "plugin-check", OutTradeNo: no, Amount: "0.01", Currency: "CNY", BaseAmount: "0.01",
				NotifyURL: "https://example.invalid/notify", ReturnURL: "https://example.invalid/"})
			return err
		})
		if mf.Has("query") {
			try("payment/query", func() error { _, err := v.Query(ctx, no); return err })
		}
		// 回调验签：送一条假回调，插件必须"有回应"——要么解析出单号，要么明确报验签失败；
		// 直接崩、超时、返回不合契约的形状才算不通过
		try("payment/verify-callback（假回调应被明确拒绝或解析）", func() error {
			_, err := v.VerifyCallback(ctx, plugin.CallbackData{Body: []byte(`{"out_trade_no":"` + no + `","total_amount":"0.01","paid":true,"sign":"plugin-check"}`),
				Form: map[string][]string{"out_trade_no": {no}}, Header: map[string][]string{"X-Plugin-Check": {"1"}}})
			if err != nil && (strings.Contains(err.Error(), "不可达") || strings.Contains(err.Error(), "超时") || strings.Contains(err.Error(), "形状")) {
				return err
			}
			return nil
		})
		if mf.Has("refund") {
			try("payment/refund", func() error {
				_, err := v.Refund(ctx, plugin.RefundRequest{OutTradeNo: no, RefundNo: no + "R", Amount: "0.01", TotalAmount: "0.01", Reason: "plugin-check"})
				return err
			})
		}
	case plugin.NotificationPlugin:
		try("notify/send", func() error {
			return v.Send(ctx, plugin.NotifyMessage{To: "plugin-check@example.invalid", Subject: "plugin-check", Content: "hello"})
		})
	case plugin.CaptchaPlugin:
		try("captcha/client-config", func() error { _ = v.ClientConfig(ctx); return nil })
		if mf.Has("challenge") {
			try("captcha/challenge", func() error { _, err := v.NewChallenge(ctx); return err })
		}
		try("captcha/verify（乱填的 token 必须失败）", func() error {
			if err := v.Verify(ctx, plugin.CaptchaInput{ID: "plugin-check", Answer: "x", Token: "plugin-check", ClientIP: "127.0.0.1"}); err == nil {
				return fmt.Errorf("随便填的 token 也验证通过了")
			}
			return nil
		})
	case plugin.RealNamePlugin:
		var certifyID string
		try("realname/init", func() error {
			r, err := v.Initialize(ctx, plugin.RealNameInitRequest{OuterOrderNo: "CHK", CertName: "测试", CertNo: "110101190001011234", ReturnURL: "https://example.invalid/"})
			if err == nil {
				certifyID = r.CertifyID
			}
			return err
		})
		if certifyID != "" {
			try("realname/certify-url", func() error { _, err := v.CertifyURL(ctx, certifyID); return err })
			try("realname/query", func() error { _, err := v.Query(ctx, certifyID); return err })
		}
	}
	if len(errs) > 0 {
		return fmt.Errorf("%s", strings.Join(errs, "；"))
	}
	return nil
}
