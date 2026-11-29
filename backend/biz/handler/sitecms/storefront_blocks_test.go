package sitecms

import (
	"context"
	"strings"
	"testing"

	"Printf/backend_template/internal/storefront"

	"github.com/bytedance/sonic"
)

// 后台传来的 payload 是 JSON 解出来的任意结构，这里照那个形状喂。
func anyJSON(t *testing.T, s string) any {
	t.Helper()
	var v any
	if err := sonic.UnmarshalString(s, &v); err != nil {
		t.Fatalf("测试数据写错了: %v", err)
	}
	return v
}

func TestNormalizeStorefrontBlock_NotHandled(t *testing.T) {
	if _, handled, err := normalizeStorefrontBlock("hero_cards", anyJSON(t, `[]`)); handled || err != nil {
		t.Fatalf("旧内容块不归这里管: handled=%v err=%v", handled, err)
	}
}

func TestNormalizeNodes(t *testing.T) {
	out, handled, err := normalizeStorefrontBlock(blockNodes, anyJSON(t, `[
		{"name":" 香港 将军澳 ","abbr":"hk","line":"CN2 GIA","x":47.6,"y":46.5,"hub":true,"ping_url":"https://hk.example.com/ping.gif"},
		{"name":"","x":1,"y":1},
		{"name":"日本 东京","x":54.6,"y":36.5,"多余字段":1}]`))
	if !handled || err != nil {
		t.Fatalf("handled=%v err=%v", handled, err)
	}
	nodes := out.([]nodeItem)
	if len(nodes) != 2 || nodes[0].Name != "香港 将军澳" || nodes[0].Abbr != "HK" || !nodes[0].Hub {
		t.Fatalf("规整结果不对: %+v", nodes)
	}
	bad := map[string]string{
		`[{"name":"A","x":120,"y":10}]`:                                 "地图位置",
		`[{"name":"A","x":1,"y":1,"ping_url":"javascript:alert(1)"}]`:   "测速地址",
		`[{"name":"A","x":1,"y":1,"ping_url":"//evil.example.com"}]`:    "测速地址",
		`[{"name":"A","x":1,"y":1,"hub":true},{"name":"B","hub":true}]`: "核心机房只能设一个",
		`{"不是":"数组"}`: "内容格式不对",
	}
	for in, want := range bad {
		if _, _, err := normalizeStorefrontBlock(blockNodes, anyJSON(t, in)); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s 应报「%s」，得到 %v", in, want, err)
		}
	}
	many := "[" + strings.TrimSuffix(strings.Repeat(`{"name":"N","x":1,"y":1},`, 13), ",") + "]"
	if _, _, err := normalizeStorefrontBlock(blockNodes, anyJSON(t, many)); err == nil {
		t.Error("超过 12 个机房应报错")
	}
}

func TestNormalizeLinksAndAssets(t *testing.T) {
	out, _, err := normalizeStorefrontBlock(blockFooterCols, anyJSON(t, `[
		{"title":"产品","links":[{"title":"云服务器","url":"/products.html?cat=cloud"},{"title":"空地址","url":""}]},
		{"title":"空栏","links":[]}]`))
	if err != nil {
		t.Fatal(err)
	}
	cols := out.([]footerColumn)
	if len(cols) != 1 || len(cols[0].Links) != 1 || cols[0].Links[0].URL != "/products.html?cat=cloud" {
		t.Fatalf("空栏、空链接应丢掉: %+v", cols)
	}
	if _, _, err := normalizeStorefrontBlock(blockFriendLinks, anyJSON(t, `[{"title":"坏链接","url":"javascript:alert(1)"}]`)); err == nil {
		t.Error("危险链接应拒绝保存")
	}
	if _, _, err := normalizeStorefrontBlock(blockCerts, anyJSON(t, `[{"name":"证书","image":"data:image/png;base64,xx"}]`)); err == nil {
		t.Error("证书图片只收上传地址")
	}
	out, _, err = normalizeStorefrontBlock(blockFeatures, anyJSON(t, `[{"icon":"icons-feature-1","title":"分钟级开通","desc":"自动创建","tags":["a","","b","c","d"]}]`))
	if err != nil {
		t.Fatal(err)
	}
	if f := out.([]featureItem); len(f) != 1 || len(f[0].Tags) != 3 || f[0].Icon != "icons-feature-1" {
		t.Fatalf("内置图标名应放行、标签最多 3 个: %+v", f)
	}
	if _, _, err := normalizeStorefrontBlock(blockOSImages, anyJSON(t, `[{"name":"Debian","color":"red"}]`)); err == nil {
		t.Error("颜色只收 #rrggbb")
	}
	// 二维码必须是上传的图片，不能是内置图名
	out, _, err = normalizeStorefrontBlock(blockQRCodes, anyJSON(t, `[{"title":"微信客服","image":"/uploads/qr.png"},{"title":"x","image":"icons-promo-1"}]`))
	if err != nil {
		t.Fatal(err)
	}
	if q := out.([]qrItem); len(q) != 1 || q[0].Image != "/uploads/qr.png" {
		t.Fatalf("二维码规整不对: %+v", q)
	}
}

