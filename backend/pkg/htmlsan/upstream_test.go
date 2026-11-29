package htmlsan

import (
	"strings"
	"testing"
)

// 客户反馈的原样数据（魔方 V10 商品描述，接口返回的是 htmlspecialchars 过的整页 HTML）
const v10EscapedDesc = `&lt;!DOCTYPE html&gt;
&lt;html&gt;
&lt;head&gt;
&lt;/head&gt;
&lt;body&gt;
&lt;strong&gt;&lt;img style=&quot;width: 14px; height: 14px; vertical-align: -2px; margin-right: 4px;&quot; src=&quot;/web/xiaoyue/assets/img/product/icons2.svg&quot; alt=&quot;计算资源&quot; /&gt;计算资源:&lt;/strong&gt; &lt;br /&gt;&amp;bull; CPU型号：&lt;strong&gt;Intel Xeon CascadeLake Platinum/AMD EPYC&lt;/strong&gt;
&lt;/body&gt;
&lt;/html&gt;`

func TestNormalizeUpstreamHTML_V10Escaped(t *testing.T) {
	got := NormalizeUpstreamHTML(v10EscapedDesc, "https://idc.example.com/")
	for _, bad := range []string{"&lt;", "<!DOCTYPE", "<html", "<head", "<body", "</body>", "</html>"} {
		if strings.Contains(got, bad) {
			t.Errorf("不该再有 %q：%s", bad, got)
		}
	}
	for _, want := range []string{
		`<strong><img style="width: 14px;`,
		`src="https://idc.example.com/web/xiaoyue/assets/img/product/icons2.svg"`,
		`&bull; CPU型号：<strong>Intel Xeon`, // 只解一层：&amp;bull; → &bull;
	} {
		if !strings.Contains(got, want) {
			t.Errorf("缺少 %q：%s", want, got)
		}
	}
}

func TestNormalizeUpstreamHTML_LeavesNormalContent(t *testing.T) {
	for in, want := range map[string]string{
		"":                "",
		"纯文本描述":           "纯文本描述",
		"CPU：2核<br>内存：2G": "CPU：2核<br>内存：2G",
		"写的就是 a &lt; b":   "写的就是 a < b", // 没有真正的 <、有 &lt;：按转义处理（运营手写 &lt; 的极少见）
		"<p>已经是 HTML，&lt;b&gt; 是字面量</p>":  "<p>已经是 HTML，&lt;b&gt; 是字面量</p>",
		`<img src="//cdn.x.com/a.png">`:   `<img src="//cdn.x.com/a.png">`, // 协议相对：不动
		`<a href="https://a.com/x">x</a>`: `<a href="https://a.com/x">x</a>`,
	} {
		if got := NormalizeUpstreamHTML(in, "https://up.example.com"); got != want {
			t.Errorf("NormalizeUpstreamHTML(%q) = %q, want %q", in, got, want)
		}
	}
	// 没给上游地址：相对地址原样留着
	if got := NormalizeUpstreamHTML(`<img src="/a.png">`, ""); got != `<img src="/a.png">` {
		t.Errorf("base 为空时不该改地址：%q", got)
	}
}
