// 2.5.0.0 新增的官网内容块（都存在 site_blocks，scope=home，不加新表）。
//
// 每一块两件事：
//   - 保存时规整与校验（normalizeStorefrontBlock，由 AdminSaveBlock 调用）：去空白、
//     丢掉空行、限条数、链接只收站内路径和 http(s)、颜色只收 #rrggbb……
//     存进库的就是规整后的结构，官网渲染时不用再防一遍脏数据。
//   - 渲染时读出来转成视图模型（sfXxx）。
//
// 块不存在 = 没配 = 官网上对应栏目整块不显示。这里不提供任何出厂内容。

package sitecms

import (
	"context"
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"

	"Printf/backend_template/internal/storefront"

	"github.com/bytedance/sonic"
)

const (
	blockNotice        = "notice"
	blockFeatures      = "features"
	blockNodes         = "nodes"
	blockTestimonials  = "testimonials"
	blockCerts         = "certs"
	blockOSImages      = "os_images"
	blockGuarantees    = "guarantees"
	blockFooterCols    = "footer_columns"
	blockFriendLinks   = "friend_links"
	blockHelpCards     = "help_cards"
	blockFAQs          = "faqs"
	blockQRCodes       = "qrcodes"
	blockAboutValues   = "about_values"
	blockAboutTimeline = "about_timeline"
	// blockHomeCopy 官网几处固定文字（2.6.0.0）：单个对象，见 homeCopyBlock
	blockHomeCopy = "home_copy"
)

type (
	noticeBlock struct {
		Text     string `json:"text"`
		LinkText string `json:"link_text"`
		Link     string `json:"link"`
	}
	featureItem struct {
		Icon  string   `json:"icon"`
		Title string   `json:"title"`
		Desc  string   `json:"desc"`
		Tags  []string `json:"tags"`
	}
	nodeItem struct {
		Name string `json:"name"`
		Abbr string `json:"abbr"`
		Line string `json:"line"`
		// X/Y 在世界地图上的位置，百分比 0–100（左上角为原点）
		X         float64 `json:"x"`
		Y         float64 `json:"y"`
		Hub       bool    `json:"hub"`
		LabelLeft bool    `json:"label_left"`
		// PingURL 测速地址：访客浏览器向它发请求量延迟，必须是 http(s) 完整地址
		PingURL string `json:"ping_url"`
	}
	testimonialItem struct {
		Who     string `json:"who"`
		Role    string `json:"role"`
		Quote   string `json:"quote"`
		Product string `json:"product"`
	}
	certItem struct {
		Short string `json:"short"`
		Name  string `json:"name"`
		Desc  string `json:"desc"`
		Image string `json:"image"`
	}
	osImageItem struct {
		Name     string `json:"name"`
		Versions string `json:"versions"`
		Color    string `json:"color"`
		// Icon 自己上传的图标（可空）。不传时按名称用内置图标，认不出的显示首字色块
		Icon string `json:"icon"`
	}
	guaranteeItem struct {
		Icon  string `json:"icon"`
		Title string `json:"title"`
		Desc  string `json:"desc"`
	}
	linkItem struct {
		Title string `json:"title"`
		URL   string `json:"url"`
	}
	footerColumn struct {
		Title string     `json:"title"`
		Links []linkItem `json:"links"`
	}
	helpCardItem struct {
		Icon     string `json:"icon"`
		Title    string `json:"title"`
		Desc     string `json:"desc"`
		Link     string `json:"link"`
		LinkText string `json:"link_text"`
	}
	faqItem struct {
		Q string `json:"q"`
		A string `json:"a"`
	}
	qrItem struct {
		Title string `json:"title"`
		Image string `json:"image"`
	}
	aboutValueItem struct {
		Title string `json:"title"`
		Desc  string `json:"desc"`
	}
	milestoneItem struct {
		Year  string `json:"year"`
		Title string `json:"title"`
		Desc  string `json:"desc"`
	}
	// homeCopyBlock 官网上原来写死的几处文字（首页「热门产品」副标题、控制台能力区、上云步骤区，
	// 产品列表页头，关于我们留言框占位）。全部可选，**留空 = 出厂文字**，两个 hidden 打开才隐藏。
	// 字段是平铺的，后台「首页装修」的单对象栏目编辑器直接能画（和 notice 一样）。
	homeCopyBlock struct {
		ProductsSub   string `json:"products_sub"`
		ProductsHero  string `json:"products_hero"`
		ConsoleHidden bool   `json:"console_hidden"`
		ConsoleTitle  string `json:"console_title"`
		ConsoleDesc   string `json:"console_desc"`
		// ConsolePoints 一行一条
		ConsolePoints   string `json:"console_points"`
		StepsHidden     bool   `json:"steps_hidden"`
		StepsTitle      string `json:"steps_title"`
		StepsDesc       string `json:"steps_desc"`
		Step1Title      string `json:"step1_title"`
		Step1Desc       string `json:"step1_desc"`
		Step2Title      string `json:"step2_title"`
		Step2Desc       string `json:"step2_desc"`
		Step3Title      string `json:"step3_title"`
		Step3Desc       string `json:"step3_desc"`
		Step4Title      string `json:"step4_title"`
		Step4Desc       string `json:"step4_desc"`
		LeadPlaceholder string `json:"lead_placeholder"`
	}
)

