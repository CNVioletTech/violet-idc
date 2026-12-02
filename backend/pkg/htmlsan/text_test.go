package htmlsan

import (
	"strings"
	"testing"
)

func TestHTMLToText(t *testing.T) {
	cases := []struct{ name, in, want string }{
		// 纯文本（没有 < 和 &）原样返回，「一句话 + 名称：值」写法和以前完全一样
		{"plain", "三网回国直连\nCPU：2 核\n内存: 2 GB", "三网回国直连\nCPU：2 核\n内存: 2 GB"},
		// 魔方老财务：每行一个 li
		{"finance li", "<li><strong>核心：</strong>2H</li><li><strong>内存：</strong>4G</li><li><strong>带宽：</strong>500M</li>",
			"核心：2H\n内存：4G\n带宽：500M"},
		// 魔方老财务：一个 ul 包住一整段，带换行缩进
		{"finance ul", "<ul>\n  <li>CPU：2核</li>\n  <li>内存：4G</li>\n</ul>", "CPU：2核\n内存：4G"},
		// 魔方迁移的 h6 / br 写法
		{"h6 br", "<h6>湖北十堰电信<br>\n    CPU：2核心E5-2699 v4<br>\n    内存：2G DDR4<br></h6>",
			"湖北十堰电信\nCPU：2核心E5-2699 v4\n内存：2G DDR4"},
		// 实体解码，&nbsp; 当空格，行内连续空白合成一个
		{"entities", "<p>R&amp;D&nbsp;&nbsp;专线</p><p>带宽：100&nbsp;M</p>", "R&D 专线\n带宽：100 M"},
		// 两列表格成「名称：值」
		{"table", "<table><tr><td>内存</td><td>4G</td></tr><tr><th>硬盘</th><td>40G</td></tr></table>", "内存：4G\n硬盘：40G"},
		// 脚本、样式、svg 连内容一起丢；事件属性随标签一起没了
		{"xss", `<p>介绍</p><script>alert(1)</script><style>p{}</style><img src=x onerror="alert(2)"><svg><text>x</text></svg><li>内存：4G</li>`,
			"介绍\n内存：4G"},
		{"broken", "<li>CPU：2核<li>内存：4G", "CPU：2核\n内存：4G"},
		{"empty", "<p>&nbsp;</p><br/>", ""},
	}
	for _, c := range cases {
		got := HTMLToText(c.in)
		if got != c.want {
			t.Errorf("%s: HTMLToText(%q)\n got  %q\n want %q", c.name, c.in, got, c.want)
		}
		if strings.ContainsAny(got, "<>") && c.name != "plain" {
			t.Errorf("%s: output still has angle brackets: %q", c.name, got)
		}
	}
}
