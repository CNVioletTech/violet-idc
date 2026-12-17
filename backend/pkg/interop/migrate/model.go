// Package migrate 把外部业务系统（魔方财务 3.x、魔方业务管理系统 v10、将来的 WHMCS）的
// 数据库备份读成一份与来源无关的中间数据集（Dataset），再由写入器落到本平台。
//
// 分两层是为了让"读懂对方的表"和"写进我们的表"互不牵扯：
//   - Source（source_*.go）只认自己那套表名和字段，产出 Dataset；
//   - Writer（writer.go）只认 Dataset 和本平台的 repo；再接一个新系统只写一个 Source。
//
// Dataset 里的 id 一律是**来源系统的 id**（SrcID）；写入器按 migration_links 表把它们映射成本地 id。
package migrate

import (
	"regexp"
	"strings"
)

// System 来源系统标识（也是 migration_links.source_system 的取值）。
type System string

const (
	SystemMofang3 System = "mofang3" // 老魔方财务 3.x（shd_ 前缀）
	SystemZJMF10  System = "zjmf10"  // 魔方业务管理系统 v10（idcsmart_ 前缀）
)

// PasswordScheme 来源密码哈希方案，登录桥按它校验旧密码。
type PasswordScheme string

const (
	// PasswordZJMF "###" + md5(md5(AUTHCODE + 密码))——两代魔方（ThinkCMF cmf_password）都是它
	PasswordZJMF PasswordScheme = "zjmf"
	// PasswordZJMFPlain md5(AUTHCODE + 密码)——v10 里从 zkeys 迁入的账号
	PasswordZJMFPlain PasswordScheme = "zjmf_plain"
	// PasswordBcrypt 可直接沿用（WHMCS）
	PasswordBcrypt PasswordScheme = "bcrypt"
	// PasswordUnknown 认不出的哈希：只能强制重置
	PasswordUnknown PasswordScheme = "unknown"
)

// Dataset 一次解析出的全部对象。切片顺序 = 来源 id 升序（写入器按依赖顺序遍历）。
type Dataset struct {
	System  System
	Version string // 来源系统版本号（能读到的话）
	Meta    map[string]any

	Groups       []*ClientGroup
	Clients      []*Client
	Admins       []*Admin
	Categories   []*Category
	Upstreams    []*Upstream
	Servers      []*Server
	Products     []*Product
	Hosts        []*Host
	Orders       []*Order
	Invoices     []*Invoice
	CreditLogs   []*CreditLog
	Transactions []*Transaction
	TicketDepts  []*TicketDept
	Tickets      []*Ticket
	PromoCodes   []*PromoCode
	Articles     []*Article

	// Warnings 解析期间发现但不致命的问题（缺列、认不出的枚举…），带进预检报告
	Warnings []string
}

// ClientGroup 客户分组。
type ClientGroup struct {
	SrcID    int64
	Name     string
	Discount int // 折扣百分比
}

// Client 客户主账号。
type Client struct {
	SrcID       int64
	Username    string
	Email       string
	Phone       string
	PhoneCode   string
	Company     string
	Country     string
	Province    string
	City        string
	Address     string
	TaxID       string
	Notes       string // 后台备注
	Credit      string // 期初余额，decimal 字符串
	CreditLimit string
	Status      int // 1 正常 0 禁用 2 关闭
	Language    string

	PasswordHash   string
	PasswordScheme PasswordScheme

	CreatedAt   int64 // unix 秒
	LastLoginAt int64
	LastLoginIP string

	GroupSrcID      int64
	SalesAdminSrcID int64
	AutoRenew       bool
	APIOpen         bool
	Raw             map[string]any // 未映射但值得保留的原始字段
}

// Admin 管理员。
type Admin struct {
	SrcID    int64
	Username string
	Nickname string
	Email    string
	Phone    string
	Status   int // 1 正常 0 禁用
	IsSales  bool
	Raw      map[string]any
}

