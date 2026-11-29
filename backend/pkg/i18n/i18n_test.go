package i18n

import (
	"context"
	"testing"
)

func TestNormalize(t *testing.T) {
	cases := map[string]string{
		"zh": "zh", "zh-CN": "zh", "zh_TW": "zh", "ZH-Hans-CN": "zh",
		"en": "en", "en-US": "en", "EN": "en",
		"fr": "", "": "", "  ": "", "zhh": "",
	}
	for in, want := range cases {
		if got := Normalize(in); got != want {
			t.Errorf("Normalize(%q) = %q, want %q", in, got, want)
		}
	}
}

// 此前只认 ?lang=，Accept-Language 完全没读——
// 前端把语言切成英文，后端照样回中文错误消息。
func TestFromAcceptLanguage(t *testing.T) {
	cases := map[string]string{
		"en-US,en;q=0.9,zh-CN;q=0.8": "en",
		"zh-CN,zh;q=0.9,en;q=0.8":    "zh",
		"fr-FR,fr;q=0.9,en-US;q=0.8": "en", // 跳过不支持的，取第一个命中的
		"fr-FR,de;q=0.9":             "",   // 全不支持
		"":                           "",
		"en":                         "en",
	}
	for in, want := range cases {
		if got := FromAcceptLanguage(in); got != want {
			t.Errorf("FromAcceptLanguage(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestT_FallbackChain(t *testing.T) {
	// 不设目录：文案是内嵌的，从任何工作目录跑都该命中。
	// 正常命中
	if got := T("en", "notice.low_balance.subject", nil); got != "Low balance alert" {
		t.Errorf("英文文案未命中: %q", got)
	}
	// 不支持的语言回落默认（中文）
	zh := T("zh", "notice.low_balance.subject", nil)
	if got := T("fr", "notice.low_balance.subject", nil); got != zh {
		t.Errorf("不支持的语言应回落默认语言，got %q want %q", got, zh)
	}
	// 缺 key 时露出 key 本身，而不是返回空串给用户看
	if got := T("en", "no.such.key.at.all", nil); got != "no.such.key.at.all" {
		t.Errorf("缺失 key 应回显 key，got %q", got)
	}
}

func TestT_Vars(t *testing.T) {
	got := T("en", "notice.invoice_overdue.subject", map[string]string{"invoice_no": "INV-2026-001"})
	if got != "Invoice overdue: INV-2026-001" {
		t.Fatalf("变量替换失败: %q", got)
	}
}

func TestContext(t *testing.T) {
	ctx := WithLang(context.Background(), "en-US")
	if got := FromContext(ctx); got != "en" {
		t.Fatalf("FromContext = %q, want en", got)
	}
	// 不支持的语言不写入，让下游走自己的默认逻辑
	if got := FromContext(WithLang(context.Background(), "fr")); got != "" {
		t.Fatalf("不支持的语言不该写入 context，got %q", got)
	}
	if got := FromContext(context.Background()); got != "" {
		t.Fatalf("空 context 应返回空串，got %q", got)
	}
}
