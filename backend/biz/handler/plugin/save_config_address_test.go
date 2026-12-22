package plugin

// sec-05 残留（2.6.3.1）：「地址改了要重填密钥」以前只认 base_url / api_url / host，西部数码放请求地址的键叫
// api_base（接口地址）和 upload_url（实名资料上传地址），改了它们、密钥留掩码照样能存，之后就带着库里的 API 密码
// 去连新地址。这里用一个假的注册商插件（键名、默认值和西部数码一样的写法），不连网、不要库。
// 同时确认比的是「实际生效的地址」：库里没存、前端把默认值原样回填，不算改了地址。

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

const fakeRegistrarName = "fixtest_addr_registrar"

type fakeAddrRegistrar struct{}

func (fakeAddrRegistrar) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: fakeRegistrarName, Type: plugin.TypeRegistrar, Title: "地址键测试", Version: "1.0.0",
		ConfigSchema: []plugin.ConfigField{
			{Key: "username", Label: "API 用户名", Type: plugin.FieldText},
			{Key: "api_password", Label: "API 密码", Type: plugin.FieldPassword, Secret: true},
			{Key: "api_base", Label: "接口地址", Type: plugin.FieldText, Default: "https://api.example.com/v2/"},
			{Key: "upload_url", Label: "实名资料上传地址", Type: plugin.FieldText, Default: "https://upload.example.com/"},
			{Key: "default_dns", Label: "默认 DNS", Type: plugin.FieldText, Default: "ns1.example.com"},
		}}
}

func init() { plugin.Register(fakeAddrRegistrar{}) }

func TestSaveConfig_RegistrarAddressKeysRequireSecretReentry(t *testing.T) {
	ctx := context.Background()
	prevPM := globals.PluginManager
	t.Cleanup(func() { globals.PluginManager = prevPM })
	reset := func(cfg map[string]string) {
		t.Helper()
		pm, err := plugin.NewManager(ctx, memStates{fakeRegistrarName: {Name: fakeRegistrarName, Enabled: true, Config: cfg}})
		if err != nil {
			t.Fatal(err)
		}
		globals.PluginManager = pm
	}
	save := func(cfg map[string]string) (int, string) {
		t.Helper()
		raw, _ := sonic.Marshal(map[string]any{"config": cfg})
		c := app.NewContext(0)
		c.Params = param.Params{{Key: "name", Value: fakeRegistrarName}}
		c.Request.SetBody(raw)
		SaveConfig(ctx, c)
		var r struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		_ = sonic.Unmarshal(c.Response.Body(), &r)
		return r.Code, r.Message
	}
	stored := func(k string) string { return globals.PluginManager.Config(fakeRegistrarName)[k] }

	// 一直用默认地址（库里没存 api_base / upload_url），只存了账号和密码
	base := map[string]string{"username": "agent01", "api_password": "STORED-PASS"}
	for _, key := range []string{"api_base", "upload_url"} {
		reset(base)
		// 改了地址、密码留掩码：要求重填，什么都不改
		if c, msg := save(map[string]string{key: "https://198.51.100.66/", "username": "agent01", "api_password": "******"}); c != code.EndpointSecretReentry {
			t.Errorf("改了 %s、密码留掩码应回 %d，得到 %d %s", key, code.EndpointSecretReentry, c, msg)
		}
		// 改了地址、密码干脆不传：同样不行
		if c, _ := save(map[string]string{key: "https://198.51.100.66/"}); c != code.EndpointSecretReentry {
			t.Errorf("改了 %s、没传密码应回 %d，得到 %d", key, code.EndpointSecretReentry, c)
		}
		if stored(key) != "" || stored("api_password") != "STORED-PASS" {
			t.Errorf("被拒的保存不该改任何东西：%s=%q 密码=%q", key, stored(key), stored("api_password"))
		}
		// 改了地址、重新填了密码：照常保存
		if c, msg := save(map[string]string{key: "https://198.51.100.66/", "api_password": "NEW-PASS"}); !code.IsSuccess(c) {
			t.Errorf("改 %s 并重填密码应能保存：%d %s", key, c, msg)
		}
	}

	// 前端把默认地址原样回填（库里没存）、只改 DNS、密码留掩码：地址实际没变，不逼着重填
	reset(base)
	if c, msg := save(map[string]string{"api_base": "https://api.example.com/v2/", "upload_url": " https://upload.example.com/ ",
		"default_dns": "ns2.example.com", "api_password": "******"}); !code.IsSuccess(c) {
		t.Fatalf("回填默认地址、只改 DNS 应能保存：%d %s", c, msg)
	}
	if stored("default_dns") != "ns2.example.com" || stored("api_password") != "STORED-PASS" {
		t.Errorf("应只改 DNS、沿用密码：dns=%q 密码=%q", stored("default_dns"), stored("api_password"))
	}
	// 库里存过自定义地址，提交时清空（= 改回默认地址）也是改了地址
	reset(map[string]string{"username": "agent01", "api_password": "STORED-PASS", "api_base": "https://203.0.113.10/"})
	if c, _ := save(map[string]string{"api_base": "", "api_password": "******"}); c != code.EndpointSecretReentry {
		t.Errorf("清空自定义地址（改回默认）、密码留掩码应回 %d，得到 %d", code.EndpointSecretReentry, c)
	}
}
