// 官网顶栏导航（block_key = nav）的保存校验与读取。
//
// 结构定义在 internal/webassets（服务端首屏注入要用同一份），这里只管
// 「后台存进来的东西合不合规」：链接 scheme、条数上限、key 的写法。
// 别的内容块后端不校验 payload，导航例外 —— 它出现在官网每一页的顶栏上，
// 一个写坏的 key 会让下拉面板对不上号，一个 javascript: 链接就是全站 XSS。

package sitecms

import (
	"fmt"
	"strings"

	"Printf/backend_template/internal/webassets"

	"github.com/bytedance/sonic"
)

const (
	navBlockKey = "nav"

	navMaxItems    = 12
	navMaxGroups   = 6
	navMaxLinks    = 12
	navMaxKeywords = 10
	navMaxLabel    = 20  // 一级导航名、关键词
	navMaxText     = 120 // 分组/链接说明之类
)

func navTooLong(s string, max int) bool { return len([]rune(s)) > max }

// normalizeNavPayload 校验并规整导航配置：去首尾空白、补默认值、丢掉未知字段。
// 返回的是规整后的结构，调用方用它落库，而不是原样存前端发来的 JSON。
func normalizeNavPayload(raw any) (*webassets.NavConfig, error) {
	b, err := sonic.Marshal(raw)
	if err != nil {
		return nil, fmt.Errorf("导航配置格式不正确")
	}
	var n webassets.NavConfig
	if err := sonic.Unmarshal(b, &n); err != nil {
		return nil, fmt.Errorf("导航配置格式不正确")
	}
	if len(n.Items) == 0 {
		return nil, fmt.Errorf("至少保留一个导航项")
	}
	if len(n.Items) > navMaxItems {
		return nil, fmt.Errorf("导航项最多 %d 个", navMaxItems)
	}
	checkLink := func(where, v string) error {
		if !safeLink(v) {
			return fmt.Errorf("%s的链接只允许 http(s):// 、/站内路径 或 #锚点", where)
		}
		return nil
	}
	seen := map[string]bool{}
	visible := 0
	for i := range n.Items {
		it := &n.Items[i]
		it.Key = strings.TrimSpace(it.Key)
		it.Label = strings.TrimSpace(it.Label)
		it.Link = strings.TrimSpace(it.Link)
		it.Badge = strings.TrimSpace(it.Badge)
		where := fmt.Sprintf("第 %d 项「%s」", i+1, it.Label)
		if it.Label == "" {
			return nil, fmt.Errorf("第 %d 项导航名称不能为空", i+1)
		}
		if navTooLong(it.Label, navMaxLabel) || navTooLong(it.Badge, 8) {
			return nil, fmt.Errorf("%s名称或角标过长", where)
		}
		// key 会拼进 data-menu / data-mobile-pane 属性和选择器里（webassets.NavKeyRe）
		if !webassets.NavKeyRe.MatchString(it.Key) {
			return nil, fmt.Errorf("%s的标识只能用小写字母开头的字母、数字、-、_", where)
		}
		if seen[it.Key] {
			return nil, fmt.Errorf("%s的标识与其它导航项重复", where)
		}
		seen[it.Key] = true
		if it.Menu == "" {
			it.Menu = webassets.NavMenuNone
		}
		switch it.Menu {
		case webassets.NavMenuNone:
			if it.Link == "" {
				return nil, fmt.Errorf("%s没有下拉菜单，需要填写链接", where)
			}
			if err := checkLink(where, it.Link); err != nil {
				return nil, err
			}
			it.Groups = nil
		case webassets.NavMenuProducts, webassets.NavMenuActivities:
			it.Link, it.NewWindow, it.Groups = "", false, nil
		case webassets.NavMenuGroups:
			if webassets.NavReservedKey(it.Key) {
				return nil, fmt.Errorf("%s的标识「%s」是内置面板专用的，换一个", where, it.Key)
			}
			if err := normalizeNavGroups(it, where, checkLink); err != nil {
				return nil, err
			}
			it.Link, it.NewWindow = "", false
		default:
			return nil, fmt.Errorf("%s的下拉类型无效", where)
		}
		if !it.Hidden {
			visible++
		}
	}
	if visible == 0 {
		return nil, fmt.Errorf("至少显示一个导航项")
	}

	kws := make([]string, 0, len(n.SearchKeywords))
	for _, k := range n.SearchKeywords {
		if k = strings.TrimSpace(k); k == "" {
			continue
		}
		if navTooLong(k, navMaxLabel) {
			return nil, fmt.Errorf("搜索热词「%s」过长", k)
		}
		kws = append(kws, k)
	}
	if len(kws) > navMaxKeywords {
		return nil, fmt.Errorf("搜索热词最多 %d 个", navMaxKeywords)
	}
	n.SearchKeywords = kws

	for _, l := range []struct {
		name string
		v    *webassets.NavLink
	}{{"「文档」", &n.Docs}, {"「控制台」", &n.Console}} {
		l.v.Label, l.v.Link = strings.TrimSpace(l.v.Label), strings.TrimSpace(l.v.Link)
		if navTooLong(l.v.Label, navMaxLabel) {
			return nil, fmt.Errorf("%s文字过长", l.name)
		}
		if err := checkLink(l.name, l.v.Link); err != nil {
			return nil, err
		}
	}
	return &n, nil
}

