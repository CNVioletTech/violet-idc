package admin_entry

import (
	"regexp"
	"testing"
)

func TestGenerate(t *testing.T) {
	seen := map[string]bool{}
	for i := 0; i < 500; i++ {
		c, err := Generate()
		if err != nil {
			t.Fatal(err)
		}
		if len(c) != codeLen {
			t.Fatalf("长度 %d != %d: %q", len(c), codeLen, c)
		}
		// 不能出现易混淆字符：入口码会口头传达和手抄
		if regexp.MustCompile(`[01oOlI]`).MatchString(c) {
			t.Fatalf("含易混淆字符: %q", c)
		}
		if !validCode.MatchString(c) {
			t.Fatalf("生成的码不满足自己的校验规则: %q", c)
		}
		seen[c] = true
	}
	// 500 次不该撞：31^6 ≈ 8.9 亿
	if len(seen) < 499 {
		t.Fatalf("500 次生成只有 %d 个不同值，随机性有问题", len(seen))
	}
}

func TestValidCode(t *testing.T) {
	ok := []string{"abc123", "x7k2pq", "a1b2c3d4e5f6"}
	bad := []string{"", "abc", "ABC123", "abc-12", "有中文", "a b c 1 2 3", "../../etc"}
	for _, v := range ok {
		if !validCode.MatchString(v) {
			t.Errorf("%q 应合法", v)
		}
	}
	for _, v := range bad {
		if validCode.MatchString(v) {
			t.Errorf("%q 应非法 —— 入口码会拼进 URL 路径，放行特殊字符等于开路径注入", v)
		}
	}
}