// Category 商品分类（最多两级）。
//
// 两种来源结构：V10 一张表 parent_id 自引用；魔方3 一级分组单独一张表
// （shd_product_first_groups），二级分组 shd_product_groups.gid 指过去——两张表各自编号，
// id 会撞，所以一级分组标 First，二级分组标 ParentIsFirst，写入时分开登记和查找。
type Category struct {
	SrcID       int64
	ParentSrcID int64 // 上级分组 id；0 = 一级
	// First 来自独立一级分组表的分组（魔方3）。商品不会直接挂在它上面。
	First bool
	// ParentIsFirst ParentSrcID 指向 First 分组（魔方3），否则指向同表分组（V10）。
	ParentIsFirst bool
	Name          string
	Badge         string // 角标：魔方3 shd_product_groups.headline（国内高防 / BGP高防 / 双向CN2）
	Description   string // 副标题：魔方3 tagline / V10 description
	Hidden        bool
	Order         int
}

// UpstreamKind 上游类型 = 本平台的 provisioner 插件名。
const (
	UpstreamMofangFinance = "mofang_finance"
	UpstreamZJMF          = "zjmf"
)

// Upstream 来源系统配置的上游供应商（老财务 shd_zjmf_finance_api / v10 idcsmart_supplier）。
type Upstream struct {
	SrcID    int64
	Name     string
	Kind     string // UpstreamMofangFinance / UpstreamZJMF
	URL      string
	Username string
	Secret   string // 老财务：API 密码；v10：API token
	// SecretUnreadable 来源里的密码是密文、但不是能解开的格式（魔方财务 3.x 闭源且 ionCube 加密，
	// 加密方式与 v10 的 DES 不同）。此时 Secret 为空：迁移不能把密文当密码写进接入点。
	SecretUnreadable bool
	Extra            map[string]any
	Status           int
}

// Server 来源系统的自有服务器 / 接口（shd_servers / idcsmart_server）。
type Server struct {
	SrcID    int64
	Name     string
	Module   string // baota / toplink / mf_cloud / idcsmart_common …
	URL      string
	IP       string
	Username string
	Password string
	// PasswordUnreadable 同 Upstream.SecretUnreadable：密文解不开，Password 留空。
	PasswordUnreadable bool
	// Hash 接口令牌。注意魔方财务 3.x 的 accesshash 存的是模块设置文本（user_prefix:… account_type:admin），
	// 不是令牌，来源解析时不填进这里。
	Hash     string
	Port     int
	Secure   bool
	Disabled bool
	GroupID  int64
	Raw      map[string]any
}

// Price 一个周期的价格。Cycle 用本平台词汇（monthly / quarterly / … / onetime / free / hourly / daily / ontrial）。
type Price struct {
	Cycle    string
	Price    string
	SetupFee string
}

// ConfigOption 商品可配置项定义（下拉 / 数量）。
type ConfigOption struct {
	SrcID   int64
	Name    string
	Type    string // dropdown / radio / yesno / quantity
	Options []ConfigSubOption
	Hidden  bool
	// 数量型（拖动条）的取值范围与单位；QtyMax=0 表示来源没设范围
	QtyMin, QtyMax int64
	Unit           string
}

// ConfigSubOption 可配置项的一个子项及各周期价格。
type ConfigSubOption struct {
	SrcID  int64
	Name   string
	Prices []Price
	Hidden bool
	// 数量型配置项的子项是一段数量区间 [QtyMin, QtyMax]，Prices 是这段里每单位的价：
	// 魔方按段累进收费（基础段通常 0 元），见 migration_service.rangeTiers
	QtyMin, QtyMax int64
}

