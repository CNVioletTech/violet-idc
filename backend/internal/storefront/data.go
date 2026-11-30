package storefront

import "html/template"

// 这个文件是官网页面的「视图模型」：模板只认这些类型，不认数据库。
// 数据从哪来（site_configs / site_banners / site_blocks…）由调用方
// （biz/handler/sitecms）负责拼装；这里不依赖任何业务包，方便单测直接喂数据渲染。
//
// 约定：**没配的栏目就是空切片 / nil**，模板据此整块不输出。
// 出厂状态下官网只有页头、首屏（用商品自动生成）、商品、控制台能力、上云步骤、
// 注册横条和页脚，不带任何虚构的客户、数字或新闻。

// Site 站点级信息：每个页面的页头页脚都要用。
type Site struct {
	Name     string
	Logo     string // 图片地址；空则用站名首字做字标
	LogoOnly bool   // Logo 图里已含站名，不再重复文字
	Slogan   string
	// Brand 品牌主色 #rrggbb；空则用样式表默认蓝
	Brand string

	Phone, Email, QQ, Hours, Address string
	ICP, Police, Copyright           string
	CompanyName                      string

	SEOTitle, SEOKeywords, SEODesc string
	Favicon                        string

	// ServiceURL 在线客服地址（站点信息里「客服入口」填的是网址时）；空则浮动栏不显示「在线咨询」
	ServiceURL string
	// 选购入口：/console/market/catalog，或开了「官网选购入口使用商店模板」时的 /shop
	CatalogURL string
	// BuyURL 某个商品的选购页地址前缀，后面直接接商品编号
	BuyURL string
}

// Initial 字标用的首字。
func (s Site) Initial() string {
	for _, r := range s.Name {
		return string(r)
	}
	return "紫"
}

// NavItem 顶栏一级导航。
type NavItem struct {
	Label  string
	Link   string
	Badge  string
	Blank  bool
	Mega   bool       // 展开「产品」大菜单
	Groups []NavGroup // 自定义下拉分组
	Active bool
}

type NavGroup struct {
	Title string
	Links []Link
}

type Link struct {
	Title string
	Desc  string
	URL   string
	Badge string
	Blank bool
}

// Slide 首屏轮播的一屏。
type Slide struct {
	Tab, TabSub string
	Chip        string // 小标签（如「新用户专享」）
	ChipHot     bool
	Title       string // 允许后台填的标题里带换行（\n）
	Sub         string
	Points      []string
	Price       string // 起价，空则不显示价格
	Cycle       string
	BtnText     string
	BtnLink     string
	Image       string // 主视觉图地址
	// Glass 主视觉上的玻璃小卡（如机房名 + 线路），最多 2 张；没有就不显示
	Glass []Link
}

// Perk 首屏下方的权益卡。
type Perk struct {
	Icon, Title, Desc, Link string
}

// Activity 首页「限时特惠」区。
type Activity struct {
	Title, Desc, Link, Tag string
	// EndsAt 结束时间（毫秒时间戳），0 = 不显示倒计时
	EndsAt int64
	Deals  []Deal
}

type Deal struct {
	Title, Tag, Desc, Note, Link string
	Price, Cycle                 string
	// 限量抢购：Limit 是后台填的限量台数（0 = 不限量，不显示进度条），
	// Pct 是已抢百分比——按活动开始以来该商品真实已付款的台数算，封顶 100
	Limit, Pct int
}

// Product 一张商品卡。
type Product struct {
	ID       int64
	Name     string
	Desc     string
	Category string
	Price    string // 空 = 没有计价方案，不显示价格
	Cycle    string
	Tag      string
	// URL 选购页地址，由拼装方按站点的选购入口设置填好
	URL string
	// Region 地区（商品简介里的「地区：香港」一行）：卡片角标和产品列表的地区筛选用
	Region string
	// Specs 卡片上的规格格子，每项「名称|值」（如 "CPU|2 核"），最多 4 项。
	// 来自商品简介第一行之后的「名称：值」行；没有就不显示格子
	Specs []string
}

