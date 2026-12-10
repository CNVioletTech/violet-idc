package delivery_service

// 「测试未保存的配置」不能把库里的密钥用在改过的配置上（复查 M2）。
//
// 复查人的复现：只有测试权限、没有修改权限的管理员，带上 endpoint_id、把地址换成自己的服务器、
// 密钥字段留掩码，库里存的上游密钥就被合并进这份配置，随探测请求发到新地址。
// 现在：只要有任何非密钥配置项和库里的不一样，就不合并库里的密钥——回传掩码的回 72916 要求重新填写。
// 测试 TestReviewTestConfigMergesStoredSecretWithNewAddress 是复查人的复现测试，断言改成「拿不到库里的密钥」。
// 其余用例的地址都写成 IP（出站地址校验会解析主机名，测试不能依赖外网 DNS；测试环境放行内网地址）。

import (
	"context"
	"sync"
	"testing"

	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/plugin"
)

const rvProbeName = "rvprobefake"

// rvProbe 记录探测时拿到的配置的假插件（base_url 普通项，password 密钥）。
type rvProbe struct{ cfg map[string]string }

var (
	rvProbeMu  sync.Mutex
	rvProbeCfg map[string]string
)

func (*rvProbe) Manifest() plugin.Manifest {
	return plugin.Manifest{Name: rvProbeName, Type: plugin.TypeProvisioner, Title: "rv", Version: "0",
		ConfigSchema: []plugin.ConfigField{{Key: "base_url"}, {Key: "password", Secret: true}, {Key: "tz", Default: "+08:00"}}}
}
func (*rvProbe) WithConfig(cfg map[string]string) plugin.Plugin { return &rvProbe{cfg: cfg} }
func (p *rvProbe) ProbeEndpoint(context.Context) error {
	rvProbeMu.Lock()
	rvProbeCfg = p.cfg
	rvProbeMu.Unlock()
	return nil
}
func (*rvProbe) Provision(context.Context, plugin.ProvisionRequest) (*plugin.ProvisionResult, error) {
	return nil, nil
}
func (*rvProbe) Suspend(context.Context, plugin.ResourceRef, string) error   { return nil }
func (*rvProbe) Unsuspend(context.Context, plugin.ResourceRef) error         { return nil }
func (*rvProbe) Terminate(context.Context, plugin.ResourceRef, string) error { return nil }
func (*rvProbe) ChangePlan(context.Context, plugin.ResourceRef, map[string]any) error {
	return nil
}
func (*rvProbe) QueryStatus(context.Context, plugin.ResourceRef) (*plugin.ResourceStatus, error) {
	return &plugin.ResourceStatus{}, nil
}

func init() { plugin.Register(&rvProbe{}) }

// probed 跑一次 TestConfig，返回插件探测时拿到的配置（没探测为 nil）。
func probed(t *testing.T, f *fixture, cfg map[string]string, ep int64) (map[string]string, *Fail) {
	t.Helper()
	rvProbeMu.Lock()
	rvProbeCfg = nil
	rvProbeMu.Unlock()
	_, fl := TestConfig(f.ctx, rvProbeName, cfg, ep)
	rvProbeMu.Lock()
	defer rvProbeMu.Unlock()
	return rvProbeCfg, fl
}

// 复查人的复现：地址换成别人的服务器、密钥留掩码 → 拿不到库里的密钥（回 72916，不探测）。
func TestReviewTestConfigMergesStoredSecretWithNewAddress(t *testing.T) {
	f := setup(t)
	ep := f.endpoint(rvProbeName, "rv-secret", map[string]string{
		"base_url": "https://upstream.example.com", "password": "TOP-SECRET-VALUE"})
	got, fl := probed(t, f, map[string]string{"base_url": "https://attacker.example.net", "password": MaskValue}, ep)
	if got["password"] == "TOP-SECRET-VALUE" {
		t.Fatalf("库里的密钥不应与新填的地址合在一起去探测: %v", got)
	}
	if fl == nil || fl.Code != code.EndpointSecretReentry {
		t.Fatalf("改了地址、密钥留掩码时应要求重新填写密钥（72916），得到 %+v", fl)
	}
}

func TestTestConfigSecretMerge(t *testing.T) {
	f := setup(t)
	ep := f.endpoint(rvProbeName, "rv-merge", map[string]string{
		"base_url": "https://127.0.0.1:8443", "password": "TOP-SECRET-VALUE"})

	// 改了地址、密钥键干脆不传：也不从库里带
	got, fl := probed(t, f, map[string]string{"base_url": "https://127.0.0.2:8443"}, ep)
	if fl != nil || got == nil || got["password"] != "" {
		t.Fatalf("改了地址且没传密钥时，不应从库里带密钥: cfg=%v fail=%+v", got, fl)
	}

	// 改了地址并重新填了密钥：用新填的
	got, fl = probed(t, f, map[string]string{"base_url": "https://127.0.0.2:8443", "password": "NEW-SECRET"}, ep)
	if fl != nil || got["password"] != "NEW-SECRET" || got["base_url"] != "https://127.0.0.2:8443" {
		t.Fatalf("重新填了密钥时应按新配置探测: cfg=%v fail=%+v", got, fl)
	}

	// 非密钥项都没改、密钥留掩码（编辑弹窗里直接点测试连接）：照旧用库里的密钥
	got, fl = probed(t, f, map[string]string{"base_url": "https://127.0.0.1:8443", "password": MaskValue}, ep)
	if fl != nil || got["password"] != "TOP-SECRET-VALUE" {
		t.Fatalf("配置没改时应沿用库里的密钥: cfg=%v fail=%+v", got, fl)
	}
}

// 插件后来加了带默认值的配置项（比如「上游时区」，复查第四轮 N-2）：老接入点库里没存这一项，编辑弹窗回传默认值，
// 不算改了配置，照旧用库里的密钥测试；回传的不是默认值才算改了，要重新填密钥。
func TestTestConfigNewFieldDefaultNotAChange(t *testing.T) {
	f := setup(t)
	ep := f.endpoint(rvProbeName, "rv-newfield", map[string]string{
		"base_url": "https://127.0.0.1:8443", "password": "TOP-SECRET-VALUE"}) // 没存 tz
	got, fl := probed(t, f, map[string]string{"base_url": "https://127.0.0.1:8443", "password": MaskValue, "tz": "+08:00"}, ep)
	if fl != nil || got["password"] != "TOP-SECRET-VALUE" || got["tz"] != "+08:00" {
		t.Fatalf("新配置项回传默认值不算改了配置，应沿用库里的密钥: cfg=%v fail=%+v", got, fl)
	}
	_, fl = probed(t, f, map[string]string{"base_url": "https://127.0.0.1:8443", "password": MaskValue, "tz": "+00:00"}, ep)
	if fl == nil || fl.Code != code.EndpointSecretReentry {
		t.Fatalf("新配置项改成非默认值算改了配置，应要求重新填写密钥（72916），得到 %+v", fl)
	}
}