func TestNormalizeTextLimits(t *testing.T) {
	out, _, err := normalizeStorefrontBlock(blockNotice, anyJSON(t, `{"text":"`+strings.Repeat("公", 100)+`","link_text":"查看","link":"/act/"}`))
	if err != nil {
		t.Fatal(err)
	}
	if n := out.(noticeBlock); len([]rune(n.Text)) != 80 || n.Link != "/act/" {
		t.Fatalf("公告文案应截到 80 字: %d", len([]rune(n.Text)))
	}
	out, _, _ = normalizeStorefrontBlock(blockFAQs, anyJSON(t, `[{"q":"有问没答","a":""},{"q":"下单后多久能用？","a":"几分钟。"}]`))
	if f := out.([]faqItem); len(f) != 1 || f[0].Q != "下单后多久能用？" {
		t.Fatalf("没填答案的问题应丢掉: %+v", f)
	}
}

func TestSfExtras(t *testing.T) {
	blocks := map[string]blockRaw{
		blockNotice:      {Payload: `{"text":"双十二活动","link_text":"查看","link":"/act/"}`},
		blockNodes:       {Payload: `[{"name":"香港","line":"CN2","x":47.6,"y":46.5,"hub":true,"ping_url":"https://hk.example.com/p.gif"},{"name":"东京","abbr":"JP","x":54,"y":36}]`},
		blockOSImages:    {Payload: `[{"name":"debian","versions":"12"}]`},
		blockFooterCols:  {Payload: `[{"title":"自定义","links":[{"title":"关于","url":"/about.html"}]}]`},
		blockFAQs:        {Payload: `[{"q":"1","a":"a"},{"q":"2","a":"a"},{"q":"3","a":"a"},{"q":"4","a":"a"},{"q":"5","a":"a"},{"q":"6","a":"a"}]`},
		blockCerts:       {Payload: `{写坏了`},
		blockFriendLinks: {Payload: `[{"title":"示例","url":"https://example.com"}]`},
	}
	shell := storefront.Shell{Footer: []storefront.FooterColumn{{Title: "自动生成"}}}
	home := &storefront.Home{}
	sfExtras(context.Background(), blocks, &shell, home)

	if home.Notice == nil || home.Notice.Title != "双十二活动" {
		t.Errorf("公告条没读出来: %+v", home.Notice)
	}
	if len(home.Nodes) != 2 || home.Nodes[0].Abbr != "香" || home.Nodes[1].Abbr != "JP" || !home.HasHub() {
		t.Errorf("机房节点不对（没填缩写用名称首字）: %+v", home.Nodes)
	}
	if len(home.Images) != 1 || home.Images[0].Mark != "D" || home.Images[0].Color == "" {
		t.Errorf("系统与应用的字标和默认颜色不对: %+v", home.Images)
	}
	if len(shell.Footer) != 1 || shell.Footer[0].Title != "自定义" {
		t.Errorf("配了页脚分栏就该替换自动生成的: %+v", shell.Footer)
	}
	if len(home.FAQs) != 5 {
		t.Errorf("首页常见问题只放前 5 条，得到 %d", len(home.FAQs))
	}
	if home.Certs != nil {
		t.Error("写坏的内容块应当没配")
	}
	if len(shell.Links) != 1 {
		t.Errorf("友情链接没读出来: %+v", shell.Links)
	}
	if home.Features != nil || home.Cases != nil || shell.Guarantees != nil || home.HelpCards != nil || shell.QRs != nil {
		t.Error("没配的栏目必须为空")
	}
}