// Category 首页商品橱窗 / 产品列表页的一个分类。
type Category struct {
	Key, Name, Tagline, Icon string
	Products                 []Product
	MinPrice                 string
	// Points 分类介绍卡上的要点（分类说明第一行之后的各行），最多 3 条
	Points []string
}

// Solution 解决方案。
type Solution struct {
	Key, Name, Title, Desc string
	Image                  string
	Points                 []Point
	Products               []Product // 推荐商品
	// Pains 业务痛点（详情页「你可能遇到的问题」），最多 3 条
	Pains []Point
}

type Point struct{ Title, Desc string }

// Feature 「为什么选择我们」的一张卡。
type Feature struct {
	Icon, Title, Desc string
	Tags              []string
}

// Node 机房节点。X/Y 是在点阵世界地图上的位置（百分比）。
type Node struct {
	Name, Abbr, Line string
	X, Y             float64
	Hub              bool
	LabelLeft        bool
	// PingURL 测速地址：浏览器向它发一次请求，量往返时间。空则不显示测速按钮
	PingURL string
}

type Stat struct{ Value, Unit, Label string }

type Testimonial struct{ Who, Role, Quote, Product string }

// Initial 头像位置用的首字。
func (t Testimonial) Initial() string {
	for _, r := range t.Who {
		return string(r)
	}
	return ""
}

type Cert struct{ Short, Name, Desc, Image string }

type Article struct {
	ID       int64
	Title    string
	Summary  string
	Category string
	Date     string
	Cover    string
	Views    int
	URL      string
}

type NewsColumn struct {
	Name     string
	Articles []Article
}

// OSImage 「支持的系统与应用」里的一项。Icon 是图标地址（内置的或上传的），空则显示首字 Mark。
type OSImage struct{ Mark, Name, Versions, Color, Icon string }

type HelpCard struct{ Icon, Title, Desc, Link, LinkText string }

type FAQ struct {
	Q string
	A string
}

type Guarantee struct{ Icon, Title, Desc string }

type FooterColumn struct {
	Title string
	Links []Link
}

// Home 首页数据。
type Home struct {
	Notice *Link // 顶部公告条：Title 是文案，Desc 是链接文字
	Slides []Slide
	Perks  []Perk

	Activity   *Activity
	Categories []Category
	Images     []OSImage
	Solutions  []Solution
	Features   []Feature
	Nodes      []Node
	Stats      []Stat
	Cases      []Testimonial
	// Partners 合作伙伴：Title 名称，URL logo 图片地址（可空，空则只显示名称）
	Partners      []Link
	PartnersTitle string
	Certs         []Cert

	NewsFeature *Article
	NewsColumns []NewsColumn

	HelpCards []HelpCard
	FAQs      []FAQ
}

// HasHub 地图上要不要画骨干连线。
func (h *Home) HasHub() bool {
	for _, n := range h.Nodes {
		if n.Hub {
			return true
		}
	}
	return false
}

// Hub 核心机房。
func (h *Home) Hub() *Node {
	for i := range h.Nodes {
		if h.Nodes[i].Hub {
			return &h.Nodes[i]
		}
	}
	return nil
}

// Shell 每个页面共用的外壳数据。
type Shell struct {
	Site       Site
	Nav        []NavItem
	Categories []Category // 产品大菜单用
	Hot        []Product  // 大菜单右侧「精选推荐」
	DocsLink   *Link
	// 页脚
	Guarantees []Guarantee
	Footer     []FooterColumn
	Links      []Link // 友情链接
	LegalLinks []Link // 隐私政策、服务条款这一行
	QRs        []Link // 二维码：Title 说明，URL 图片地址
	CTA        CTA
	// 当前页（给导航高亮和 <body> 类名用）
	Page string
	// Title / Desc 本页的 <title> 与 description；空则用站点级
	Title, Desc string
	// Canonical 规范地址（站内相对路径）
	Canonical string
}

