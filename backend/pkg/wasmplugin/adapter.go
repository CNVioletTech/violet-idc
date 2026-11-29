// Package wasmplugin 把一个 WASM 模块接成主程序插件：复用 pkg/extplugin 的四类适配器，
// 只是把"发 HTTP 给插件服务"换成"调 wasm 导出函数"。动词、信封、返回形状与 HTTP 插件完全一致。
package wasmplugin

import (
	"context"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/pkg/extplugin"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/wasmhost"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// Transport wasm 传输：每次调用起一个实例。
type Transport struct {
	Mod *wasmhost.Module
	// EnvFn 每次调用取宿主环境（允许的域名、kv、超时）；nil 用清单里的 host_allow 与默认值。
	EnvFn func() *wasmhost.Env
	mf    *extplugin.Manifest
}

// CallInto 实现 extplugin.Transport。path 形如 "/payment/create"，wasm 侧动词名不带前导斜杠。
func (t *Transport) CallInto(ctx context.Context, path string, body any, out any) error {
	env := t.env()
	name := strings.TrimPrefix(path, "/")
	if t.mf != nil {
		if n, ok := t.mf.Timeouts[name]; ok && n > 0 && n <= 180 {
			env.Timeout = time.Duration(n) * time.Second
		}
	}
	return t.Mod.CallInto(ctx, env, name, body, out)
}

func (t *Transport) env() *wasmhost.Env {
	var e *wasmhost.Env
	if t.EnvFn != nil {
		e = t.EnvFn()
	}
	if e == nil {
		e = &wasmhost.Env{}
	}
	cp := *e
	if t.mf != nil {
		if cp.Plugin == "" {
			cp.Plugin = t.mf.Name
		}
		if cp.AllowHosts == nil {
			cp.AllowHosts = t.mf.HostAllow
		}
		if cp.Log == nil {
			name := t.mf.Name
			cp.Log = func(level, msg string) { hlog.Infof("[WASM %s] %s: %s", name, level, msg) }
		}
	}
	return &cp
}

// ReadManifest 调 manifest 动词读清单并校验。
func ReadManifest(ctx context.Context, mod *wasmhost.Module) (*extplugin.Manifest, error) {
	r, err := mod.Call(ctx, &wasmhost.Env{Timeout: 10 * time.Second}, "manifest", nil)
	if err != nil {
		return nil, err
	}
	if !r.OK {
		return nil, fmt.Errorf("读取清单失败: %s", r.Message)
	}
	var mf extplugin.Manifest
	if err := sonic.Unmarshal(r.Data, &mf); err != nil {
		return nil, fmt.Errorf("清单形状不对: %v", err)
	}
	if err := mf.Validate(); err != nil {
		return nil, err
	}
	return &mf, nil
}

// New 用已编译模块 + 清单构造插件。
func New(mod *wasmhost.Module, mf *extplugin.Manifest, cfg extplugin.ConfigFunc, envFn func() *wasmhost.Env) (plugin.Plugin, error) {
	tr := &Transport{Mod: mod, EnvFn: envFn, mf: mf}
	return extplugin.NewWithTransport(mf, tr, cfg)
}
