package webassets

import (
	"regexp"
	"strings"

	"github.com/bytedance/sonic"
)

// 官网顶栏导航的配置结构（后台「首页装修 → 顶部导航」，site_blocks: scope=home, block_key=nav）。
//
// 这里只有数据结构和解析：保存时的校验在 biz/handler/sitecms/nav.go，
// 渲染在 internal/storefront 的模板里（biz/handler/sitecms/storefront.go 的 sfNav 负责转换）。
// 结构放在这个包是历史原因——2.5.0.0 之前官网是内嵌静态站，由本包往 HTML 里注入导航。

const (
	NavMenuNone       = "none"
	NavMenuProducts   = "products"   // 顶栏「产品」面板（官网商品）
	NavMenuActivities = "activities" // 顶栏「最新活动」面板
	NavMenuGroups     = "groups"     // 自定义链接分组（解决方案 / 开发者）
)

// NavConfig 顶栏导航配置（block payload 的形状）。
type NavConfig struct {
	Items []NavItem `json:"items"`
	// SearchKeywords 搜索浮层里的「热门搜索」
	SearchKeywords []string `json:"search_keywords"`
	// Docs / Console 顶栏右侧「文档」「控制台」两个文字链接
	Docs    NavLink `json:"docs"`
	Console NavLink `json:"console"`
}

type NavLink struct {
	Label string `json:"label"`
	Link  string `json:"link"`
}

type NavItem struct {
	// Key 稳定标识：自定义分组的下拉面板 / 移动端子面板按它关联，[a-z][a-z0-9_-]*
	Key   string `json:"key"`
	Label string `json:"label"`
	// Link 仅 Menu=none 时使用：点了去哪
	Link string `json:"link"`
	// Badge 名称后面的小角标（如 HOT），有角标的项高亮显示
	Badge string `json:"badge"`
	// Hidden 用「隐藏」而不是「显示」存：漏写这个字段的老数据默认是显示的
	Hidden    bool   `json:"hidden"`
	NewWindow bool   `json:"new_window"`
	Menu      string `json:"menu"`

	// 以下仅 Menu=groups 使用：侧栏顶部「全部」入口、侧栏底部总结、各分组
	AllText      string     `json:"all_text"`
	AllLink      string     `json:"all_link"`
	SummaryTitle string     `json:"summary_title"`
	SummaryDesc  string     `json:"summary_desc"`
	Groups       []NavGroup `json:"groups"`
}

// NavGroup 自定义下拉里的一个分组（左侧一个 tab，右侧一组卡片）。
type NavGroup struct {
	Title    string `json:"title"`
	Desc     string `json:"desc"`
	MoreText string `json:"more_text"`
	MoreLink string `json:"more_link"`
	// Style list = 图文列表（徽标显示为卡片底部的灰色标签行）；
	// icon = 图标卡片（徽标显示为卡片左上角的图标字，没填徽标的链接显示成底部横幅）
	Style string         `json:"style"`
	Links []NavGroupLink `json:"links"`
}

type NavGroupLink struct {
	Title string `json:"title"`
	Desc  string `json:"desc"`
	Link  string `json:"link"`
	Badge string `json:"badge"`
}

// NavKeyRe 一级导航 key 的写法：自定义分组按它生成 data-menu / data-mobile-pane，只放行最保守的字符。
var NavKeyRe = regexp.MustCompile(`^[a-z][a-z0-9_-]{0,31}$`)

// NavReservedKey 模板现成面板（产品、最新活动）和抽屉根面板占用的名字，自定义分组不能用。
func NavReservedKey(k string) bool {
	return k == NavMenuProducts || k == NavMenuActivities || k == "root"
}

// ParseNav 解析导航配置；格式不对返回 nil（官网保持模板原样）。
func ParseNav(raw string) *NavConfig {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return nil
	}
	var n NavConfig
	if err := sonic.UnmarshalString(raw, &n); err != nil || len(n.Items) == 0 {
		return nil
	}
	return &n
}

// MenuKey 一级导航项对应的下拉面板名（header.js 的 data-menu / data-mobile-target）。
// 产品、最新活动是模板里现成的那两个面板，其余自定义分组按 key 各生成一个。
func (it NavItem) MenuKey() string {
	switch it.Menu {
	case NavMenuProducts, NavMenuActivities:
		return it.Menu
	case NavMenuGroups:
		return it.Key
	}
	return ""
}

// Shown 是否出现在顶栏上：隐藏的、没名字的、分组下拉却一个分组都没有的都不画。
func (it NavItem) Shown() bool {
	if it.Hidden || strings.TrimSpace(it.Label) == "" {
		return false
	}
	if it.Menu == NavMenuGroups && (!NavKeyRe.MatchString(it.Key) || NavReservedKey(it.Key) || len(it.Groups) == 0) {
		return false
	}
	return true
}