type CTA struct {
	Title, Sub string
	// AuthedTitle 客户已登录时换上的标题（Title 是写给访客的「现在注册……」）。空 = 不分登录态，都显示 Title。
	// 两句都渲染进页面，按 data-auth / data-authed 约定由 site.css 根据 sf-authed 显隐（见 partials.gohtml 的说明）。
	AuthedTitle string
	Gift        bool
}

// Page 传给模板的根对象。
type Page struct {
	Shell
	Home     *Home
	Products *ProductsPage
	Act      *ActPage
	ActItem  *ActDetail
	Solution *SolutionPage
	News     *NewsPage
	Article  *ArticlePage
	Help     *HelpPage
	About    *AboutPage
	Search   *SearchPage
	// NotFound 404 页上的提示语
	NotFound string
	// SideArticles / SideTitle 新闻、文章页右侧的列表
	SideArticles []Article
	SideTitle    string
	// 以下由 Render 填，模板里用
	CSS template.CSS // 品牌主色的内联样式
}

/* ---------- 子页面 ---------- */

// ProductsPage 产品列表页。
type ProductsPage struct {
	Categories []Category
	// Cur 当前分类；nil = 全部
	Cur      *Category
	Sort     string // "" 综合 / asc / desc
	Products []Product
	Total    int
	// 地区筛选：Regions 是全部在售商品里出现过的地区，Region 是当前选中的（空 = 不限）
	Regions []string
	Region  string
}

// CurKey 当前分类的标识（全部 = 空）。模板拼筛选链接用。
func (p *ProductsPage) CurKey() string {
	if p.Cur != nil {
		return p.Cur.Key
	}
	return ""
}

// ActPage 活动页。
type ActPage struct {
	Hero     *Activity // 只用 Title / Desc / Tag / Link / EndsAt
	Sections []ActSection
	Coupons  []CouponCard
	Rules    []string
}

// CouponCard 活动页上可以自助领取的一张优惠券。
type CouponCard struct {
	ID     int64
	Name   string
	Amount string // 面额或折扣数字，如 "100" / "9"
	IsRate bool   // true = 折扣券（Amount 后面跟「折」），false = 金额券（前面跟 ¥）
	Cond   string // 使用门槛，如「满 200 元可用」
	Valid  string // 有效期说明
}

type ActSection struct {
	Name, Desc string
	Items      []Deal
}

// ActDetail 单个活动的详情页（后台在活动条目里填了「活动页说明 / 活动页商品」时自动生成）。
type ActDetail struct {
	Title, Desc, Tag, Note string
	Content                template.HTML
	Products               []Product
}

// SolutionPage 解决方案详情页。
type SolutionPage struct {
	Solution Solution
	Index    int
	All      []Solution
}

// NewsPage 新闻列表页。
type NewsPage struct {
	Articles   []Article
	Categories []string
	Cur        string
	Page       int
	Pages      []int // 页码列表
	Prev, Next int   // 0 = 没有
	Hot        []Article
}

// ArticlePage 文章详情页（新闻与帮助文档共用）。
type ArticlePage struct {
	Article    Article
	Content    template.HTML
	Prev, Next *Article
	Hot        []Article
	// 面包屑里的上级
	ParentName, ParentURL string
	HotTitle              string
}

// HelpPage 帮助中心。
type HelpPage struct {
	Cards  []HelpCard
	FAQs   []FAQ
	Groups []HelpGroup
	Total  int
	// 搜索：Query 非空表示这是一次搜索，Results 是命中的文档（Summary 里是带关键词的片段）
	Query   string
	Results []Article
}

type HelpGroup struct {
	Name     string
	Icon     string
	Count    int
	Articles []Article
}

// AboutPage 关于我们。
type AboutPage struct {
	Intro    []string
	Stats    []Stat
	Values   []Point
	Timeline []Milestone
	Certs    []Cert
}

type Milestone struct{ Year, Title, Desc string }

// SearchPage 站内搜索结果页。
type SearchPage struct {
	Query    string
	Products []Product
	Docs     []Article
	News     []Article
}

// Empty 三类都没搜到。
func (s *SearchPage) Empty() bool {
	return len(s.Products) == 0 && len(s.Docs) == 0 && len(s.News) == 0
}