// Product 商品。
type Product struct {
	SrcID         int64
	CategorySrcID int64
	Name          string
	Description   string
	Hidden        bool
	Retired       bool
	PayType       string // recurring / onetime / free / trial
	AutoSetup     bool
	StockControl  bool
	Stock         int
	Type          string // 来源系统的商品类型（dcimcloud / server / cloud …）

	// 开通渠道：三选一
	Module        string // 自有服务器模块名（baota / mf_cloud …），对应 ServerSrcID / ServerGroupID
	ServerSrcID   int64
	ServerGroupID int64
	UpstreamSrcID int64 // 转售：来源系统里的上游 id
	UpstreamPID   int64 // 转售：上游那边的商品 id

	Prices        []Price
	ConfigOptions []ConfigOption
	CustomFields  []CustomField
	Order         int
	Raw           map[string]any
}

// CustomField 商品自定义字段定义。
type CustomField struct {
	SrcID       int64
	Name        string
	Type        string
	Description string
	Required    bool
	Options     string
}

// HostStatus 实例状态（来源词汇统一后）。
const (
	HostActive    = "Active"
	HostSuspended = "Suspended"
	HostPending   = "Pending"
	HostUnpaid    = "Unpaid"
	HostDeleted   = "Deleted"
	HostCancelled = "Cancelled"
	HostFailed    = "Failed"
)

// Host 产品实例。
type Host struct {
	SrcID        int64
	ClientSrcID  int64
	OrderSrcID   int64
	ProductSrcID int64
	ServerSrcID  int64

	Name         string // 标识 / 主机名
	Status       string // HostActive …
	BillingCycle string // 本平台词汇
	FirstPayment string
	RenewAmount  string
	Currency     string

	CreatedAt     int64
	ActiveAt      int64
	DueAt         int64
	TerminatedAt  int64
	SuspendedAt   int64
	SuspendType   string
	SuspendReason string

	MainIP    string
	ExtraIPs  []string
	Username  string
	Password  string // 明文（来源系统明文/可解密时）；写入器加密落库
	OS        string
	Port      int
	AutoRenew bool

	// Specs 配置项快照：{配置项名: 子项名或数量}
	Specs map[string]any
	// SpecOptionIDs 规格键 → 来源子项 id。来源里同一配置项下不同子项可以用同一个机器值
	// （「1|1个100G」「1|增加1个100G」），只看 Specs 分不清选的是哪个，迁移按子项 id 区分时用它。
	SpecOptionIDs map[string]int64
	// CustomFields {字段名: 值}
	CustomFields map[string]string

	// 转售：上游那边的主机 id 与上游 id（能解析到时）
	UpstreamSrcID  int64
	UpstreamHostID int64
	UpstreamToken  string // 来源系统下单时给上游的 downstream_token（老财务 stream_info.token）

	Notes       string
	ClientNotes string
	Raw         map[string]any
}

// Order 订单（历史）。
type Order struct {
	SrcID       int64
	ClientSrcID int64
	No          string
	Type        string // new / renew / upgrade / artificial / recharge
	Status      string // Paid / Unpaid / Cancelled / Pending / Refunded
	Amount      string
	Gateway     string
	PromoCode   string
	CreatedAt   int64
	PaidAt      int64
	Notes       string
	Items       []OrderItem
	Raw         map[string]any
}

// OrderItem 订单明细。
type OrderItem struct {
	SrcID        int64
	HostSrcID    int64
	ProductSrcID int64
	Type         string
	Description  string
	Amount       string
}

// Invoice 账单（只读历史）。
type Invoice struct {
	SrcID       int64
	ClientSrcID int64
	No          string
	Type        string
	Status      string
	Subtotal    string
	Credit      string
	Tax         string
	Total       string
	Gateway     string
	CreatedAt   int64
	DueAt       int64
	PaidAt      int64
	Notes       string
	Items       []InvoiceItem
}

// InvoiceItem 账单项。
type InvoiceItem struct {
	SrcID       int64
	HostSrcID   int64
	Type        string
	Description string
	Amount      string
}

// CreditLog 余额变动（只读历史）。
type CreditLog struct {
	SrcID       int64
	ClientSrcID int64
	Type        string
	Amount      string
	Balance     string
	Description string
	RelSrcID    int64
	AdminSrcID  int64
	CreatedAt   int64
}

