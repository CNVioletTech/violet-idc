package service_instance_service

import (
	"context"
	"testing"

	"Printf/backend_template/biz/service/specrules"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"google.golang.org/protobuf/types/known/structpb"
)

// cipherReady 初始化运行环境并确认加密器可用。
// 加密器没配时（未设 APP_SECURITY_REAL_KYC_*）加解密往返用例没有意义
// —— protectAccessInfo 会走"不落库"分支 —— 跳过而不是失败。
func cipherReady(t *testing.T) bool {
	t.Helper()
	if globals.RealKycCipher != nil {
		return true
	}
	if err := globals.Init(); err != nil {
		t.Skipf("运行环境未就绪，跳过: %v", err)
	}
	return globals.RealKycCipher != nil
}

// 凭据字段判定从"精确名单"改成"子串匹配"：名单的失败方式是单向的——
// 漏一个键名就是一条明文凭据落库，而误判只是多绕一次加解密。
func TestIsPasswordKey(t *testing.T) {
	yes := []string{
		"password", "passwd", "pwd", "ci_password", "root_password",
		"initial-password", "vncPassword", "api_secret", "client_secret",
		"access_token", "refresh_token", "api_key", "AccessKey", "ssh_key",
	}
	for _, k := range yes {
		if !isPasswordKey(k) {
			t.Errorf("%q 应被当作凭据字段", k)
		}
	}
	no := []string{"ip", "port", "node", "vmid", "panel_url", "username", "region", "os"}
	for _, k := range no {
		if isPasswordKey(k) {
			t.Errorf("%q 不该被当作凭据字段", k)
		}
	}
}

// 渠道插件回的接入信息不都是平的（mofang 把面板信息塞进 access.panel），
// 只扫顶层等于这类渠道的密码全部明文落库。
func TestProtectAccessInfoRecursesAndRoundTrips(t *testing.T) {
	if !cipherReady(t) {
		t.Skip("KYC 加密器未配置，跳过加解密往返用例")
	}
	ctx := context.Background()
	in := map[string]any{
		"ip":       "1.2.3.4",
		"port":     22.0,
		"password": "top-secret",
		"panel": map[string]any{
			"url":      "https://panel.example.com",
			"user":     "admin",
			"password": "panel-secret",
		},
	}
	out := protectAccessInfo(ctx, in)

	// 原 map 不能被改坏：调用方还要把明文 access 一次性回给用户
	if in["password"] != "top-secret" {
		t.Fatalf("protectAccessInfo 就地改坏了入参")
	}
	if _, ok := out["password"]; ok {
		t.Errorf("顶层明文密码没被移除: %v", out)
	}
	if _, ok := out["password_enc"]; !ok {
		t.Errorf("顶层密码没被加密: %v", out)
	}
	nested, ok := out["panel"].(map[string]any)
	if !ok {
		t.Fatalf("嵌套 map 丢了: %v", out)
	}
	if _, bad := nested["password"]; bad {
		t.Errorf("嵌套明文密码没被移除: %v", nested)
	}
	if _, good := nested["password_enc"]; !good {
		t.Errorf("嵌套密码没被加密: %v", nested)
	}
	// 非字符串值不加密，否则接入信息会缺字段
	if out["port"] != 22.0 {
		t.Errorf("非字符串字段被吃掉了: %v", out["port"])
	}

	// 解密往返
	m := map[string]any{"access": out}
	revealAccessInfo(m)
	got := m["access"].(map[string]any)
	if got["password"] != "top-secret" {
		t.Errorf("顶层密码没解回来: %v", got["password"])
	}
	if _, still := got["password_enc"]; still {
		t.Errorf("密文没被剥掉: %v", got)
	}
	gotNested := got["panel"].(map[string]any)
	if gotNested["password"] != "panel-secret" {
		t.Errorf("嵌套密码没解回来: %v", gotNested["password"])
	}
}

