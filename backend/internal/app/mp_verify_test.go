package app

import (
	"context"
	"testing"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/internal/webassets"
	"Printf/backend_template/pkg/plugin"

	"github.com/cloudwego/hertz/pkg/app"
)

type mpMemStore map[string]plugin.State

func (m mpMemStore) LoadAll(context.Context) (map[string]plugin.State, error) { return m, nil }
func (m mpMemStore) Save(_ context.Context, s plugin.State) error             { m[s.Name] = s; return nil }

// 需求表 #4 微信 JSAPI：公众号配「网页授权域名」要在域名根目录放 MP_verify_xxx.txt。
// 后台微信支付插件填了文件名，访问根目录下的这个文件就回内容（文件名中间那串）；别的名字一律不认。
func TestWechatMPVerifyFile_ServedFromRoot(t *testing.T) {
	prev := globals.PluginManager
	pm, err := plugin.NewManager(context.Background(), mpMemStore{"wechat": {Name: "wechat", Enabled: true,
		Config: map[string]string{"mp_verify_file": "MP_verify_Ab12Cd34Ef56.txt"}}})
	if err != nil {
		t.Fatal(err)
	}
	globals.PluginManager = pm
	t.Cleanup(func() { globals.PluginManager = prev })
	webassets.SetRootFile(wechatMPVerifyFile)
	t.Cleanup(func() { webassets.SetRootFile(nil) })

	get := func(path string) (int, string) {
		c := app.NewContext(0)
		c.Request.SetMethod("GET")
		c.Request.SetRequestURI(path)
		webassets.Handler()(context.Background(), c)
		return c.Response.StatusCode(), string(c.Response.Body())
	}
	if code, body := get("/MP_verify_Ab12Cd34Ef56.txt"); code != 200 || body != "Ab12Cd34Ef56" {
		t.Fatalf("校验文件应能访问：%d %q", code, body)
	}
	for _, p := range []string{"/MP_verify_Other.txt", "/console/MP_verify_Ab12Cd34Ef56.txt", "/MP_verify_../etc.txt", "/robots.txt"} {
		if _, body := get(p); body == "Ab12Cd34Ef56" {
			t.Fatalf("%s 不该回校验内容", p)
		}
	}
	// 后台清空文件名后就不再提供
	if err := pm.SetConfig(context.Background(), "wechat", map[string]string{}); err != nil {
		t.Fatal(err)
	}
	if _, body := get("/MP_verify_Ab12Cd34Ef56.txt"); body == "Ab12Cd34Ef56" {
		t.Fatal("清空配置后不该再回校验内容")
	}
}