func normalizeNavGroups(it *webassets.NavItem, where string, checkLink func(string, string) error) error {
	it.AllText, it.AllLink = strings.TrimSpace(it.AllText), strings.TrimSpace(it.AllLink)
	it.SummaryTitle, it.SummaryDesc = strings.TrimSpace(it.SummaryTitle), strings.TrimSpace(it.SummaryDesc)
	if err := checkLink(where+"「全部」入口", it.AllLink); err != nil {
		return err
	}
	if navTooLong(it.AllText, navMaxLabel) || navTooLong(it.SummaryTitle, navMaxLabel*2) || navTooLong(it.SummaryDesc, navMaxText) {
		return fmt.Errorf("%s的侧栏文字过长", where)
	}
	groups := it.Groups[:0]
	for gi := range it.Groups {
		g := it.Groups[gi]
		g.Title, g.Desc = strings.TrimSpace(g.Title), strings.TrimSpace(g.Desc)
		g.MoreText, g.MoreLink = strings.TrimSpace(g.MoreText), strings.TrimSpace(g.MoreLink)
		gw := fmt.Sprintf("%s的分组「%s」", where, g.Title)
		if g.Style != "icon" {
			g.Style = "list"
		}
		if err := checkLink(gw+"「查看全部」", g.MoreLink); err != nil {
			return err
		}
		links := g.Links[:0]
		for _, l := range g.Links {
			l.Title, l.Desc = strings.TrimSpace(l.Title), strings.TrimSpace(l.Desc)
			l.Link, l.Badge = strings.TrimSpace(l.Link), strings.TrimSpace(l.Badge)
			if l.Title == "" {
				continue // 空行直接丢，后台表格里随手多加的一行不该挡住保存
			}
			lw := gw + "里「" + l.Title + "」"
			if navTooLong(l.Title, navMaxLabel*2) || navTooLong(l.Desc, navMaxText) || navTooLong(l.Badge, navMaxLabel) {
				return fmt.Errorf("%s文字过长", lw)
			}
			if err := checkLink(lw, l.Link); err != nil {
				return err
			}
			links = append(links, l)
		}
		if g.Title == "" && len(links) == 0 {
			continue
		}
		if g.Title == "" {
			return fmt.Errorf("%s有链接的分组需要填写分组名", where)
		}
		if len(links) == 0 {
			return fmt.Errorf("%s至少要有一条链接", gw)
		}
		if len(links) > navMaxLinks {
			return fmt.Errorf("%s链接最多 %d 条", gw, navMaxLinks)
		}
		if navTooLong(g.Title, navMaxLabel) || navTooLong(g.Desc, navMaxText) || navTooLong(g.MoreText, navMaxLabel) {
			return fmt.Errorf("%s文字过长", gw)
		}
		g.Links = links
		groups = append(groups, g)
	}
	if len(groups) == 0 {
		return fmt.Errorf("%s选了「自定义链接分组」，至少要有一个分组", where)
	}
	if len(groups) > navMaxGroups {
		return fmt.Errorf("%s分组最多 %d 个", where, navMaxGroups)
	}
	it.Groups = groups
	return nil
}
