package domain_service

import "testing"

func TestNormalizeName(t *testing.T) {
	cases := []struct{ in, ascii, uni string }{
		{"Example.COM", "example.com", "example.com"},
		{"https://www.example.com/path?x=1", "www.example.com", "www.example.com"},
		{" example.com. ", "example.com", "example.com"},
		{"例子.中国", "xn--fsqu00a.xn--fiqs8s", "例子.中国"},
		{"example。com", "example.com", "example.com"},
	}
	for _, c := range cases {
		a, u, err := NormalizeName(c.in)
		if err != nil || a != c.ascii || u != c.uni {
			t.Errorf("NormalizeName(%q) = %q %q %v, want %q %q", c.in, a, u, err, c.ascii, c.uni)
		}
	}
	for _, bad := range []string{"", "example", "-bad.com", "bad-.com", "ex ample.com", "a..com", "ab--cd.com"} {
		if _, _, err := NormalizeName(bad); err == nil {
			t.Errorf("NormalizeName(%q) 应报错", bad)
		}
	}
}

func TestSplitName_LongestSuffix(t *testing.T) {
	set := map[string]bool{".cn": true, ".com.cn": true, ".com": true}
	if l, s, ok := splitName("example.com.cn", set); !ok || l != "example" || s != ".com.cn" {
		t.Fatalf("应取最长后缀: %q %q %v", l, s, ok)
	}
	if _, s, ok := splitName("www.example.com", set); ok || s != ".com" {
		t.Fatalf("多段主体不可注册: %q %v", s, ok)
	}
	if _, _, ok := splitName("example.net", set); ok {
		t.Fatal("不支持的后缀应失败")
	}
}

func TestNormalizeNameServers(t *testing.T) {
	ns, ok := normalizeNameServers([]string{"NS1.Example.com.", "ns2.example.com", "ns1.example.com", ""})
	if !ok || len(ns) != 2 || ns[0] != "ns1.example.com" {
		t.Fatalf("got %v %v", ns, ok)
	}
	if _, ok := normalizeNameServers([]string{"ns1.example.com"}); ok {
		t.Fatal("少于 2 个应失败")
	}
	if _, ok := normalizeNameServers([]string{"ns1.example.com", "bad host"}); ok {
		t.Fatal("非法主机名应失败")
	}
}

func TestBuildNames(t *testing.T) {
	names, e := buildNames(&CheckReq{Keyword: "example", Suffixes: []string{".com", "net", ".COM"}})
	if e != nil || len(names) != 2 {
		t.Fatalf("关键词 × 后缀应去重展开: %v %v", names, e)
	}
	names, e = buildNames(&CheckReq{Names: []string{"a.com\nb.com, c.com", "a.com"}})
	if e != nil || len(names) != 3 {
		t.Fatalf("批量框应按行/逗号拆开并去重: %v %v", names, e)
	}
	if _, e := buildNames(&CheckReq{Keyword: "example"}); e == nil {
		t.Fatal("只给关键词不给后缀应报错")
	}
	many := make([]string, 0, 60)
	for i := 0; i < 60; i++ {
		many = append(many, "n"+itoa(i)+".com")
	}
	if _, e := buildNames(&CheckReq{Names: many}); e == nil {
		t.Fatal("超过 50 个应报错")
	}
}

func TestMaskID(t *testing.T) {
	if got := maskID("110101199001011234"); got != "110***********1234" {
		t.Fatalf("got %s", got)
	}
	if got := maskID("A1234"); got != "A****" {
		t.Fatalf("short: %s", got)
	}
}