const (
	homeCopyPointsMax   = 8
	homeCopyPointMaxLen = 20
)

// splitPoints 多行文本 → 去空行的要点列表（每行截到 n 字）。
func splitPoints(s string, n int) []string {
	out := []string{}
	for _, l := range strings.Split(strings.ReplaceAll(s, "\r\n", "\n"), "\n") {
		if l = clip(l, n); l != "" {
			out = append(out, l)
		}
	}
	return out
}

// normalizeHomeCopy 规整 home_copy：去首尾空白、按字数截断，要点去空行、最多 8 行。
func normalizeHomeCopy(b homeCopyBlock) (homeCopyBlock, error) {
	b.ProductsSub, b.ProductsHero = clip(b.ProductsSub, 60), clip(b.ProductsHero, 60)
	b.ConsoleTitle, b.ConsoleDesc = clip(b.ConsoleTitle, 30), clip(b.ConsoleDesc, 60)
	pts := splitPoints(b.ConsolePoints, homeCopyPointMaxLen)
	if len(pts) > homeCopyPointsMax {
		return b, fmt.Errorf("控制台能力要点最多 %d 行", homeCopyPointsMax)
	}
	b.ConsolePoints = strings.Join(pts, "\n")
	b.StepsTitle, b.StepsDesc = clip(b.StepsTitle, 20), clip(b.StepsDesc, 60)
	for _, f := range []*string{&b.Step1Title, &b.Step2Title, &b.Step3Title, &b.Step4Title} {
		*f = clip(*f, 10)
	}
	for _, f := range []*string{&b.Step1Desc, &b.Step2Desc, &b.Step3Desc, &b.Step4Desc} {
		*f = clip(*f, 30)
	}
	b.LeadPlaceholder = clip(b.LeadPlaceholder, 60)
	return b, nil
}

// sfCopy 内容块 → 视图模型。留空的字段在视图模型里也是空，由 storefront.Copy 的方法补出厂文字。
func sfCopy(b homeCopyBlock) storefront.Copy {
	c := storefront.Copy{
		ProductsSub: b.ProductsSub, ProductsHero: b.ProductsHero,
		ConsoleHidden: b.ConsoleHidden, ConsoleTitle: b.ConsoleTitle, ConsoleDesc: b.ConsoleDesc,
		StepsHidden: b.StepsHidden, StepsTitle: b.StepsTitle, StepsDesc: b.StepsDesc,
		Steps: [4]storefront.Point{
			{Title: b.Step1Title, Desc: b.Step1Desc}, {Title: b.Step2Title, Desc: b.Step2Desc},
			{Title: b.Step3Title, Desc: b.Step3Desc}, {Title: b.Step4Title, Desc: b.Step4Desc},
		},
		LeadPlaceholder: b.LeadPlaceholder,
	}
	if pts := splitPoints(b.ConsolePoints, homeCopyPointMaxLen); len(pts) > 0 {
		if len(pts) > homeCopyPointsMax {
			pts = pts[:homeCopyPointsMax]
		}
		c.ConsolePoints = pts
	}
	return c
}

var (
	reHexColor = regexp.MustCompile(`^#[0-9a-fA-F]{6}$`)
	// 内置图标名：icons-product-1 这类。上传的图片地址走 safeAsset 另判
	reBuiltinIcon = regexp.MustCompile(`^[a-z][a-z0-9-]{1,40}$`)
)

// clip 去首尾空白并按字数截断（按字符不按字节，中文不会被截出半个字）。
func clip(s string, n int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) > n {
		return string([]rune(s)[:n])
	}
	return s
}

