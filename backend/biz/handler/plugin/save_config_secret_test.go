package plugin

// 插件全局配置改了出站地址（base_url / api_url），密钥还是掩码或干脆没传：不能沿用库里的旧密钥，要求重新填写
// （cr-1210 sec-05，和接入点安全检查第 4 条同一条规则）。否则把易支付 base_url 改成自己的服务器、密钥留掩码，
// 之后一次补单查单就会把商户 key 发到新地址。用真实的易支付插件（base_url 普通项、key 密钥）。不连网、不要库。

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
	_ "Printf/backend_template/plugins/notification"
	_ "Printf/backend_template/plugins/payment"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/route/param"
)

func TestSaveConfig_URLChangeRequiresSecretReentry(t *testing.T) {
	ctx := context.Background()
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, memStates{"epay": {Name: "epay", Enabled: true, Config: map[string]string{
		"base_url": "https://203.0.113.10", "pid": "1001", "key": "STORED-KEY",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })

	save := func(cfg map[string]string) (int, string) {
		t.Helper()
		raw, _ := sonic.Marshal(map[string]any{"config": cfg})
		c := app.NewContext(0)
		c.Params = param.Params{{Key: "name", Value: "epay"}}
		c.Request.SetBody(raw)
		SaveConfig(ctx, c)
		var r struct {
			Code    int    `json:"code"`
			Message string `json:"message"`
		}
		_ = sonic.Unmarshal(c.Response.Body(), &r)
		return r.Code, r.Message
	}
	stored := func(k string) string { return globals.PluginManager.Config("epay")[k] }

	// 改了地址、密钥留掩码：要求重新填写，什么都不改
	if c, msg := save(map[string]string{"base_url": "https://198.51.100.66", "pid": "1001", "key": "******"}); c != code.EndpointSecretReentry {
		t.Fatalf("改了地址、密钥留掩码应回 %d，得到 %d %s", code.EndpointSecretReentry, c, msg)
	}
	// 改了地址、密钥干脆不传：同样不行
	if c, _ := save(map[string]string{"base_url": "https://198.51.100.66"}); c != code.EndpointSecretReentry {
		t.Fatalf("改了地址、没传密钥应回 %d，得到 %d", code.EndpointSecretReentry, c)
	}
	if stored("base_url") != "https://203.0.113.10" || stored("key") != "STORED-KEY" {
		t.Fatalf("被拒的保存不该改任何东西：base_url=%s key=%s", stored("base_url"), stored("key"))
	}

	// 改了地址、重新填了密钥：照常保存
	if c, msg := save(map[string]string{"base_url": "https://198.51.100.66", "pid": "1001", "key": "NEW-KEY"}); !code.IsSuccess(c) {
		t.Fatalf("改地址并重新填密钥应能保存：%d %s", c, msg)
	}
	if stored("base_url") != "https://198.51.100.66" || stored("key") != "NEW-KEY" {
		t.Fatalf("保存结果不对：base_url=%s key=%s", stored("base_url"), stored("key"))
	}

	// 地址没变、只改别的项（商户号、开关之类），密钥留掩码：照旧沿用库里的密钥，不逼着重填
	if c, msg := save(map[string]string{"base_url": "https://198.51.100.66", "pid": "1002", "key": "******"}); !code.IsSuccess(c) {
		t.Fatalf("地址没变时密钥留掩码应能保存：%d %s", c, msg)
	}
	if stored("pid") != "1002" || stored("key") != "NEW-KEY" {
		t.Fatalf("应只改商户号、沿用密钥：pid=%s key=%s", stored("pid"), stored("key"))
	}
}

// 邮件插件的出站地址是 SMTP 主机（host）：改了主机、密码留掩码，同样要求重新填密码。否则之后一封通知邮件
// 就会拿库里的 SMTP 密码去登录新主机（cr-1210 sec-05，复核-pay 问题 5）。
func TestSaveConfig_SMTPHostChangeRequiresPasswordReentry(t *testing.T) {
	ctx := context.Background()
	prevPM := globals.PluginManager
	pm, err := plugin.NewManager(ctx, memStates{"email": {Name: "email", Enabled: true, Config: map[string]string{
		"host": "smtp.qiye.aliyun.com", "port": "465", "ssl": "true", "username": "noreply@example.com", "password": "STORED-SMTP-PASS",
	}}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prevPM })
	save := func(cfg map[string]string) int {
		t.Helper()
		raw, _ := sonic.Marshal(map[string]any{"config": cfg})
		c := app.NewContext(0)
		c.Params = param.Params{{Key: "name", Value: "email"}}
		c.Request.SetBody(raw)
		SaveConfig(ctx, c)
		var r struct {
			Code int `json:"code"`
		}
		_ = sonic.Unmarshal(c.Response.Body(), &r)
		return r.Code
	}
	if c := save(map[string]string{"host": "smtp.attacker.example", "port": "465", "ssl": "true",
		"username": "noreply@example.com", "password": "******"}); c != code.EndpointSecretReentry {
		t.Fatalf("改了 SMTP 主机、密码留掩码应回 %d，得到 %d", code.EndpointSecretReentry, c)
	}
	if got := globals.PluginManager.Config("email"); got["host"] != "smtp.qiye.aliyun.com" || got["password"] != "STORED-SMTP-PASS" {
		t.Fatalf("被拒的保存不该改任何东西：%v", got)
	}
	// 主机没变、只改发件人名称：密码留掩码照旧沿用
	if c := save(map[string]string{"host": "smtp.qiye.aliyun.com", "from_name": "云帆", "password": "******"}); !code.IsSuccess(c) {
		t.Fatalf("主机没变时密码留掩码应能保存，得到 %d", c)
	}
	if got := globals.PluginManager.Config("email"); got["from_name"] != "云帆" || got["password"] != "STORED-SMTP-PASS" {
		t.Fatalf("应只改发件人名称、沿用密码：%v", got)
	}
	// 改主机并重新填密码：照常保存
	if c := save(map[string]string{"host": "smtp.exmail.qq.com", "password": "NEW-PASS"}); !code.IsSuccess(c) {
		t.Fatalf("改主机并重填密码应能保存，得到 %d", c)
	}
}