// 升配按「现有规格 ∪ 提交规格」计价：只传增量时，未提交的键必须沿用实例现状，
// 否则算出来的是一台缺 CPU、缺磁盘的机器的价钱。
func TestMergeInstanceSpecs(t *testing.T) {
	cur := map[string]any{"cpu": 2.0, "memory_gb": 2.0, "disk_gb": 40.0}
	submitted, err := structpb.NewStruct(map[string]any{"memory_gb": 4.0})
	if err != nil {
		t.Fatalf("构造提交规格失败: %v", err)
	}
	merged, rc := specrules.ArrangeChange(context.Background(), 0, 0, cur, submitted)
	if rc != code.Success {
		t.Fatalf("合并失败: code=%d", rc)
	}
	got := merged.Specs
	want := map[string]any{"cpu": 2.0, "memory_gb": 4.0, "disk_gb": 40.0}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("merged[%q] = %v，期望 %v（完整结果 %v）", k, got[k], v, got)
		}
	}
	if len(got) != len(want) {
		t.Errorf("合并结果多出了键: %v", got)
	}

	// 现状取不到时退化成只用提交值，不能把变配整个卡死
	merged, rc = specrules.ArrangeChange(context.Background(), 0, 0, nil, submitted)
	if rc != code.Success {
		t.Fatalf("退化路径出错: code=%d", rc)
	}
	if got := merged.Specs; len(got) != 1 || got["memory_gb"] != 4.0 {
		t.Errorf("退化路径结果异常: %v", got)
	}
}

// TestProtectAccessMapDropsTooDeepSubtree 超过深度上限的子树必须**整棵丢掉**。
//
// 原来是"太深就原样返回"，而这棵树的形状完全由渠道插件说了算：
// 把密码塞进第 9 层 map，protectAccessMap 就原样放行 —— 明文凭据直接落库。
func TestProtectAccessMapDropsTooDeepSubtree(t *testing.T) {
	if !cipherReady(t) {
		return
	}
	ctx := context.Background()

	// 造一棵 maxAccessDepth+3 层深的结构，最里面放一个明文密码
	deep := map[string]any{"password": "super-secret"}
	for i := 0; i < maxAccessDepth+3; i++ {
		deep = map[string]any{"nested": deep}
	}
	out := protectAccessInfo(ctx, map[string]any{"host": "1.2.3.4", "panel": deep})

	if out["host"] != "1.2.3.4" {
		t.Errorf("正常字段被误删: %+v", out)
	}
	if containsPlaintextSecret(out) {
		t.Errorf("超深子树里的明文密码漏出来了: %+v", out)
	}
}

// containsPlaintextSecret 递归找有没有 "super-secret" 这个明文值。
func containsPlaintextSecret(v any) bool {
	switch x := v.(type) {
	case string:
		return x == "super-secret"
	case map[string]any:
		for _, val := range x {
			if containsPlaintextSecret(val) {
				return true
			}
		}
	}
	return false
}

// TestRevealedExtraDoesNotMutateSource revealedExtra 必须深拷贝。
//
// 它只给"用户端实例详情"这一个出口用；如果解密是就地改在 entity 自己的
// map 上，同一个 entity 被列表/管理端接口复用时，那些明确不该展示密码的
// 出口就跟着把明文吐出去了。嵌套一层（access.panel）正是旧实现漏掉的地方。
func TestRevealedExtraDoesNotMutateSource(t *testing.T) {
	if !cipherReady(t) {
		return
	}
	ctx := context.Background()

	protected := protectAccessInfo(ctx, map[string]any{
		"password": "top-level-pw",
		"panel":    map[string]any{"url": "https://p", "password": "panel-pw"},
	})
	extra := map[string]any{"access": protected}

	revealed, _ := revealedExtra(extra).(map[string]any)
	if revealed == nil {
		t.Fatal("revealedExtra 没返回 map")
	}
	// 解密结果里应当能看到明文（否则这条用例什么都没验证）
	if !containsValue(revealed, "panel-pw") {
		t.Fatalf("嵌套层的密码没被解密，用例前提不成立: %+v", revealed)
	}
	// 而**源** extra 必须原封不动：不能出现任何明文
	if containsValue(extra, "panel-pw") || containsValue(extra, "top-level-pw") {
		t.Errorf("revealedExtra 改到了源数据，明文渗进 entity: %+v", extra)
	}
}

func containsValue(v any, want string) bool {
	switch x := v.(type) {
	case string:
		return x == want
	case map[string]any:
		for _, val := range x {
			if containsValue(val, want) {
				return true
			}
		}
	}
	return false
}