// checkLink 链接只收站内路径、锚点和 http(s)/mailto/tel；别的（javascript: 等）报错让后台改。
func checkLink(u, field string) (string, error) {
	u = strings.TrimSpace(u)
	if u == "" {
		return "", nil
	}
	if len(u) > 500 {
		return "", fmt.Errorf("%s太长了", field)
	}
	if storefront.SafeURL(u) == "#" && u != "#" {
		return "", fmt.Errorf("%s只能填站内路径（以 / 开头）或 http(s) 地址", field)
	}
	return u, nil
}

// safeAsset 图标 / 图片：内置图名，或上传得到的站内路径、http(s) 地址。
func safeAsset(v, field string) (string, error) {
	v = strings.TrimSpace(v)
	switch {
	case v == "":
		return "", nil
	case reBuiltinIcon.MatchString(v):
		return v, nil
	case len(v) > 500:
		return "", fmt.Errorf("%s太长了", field)
	case strings.HasPrefix(v, "/") && !strings.HasPrefix(v, "//"),
		strings.HasPrefix(v, "https://"), strings.HasPrefix(v, "http://"):
		return v, nil
	}
	return "", fmt.Errorf("%s请上传图片或填图片地址", field)
}

// recode 把后台传来的任意结构转成具体类型（顺带丢掉不认识的字段）。
func recode(in any, out any) error {
	raw, err := sonic.Marshal(in)
	if err != nil {
		return fmt.Errorf("内容格式不对")
	}
	if err := sonic.Unmarshal(raw, out); err != nil {
		return fmt.Errorf("内容格式不对")
	}
	return nil
}