// Transaction 支付流水（只读历史）。
type Transaction struct {
	SrcID        int64
	ClientSrcID  int64
	InvoiceSrcID int64
	OrderSrcID   int64
	Gateway      string
	Amount       string
	TransNo      string
	CreatedAt    int64
}

// TicketDept 工单部门 / 类型。
type TicketDept struct {
	SrcID  int64
	Name   string
	Hidden bool
}

// Ticket 工单。
type Ticket struct {
	SrcID       int64
	ClientSrcID int64
	HostSrcID   int64
	DeptSrcID   int64
	No          string
	Title       string
	Content     string
	Status      string // open / pending / closed
	Priority    string
	AdminSrcID  int64
	Rating      int
	CreatedAt   int64
	LastReplyAt int64
	Attachments []string
	Replies     []TicketReply
}

// TicketReply 工单回复。
type TicketReply struct {
	SrcID       int64
	ByAdmin     bool
	AdminSrcID  int64
	AdminName   string
	Content     string
	Attachments []string
	CreatedAt   int64
}

// PromoCode 优惠码。
type PromoCode struct {
	SrcID     int64
	Code      string
	Type      string // percent / fixed / override / free
	Value     string
	Recurring bool
	StartAt   int64
	EndAt     int64
	MaxUses   int
	Used      int
	Products  []int64
	Notes     string
	Enabled   bool
}

// Article 知识库 / 公告 / 新闻。
type Article struct {
	SrcID     int64
	Kind      string // kb / announcement / news
	Title     string
	Content   string
	Hidden    bool
	CreatedAt int64
}

// SplitLabel 拆魔方的「字段|显示名」编码。
//
// 商品配置项名是 `area|区域`、`memory|内存`（前半段是字段名）；
// 子项是 `2048|2G`、`3|CN^十堰`、`normal|经典网络`（前半段是上游真正用的值，
// 也就是接口里的 option_name_first）。没有竖线时整串就是显示名。
func SplitLabel(s string) (code, display string) {
	s = strings.TrimSpace(s)
	if i := strings.Index(s, "|"); i > 0 {
		return strings.TrimSpace(s[:i]), strings.TrimSpace(s[i+1:])
	}
	return "", s
}

// DisplayLabel 显示名里再去掉分组前缀：CN^十堰 → 十堰，Windows^Windows-2019 → Windows-2019。
func DisplayLabel(s string) string {
	if k := strings.LastIndex(s, "^"); k >= 0 && k+1 < len(s) {
		return s[k+1:]
	}
	return s
}

// UnescapeHTMLText 把来源里被转义存起来的 HTML 还原成真 HTML。
//
// 魔方（3.x 与 v10 都是）把商品描述、公告、知识库正文按 HTML 实体存库
// （`&lt;br&gt;`），迁移过来若原样保留，前端无论按 HTML 渲染还是按纯文本剥标签，
// 用户看到的都是一串 `<h6>CPU：2核<br>` 这样的源码。这里在读的时候还原一次。
//
// 只还原最常见的几个实体，且**先还原 &amp;**之外的、最后还原 &amp;，避免
// `&amp;lt;` 被二次解成 `<`。
func UnescapeHTMLText(s string) string {
	if s == "" || !strings.Contains(s, "&") {
		return s
	}
	r := strings.NewReplacer(
		"&lt;", "<", "&gt;", ">", "&quot;", `"`, "&#39;", "'", "&#039;", "'",
		"&apos;", "'", "&nbsp;", " ",
	)
	return strings.ReplaceAll(r.Replace(s), "&amp;", "&")
}

var htmlTagRe = regexp.MustCompile(`<[^>]*>`)

// htmlToText 来源里的 HTML 片段 → 一行纯文本（分类副标题这种只显示一行字的地方用）。
func htmlToText(s string) string {
	s = htmlTagRe.ReplaceAllString(UnescapeHTMLText(s), " ")
	return strings.Join(strings.Fields(s), " ")
}