// normalizeStorefrontBlock 规整 2.5.0.0 新增内容块。handled=false 表示这个键不归这里管。
func normalizeStorefrontBlock(key string, payload any) (out any, handled bool, err error) {
	switch key {
	case blockHomeCopy:
		var b homeCopyBlock
		if err = recode(payload, &b); err != nil {
			return nil, true, err
		}
		if b, err = normalizeHomeCopy(b); err != nil {
			return nil, true, err
		}
		return b, true, nil

	case blockNotice:
		var b noticeBlock
		if err = recode(payload, &b); err != nil {
			return nil, true, err
		}
		b.Text, b.LinkText = clip(b.Text, 80), clip(b.LinkText, 12)
		if b.Link, err = checkLink(b.Link, "公告链接"); err != nil {
			return nil, true, err
		}
		return b, true, nil

	case blockFeatures:
		var in []featureItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []featureItem{}
		for _, f := range in {
			f.Title, f.Desc = clip(f.Title, 20), clip(f.Desc, 120)
			if f.Title == "" {
				continue
			}
			if f.Icon, err = safeAsset(f.Icon, "图标"); err != nil {
				return nil, true, err
			}
			tags := []string{}
			for _, t := range f.Tags {
				if t = clip(t, 10); t != "" && len(tags) < 3 {
					tags = append(tags, t)
				}
			}
			f.Tags = tags
			res = append(res, f)
		}
		if len(res) > 6 {
			return nil, true, fmt.Errorf("特性卡最多 6 张")
		}
		return res, true, nil

	case blockNodes:
		var in []nodeItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []nodeItem{}
		hubs := 0
		for _, n := range in {
			n.Name, n.Abbr, n.Line = clip(n.Name, 20), strings.ToUpper(clip(n.Abbr, 3)), clip(n.Line, 20)
			if n.Name == "" {
				continue
			}
			if n.X < 0 || n.X > 100 || n.Y < 0 || n.Y > 100 {
				return nil, true, fmt.Errorf("机房「%s」的地图位置要在 0–100 之间", n.Name)
			}
			n.PingURL = strings.TrimSpace(n.PingURL)
			if n.PingURL != "" && !strings.HasPrefix(n.PingURL, "https://") && !strings.HasPrefix(n.PingURL, "http://") {
				return nil, true, fmt.Errorf("机房「%s」的测速地址要以 http:// 或 https:// 开头", n.Name)
			}
			if len(n.PingURL) > 300 {
				return nil, true, fmt.Errorf("机房「%s」的测速地址太长了", n.Name)
			}
			if n.Hub {
				hubs++
			}
			res = append(res, n)
		}
		if len(res) > 12 {
			return nil, true, fmt.Errorf("机房最多 12 个")
		}
		if hubs > 1 {
			return nil, true, fmt.Errorf("核心机房只能设一个")
		}
		return res, true, nil

	case blockTestimonials:
		var in []testimonialItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []testimonialItem{}
		for _, t := range in {
			t.Who, t.Role, t.Quote, t.Product = clip(t.Who, 20), clip(t.Role, 20), clip(t.Quote, 200), clip(t.Product, 12)
			if t.Who == "" || t.Quote == "" {
				continue
			}
			res = append(res, t)
		}
		if len(res) > 6 {
			return nil, true, fmt.Errorf("客户评价最多 6 条")
		}
		return res, true, nil

	case blockCerts:
		var in []certItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []certItem{}
		for _, ct := range in {
			ct.Short, ct.Name, ct.Desc = clip(ct.Short, 8), clip(ct.Name, 30), clip(ct.Desc, 30)
			if ct.Name == "" {
				continue
			}
			if ct.Image, err = safeAsset(ct.Image, "证书图片"); err != nil {
				return nil, true, err
			}
			res = append(res, ct)
		}
		if len(res) > 8 {
			return nil, true, fmt.Errorf("资质证书最多 8 张")
		}
		return res, true, nil

	case blockOSImages:
		var in []osImageItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []osImageItem{}
		for _, o := range in {
			o.Name, o.Versions, o.Color = clip(o.Name, 20), clip(o.Versions, 20), strings.TrimSpace(o.Color)
			if o.Name == "" {
				continue
			}
			if o.Color != "" && !reHexColor.MatchString(o.Color) {
				return nil, true, fmt.Errorf("「%s」的颜色要写成 #rrggbb", o.Name)
			}
			o.Color = strings.ToLower(o.Color)
			if o.Icon, err = safeAsset(o.Icon, "图标"); err != nil {
				return nil, true, err
			}
			if reBuiltinIcon.MatchString(o.Icon) {
				o.Icon = "" // 这里只收上传的图片
			}
			res = append(res, o)
		}
		if len(res) > 16 {
			return nil, true, fmt.Errorf("系统与应用最多 16 个")
		}
		return res, true, nil

	case blockGuarantees:
		var in []guaranteeItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []guaranteeItem{}
		for _, g := range in {
			g.Title, g.Desc = clip(g.Title, 12), clip(g.Desc, 20)
			if g.Title == "" {
				continue
			}
			if g.Icon, err = safeAsset(g.Icon, "图标"); err != nil {
				return nil, true, err
			}
			res = append(res, g)
		}
		if len(res) > 4 {
			return nil, true, fmt.Errorf("服务保障最多 4 项")
		}
		return res, true, nil

	case blockFooterCols:
		var in []footerColumn
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []footerColumn{}
		for _, col := range in {
			col.Title = clip(col.Title, 12)
			links, lerr := normalizeLinks(col.Links, 8, "页脚链接")
			if lerr != nil {
				return nil, true, lerr
			}
			if col.Title == "" || len(links) == 0 {
				continue
			}
			col.Links = links
			res = append(res, col)
		}
		if len(res) > 4 {
			return nil, true, fmt.Errorf("页脚分栏最多 4 栏")
		}
		return res, true, nil

	case blockFriendLinks:
		var in []linkItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res, lerr := normalizeLinks(in, 20, "友情链接")
		return res, true, lerr

	case blockHelpCards:
		var in []helpCardItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []helpCardItem{}
		for _, h := range in {
			h.Title, h.Desc, h.LinkText = clip(h.Title, 12), clip(h.Desc, 40), clip(h.LinkText, 8)
			if h.Title == "" {
				continue
			}
			if h.Icon, err = safeAsset(h.Icon, "图标"); err != nil {
				return nil, true, err
			}
			if h.Link, err = checkLink(h.Link, "入口链接"); err != nil {
				return nil, true, err
			}
			res = append(res, h)
		}
		if len(res) > 3 {
			return nil, true, fmt.Errorf("帮助入口最多 3 个")
		}
		return res, true, nil

	case blockFAQs:
		var in []faqItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []faqItem{}
		for _, f := range in {
			f.Q, f.A = clip(f.Q, 60), clip(f.A, 400)
			if f.Q == "" || f.A == "" {
				continue
			}
			res = append(res, f)
		}
		if len(res) > 12 {
			return nil, true, fmt.Errorf("常见问题最多 12 条")
		}
		return res, true, nil

	case blockQRCodes:
		var in []qrItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []qrItem{}
		for _, q := range in {
			q.Title = clip(q.Title, 10)
			if q.Image, err = safeAsset(q.Image, "二维码图片"); err != nil {
				return nil, true, err
			}
			if q.Title == "" || q.Image == "" || reBuiltinIcon.MatchString(q.Image) {
				continue
			}
			res = append(res, q)
		}
		if len(res) > 2 {
			return nil, true, fmt.Errorf("二维码最多 2 个")
		}
		return res, true, nil

	case blockAboutValues:
		var in []aboutValueItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []aboutValueItem{}
		for _, v := range in {
			v.Title, v.Desc = clip(v.Title, 16), clip(v.Desc, 120)
			if v.Title == "" {
				continue
			}
			res = append(res, v)
		}
		if len(res) > 6 {
			return nil, true, fmt.Errorf("理念最多 6 条")
		}
		return res, true, nil

	case blockAboutTimeline:
		var in []milestoneItem
		if err = recode(payload, &in); err != nil {
			return nil, true, err
		}
		res := []milestoneItem{}
		for _, m := range in {
			m.Year, m.Title, m.Desc = clip(m.Year, 8), clip(m.Title, 16), clip(m.Desc, 60)
			if m.Year == "" || m.Title == "" {
				continue
			}
			res = append(res, m)
		}
		if len(res) > 6 {
			return nil, true, fmt.Errorf("发展历程最多 6 条")
		}
		return res, true, nil
	}
	return nil, false, nil
}

func normalizeLinks(in []linkItem, max int, what string) ([]linkItem, error) {
	res := []linkItem{}
	for _, l := range in {
		l.Title = clip(l.Title, 20)
		u, err := checkLink(l.URL, what)
		if err != nil {
			return nil, err
		}
		if l.Title == "" || u == "" {
			continue
		}
		l.URL = u
		res = append(res, l)
	}
	if len(res) > max {
		return nil, fmt.Errorf("%s最多 %d 条", what, max)
	}
	return res, nil
}

/* ---------- 读出来转成视图模型 ---------- */

// sfExtras 把新增内容块填进首页与外壳。
func sfExtras(ctx context.Context, blocks map[string]blockRaw, shell *storefront.Shell, home *storefront.Home) (allFAQs []storefront.FAQ) {
	var notice noticeBlock
	if decodeBlock(ctx, blocks, blockNotice, &notice) && notice.Text != "" {
		home.Notice = &storefront.Link{Title: notice.Text, Desc: notice.LinkText, URL: notice.Link}
	}

	var feats []featureItem
	if decodeBlock(ctx, blocks, blockFeatures, &feats) {
		for _, f := range feats {
			home.Features = append(home.Features, storefront.Feature{Icon: f.Icon, Title: f.Title, Desc: f.Desc, Tags: f.Tags})
		}
	}

	var nodes []nodeItem
	if decodeBlock(ctx, blocks, blockNodes, &nodes) {
		for _, n := range nodes {
			abbr := n.Abbr
			if abbr == "" {
				abbr = string([]rune(n.Name)[:1])
			}
			home.Nodes = append(home.Nodes, storefront.Node{Name: n.Name, Abbr: abbr, Line: n.Line, X: n.X, Y: n.Y, Hub: n.Hub, LabelLeft: n.LabelLeft, PingURL: n.PingURL})
		}
	}

	var cases []testimonialItem
	if decodeBlock(ctx, blocks, blockTestimonials, &cases) {
		for _, t := range cases {
			home.Cases = append(home.Cases, storefront.Testimonial{Who: t.Who, Role: t.Role, Quote: t.Quote, Product: t.Product})
		}
	}

	// 合作伙伴是 2.3 就有的内容块（后台「首页装修 → 合作伙伴」，默认停用）；新官网照常支持
	var partners []struct {
		Name string `json:"name"`
		Logo string `json:"logo"`
	}
	if decodeBlock(ctx, blocks, "partners", &partners) {
		for _, pt := range partners {
			name := clip(pt.Name, 30)
			logo, _ := safeAsset(pt.Logo, "")
			if reBuiltinIcon.MatchString(logo) {
				logo = ""
			}
			if (name != "" || logo != "") && len(home.Partners) < 24 {
				home.Partners = append(home.Partners, storefront.Link{Title: name, URL: logo})
			}
		}
		home.PartnersTitle = blocks["partners"].Title
	}

	var certs []certItem
	if decodeBlock(ctx, blocks, blockCerts, &certs) {
		for _, c := range certs {
			img := ""
			if c.Image != "" {
				img = storefront.Image(c.Image, "")
			}
			home.Certs = append(home.Certs, storefront.Cert{Short: c.Short, Name: c.Name, Desc: c.Desc, Image: img})
		}
	}

	var imgs []osImageItem
	if decodeBlock(ctx, blocks, blockOSImages, &imgs) {
		for _, o := range imgs {
			icon, brand := storefront.OSIcon(o.Name)
			if o.Icon != "" {
				icon = o.Icon
			}
			color := firstNonEmpty(o.Color, brand, "#4b5672")
			home.Images = append(home.Images, storefront.OSImage{Mark: strings.ToUpper(string([]rune(o.Name)[:1])), Name: o.Name, Versions: o.Versions, Color: color, Icon: icon})
		}
	}

	var gus []guaranteeItem
	if decodeBlock(ctx, blocks, blockGuarantees, &gus) {
		for _, g := range gus {
			shell.Guarantees = append(shell.Guarantees, storefront.Guarantee{Icon: g.Icon, Title: g.Title, Desc: g.Desc})
		}
	}

	// 页脚分栏：配了就完全按配的来，没配用自动生成的那份
	var cols []footerColumn
	if decodeBlock(ctx, blocks, blockFooterCols, &cols) && len(cols) > 0 {
		shell.Footer = nil
		for _, c := range cols {
			fc := storefront.FooterColumn{Title: c.Title}
			for _, l := range c.Links {
				fc.Links = append(fc.Links, storefront.Link{Title: l.Title, URL: l.URL})
			}
			shell.Footer = append(shell.Footer, fc)
		}
	}

	var friends []linkItem
	if decodeBlock(ctx, blocks, blockFriendLinks, &friends) {
		for _, l := range friends {
			shell.Links = append(shell.Links, storefront.Link{Title: l.Title, URL: l.URL})
		}
	}

	var cards []helpCardItem
	if decodeBlock(ctx, blocks, blockHelpCards, &cards) {
		for _, h := range cards {
			home.HelpCards = append(home.HelpCards, storefront.HelpCard{Icon: h.Icon, Title: h.Title, Desc: h.Desc, Link: h.Link, LinkText: h.LinkText})
		}
	}

	var faqs []faqItem
	if decodeBlock(ctx, blocks, blockFAQs, &faqs) {
		for i, f := range faqs {
			allFAQs = append(allFAQs, storefront.FAQ{Q: f.Q, A: f.A})
			if i < 5 { // 首页只放前 5 条，全部的在帮助中心
				home.FAQs = append(home.FAQs, storefront.FAQ{Q: f.Q, A: f.A})
			}
		}
	}

	var qrs []qrItem
	if decodeBlock(ctx, blocks, blockQRCodes, &qrs) {
		for _, q := range qrs {
			shell.QRs = append(shell.QRs, storefront.Link{Title: q.Title, URL: q.Image})
		}
	}

	// 没配 / 停用 = 零值 = 出厂样子
	var hc homeCopyBlock
	if decodeBlock(ctx, blocks, blockHomeCopy, &hc) {
		shell.Copy = sfCopy(hc)
	}
	return allFAQs
}

// sfAbout 关于我们页面：简介取站点信息里的「公司简介」，理念与发展历程是两个内容块。
func sfAbout(ctx context.Context, cfg map[string]string, blocks map[string]blockRaw) *storefront.AboutPage {
	ab := &storefront.AboutPage{}
	for _, para := range strings.Split(cfg["company.intro"], "\n") {
		if para = strings.TrimSpace(para); para != "" {
			ab.Intro = append(ab.Intro, para)
		}
	}
	var vals []aboutValueItem
	if decodeBlock(ctx, blocks, blockAboutValues, &vals) {
		for _, v := range vals {
			ab.Values = append(ab.Values, storefront.Point{Title: v.Title, Desc: v.Desc})
		}
	}
	var tl []milestoneItem
	if decodeBlock(ctx, blocks, blockAboutTimeline, &tl) {
		for _, m := range tl {
			ab.Timeline = append(ab.Timeline, storefront.Milestone{Year: m.Year, Title: m.Title, Desc: m.Desc})
		}
	}
	return ab
}
