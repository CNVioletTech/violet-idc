// 官网内容实体（人工维护，非 protoc-gen-entity 生成）
//
// 一个文件收敛官网的四类内容，它们的生命周期与维护入口一致（都在后台「站点内容」下）：
//
//	SiteBanner   首页轮播
//	SiteSolution 解决方案
//	SiteArticle  新闻资讯 / 公告（官网对外，与站内 announcements 不同：后者是登录后的站内信）
//	SiteBlock    通用内容块（为什么选择我们 / N+31+X / 合作伙伴 / 快捷入口 / 数据指标…）
//
// 为什么 SiteBlock 用 JSONB 而不是逐个建表：这些营销板块结构差异大、数量会持续增加，
// 每加一个板块就建一张表既笨重也难维护；用「板块 key + JSONB payload」统一承载，
// 前端按 key 取用，后台用对应的表单渲染即可。真正高频复用、需要独立排序/筛选的
// 内容（轮播/方案/文章）才给独立表。

package entity

import (
	"Printf/backend_template/pkg/postgres/migrate"
	types "Printf/backend_template/pkg/postgres/types"

	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

/* ==================== 首页轮播 ==================== */

// SiteBanner 首页轮播项
type SiteBanner struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 角标文案（如「全新一代」）
	Label string `db:"label" json:"label" orm:"label"`
	// 主标题
	Title string `db:"title" json:"title" orm:"title"`
	// 描述
	Describe string `db:"describe" json:"describe" orm:"describe"`
	// 按钮文案
	BtnText string `db:"btn_text" json:"btn_text" orm:"btn_text"`
	// 按钮链接
	BtnLink string `db:"btn_link" json:"btn_link" orm:"btn_link"`
	// 配色主题: blue/purple/cyan/dark
	Theme string `db:"theme" json:"theme" orm:"theme"`
	// 背景图 【可空】（留空则用 theme 的纯 CSS 渐变）
	ImageUrl zeronull.Text `db:"image_url" json:"image_url,omitempty" orm:"image_url"`
	// 排序
	Sort int `db:"sort" json:"sort" orm:"sort"`
	// 状态: 1启用 0停用
	Status    int16          `db:"status" json:"status" orm:"status"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*SiteBanner) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "site_banners", Schema: "public", Comment: "首页轮播",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "label", Type: "varchar(64)", Comment: "角标文案", NotNull: true, Default: "''"},
			{Name: "title", Type: "varchar(200)", Comment: "主标题", NotNull: true},
			{Name: "describe", Type: "varchar(500)", Comment: "描述", NotNull: true, Default: "''"},
			{Name: "btn_text", Type: "varchar(64)", Comment: "按钮文案", NotNull: true, Default: "''"},
			{Name: "btn_link", Type: "varchar(500)", Comment: "按钮链接", NotNull: true, Default: "''"},
			{Name: "theme", Type: "varchar(32)", Comment: "配色主题", NotNull: true, Default: "'blue'"},
			{Name: "image_url", Type: "varchar(500)", Comment: "背景图", NotNull: false},
			{Name: "sort", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态: 1启用 0停用", NotNull: true, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_site_banners_status_sort", Columns: []string{"status", "sort"}, Unique: false, Method: "btree"},
		},
	}
}

/* ==================== 解决方案 ==================== */

// SiteSolution 行业解决方案
type SiteSolution struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 唯一键（前端按此取图与路由，如 ecommerce/game/finance）
	SolutionKey string `db:"solution_key" json:"solution_key" orm:"solution_key"`
	// Tab 名称
	Name string `db:"name" json:"name" orm:"name"`
	// 方案标题
	Title string `db:"title" json:"title" orm:"title"`
	// 方案描述
	Description string `db:"description" json:"description" orm:"description"`
	// 能力点（字符串数组）
	Points types.ANY `db:"points" json:"points" orm:"points"`
	// 配图 【可空】
	ImageUrl zeronull.Text `db:"image_url" json:"image_url,omitempty" orm:"image_url"`
	// 方案优势 [{title,desc}]（2.5.0.0，解决方案详情页）
	Advantages types.ANY `db:"advantages" json:"advantages" orm:"advantages"`
	// 推荐商品 ID 数组（2.5.0.0）
	ProductIds types.ANY `db:"product_ids" json:"product_ids" orm:"product_ids"`
	// 业务痛点 [{title,desc}]（2.5.0.0，详情页「你可能正遇到这些问题」）
	Pains     types.ANY      `db:"pains" json:"pains" orm:"pains"`
	Sort      int            `db:"sort" json:"sort" orm:"sort"`
	Status    int16          `db:"status" json:"status" orm:"status"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*SiteSolution) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "site_solutions", Schema: "public", Comment: "官网解决方案",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "solution_key", Type: "varchar(64)", Comment: "唯一键", NotNull: true},
			{Name: "name", Type: "varchar(64)", Comment: "Tab名称", NotNull: true},
			{Name: "title", Type: "varchar(200)", Comment: "方案标题", NotNull: true},
			{Name: "description", Type: "text", Comment: "方案描述", NotNull: true, Default: "''"},
			{Name: "points", Type: "jsonb", Comment: "能力点数组", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "image_url", Type: "varchar(500)", Comment: "配图", NotNull: false},
			{Name: "advantages", Type: "jsonb", Comment: "方案优势数组", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "product_ids", Type: "jsonb", Comment: "推荐商品ID数组", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "pains", Type: "jsonb", Comment: "业务痛点数组", NotNull: true, Default: "'[]'::jsonb"},
			{Name: "sort", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态: 1启用 0停用", NotNull: true, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "uk_site_solutions_key", Columns: []string{"solution_key"}, Unique: true, Method: "btree"},
			{Name: "idx_site_solutions_status_sort", Columns: []string{"status", "sort"}, Unique: false, Method: "btree"},
		},
	}
}

/* ==================== 新闻资讯 ==================== */

// SiteArticle 官网新闻/公告
//
// 与 announcements（站内信）区分：这张表是**对外官网**的资讯，匿名可读；
// announcements 是登录后的站内通知，两者受众与权限完全不同，不复用。
type SiteArticle struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 分类（产品发布/官网公告/维护通知/服务条款/优惠活动）
	Category string `db:"category" json:"category" orm:"category"`
	// 标题
	Title string `db:"title" json:"title" orm:"title"`
	// 摘要
	Summary string `db:"summary" json:"summary" orm:"summary"`
	// 正文（HTML）
	Content string `db:"content" json:"content" orm:"content"`
	// 封面图 【可空】
	CoverUrl zeronull.Text `db:"cover_url" json:"cover_url,omitempty" orm:"cover_url"`
	// 发布时间
	PublishedAt types.ZeroNullJsonTime `db:"published_at" json:"published_at,omitempty" orm:"published_at"`
	// 浏览量
	Views int `db:"views" json:"views" orm:"views"`
	// 是否置顶
	Pinned bool `db:"pinned" json:"pinned" orm:"pinned"`
	// 状态: 1已发布 0草稿
	Status    int16          `db:"status" json:"status" orm:"status"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*SiteArticle) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "site_articles", Schema: "public", Comment: "官网新闻资讯",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "category", Type: "varchar(64)", Comment: "分类", NotNull: true, Default: "''"},
			{Name: "title", Type: "varchar(300)", Comment: "标题", NotNull: true},
			{Name: "summary", Type: "text", Comment: "摘要", NotNull: true, Default: "''"},
			{Name: "content", Type: "text", Comment: "正文HTML", NotNull: true, Default: "''"},
			{Name: "cover_url", Type: "varchar(500)", Comment: "封面图", NotNull: false},
			{Name: "published_at", Type: "timestamptz", Comment: "发布时间", NotNull: false},
			{Name: "views", Type: "integer", Comment: "浏览量", NotNull: true, Default: "0"},
			{Name: "pinned", Type: "boolean", Comment: "是否置顶", NotNull: true, Default: "false"},
			{Name: "status", Type: "smallint", Comment: "状态: 1已发布 0草稿", NotNull: true, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_site_articles_status_pub", Columns: []string{"status", "published_at"}, Unique: false, Method: "btree"},
			{Name: "idx_site_articles_category", Columns: []string{"category"}, Unique: false, Method: "btree"},
		},
	}
}

/* ==================== 通用内容块 ==================== */

// SiteBlock 通用内容块
//
// 承载结构各异、数量会持续增加的营销板块（为什么选择我们 / N+31+X / 合作伙伴 /
// 快捷入口 / 数据指标 / 导航菜单…）。payload 用 JSONB，前端按 block_key 取用。
// 好处是新增一个板块只需插一行数据，不必改表结构、不必发版。
type SiteBlock struct {
	Id int64 `db:"id" json:"id" orm:"id,auto,pk"`
	// 板块键（唯一，如 hero_cards / stats / choose_us / network / partners / nav）
	BlockKey string `db:"block_key" json:"block_key" orm:"block_key"`
	// 板块名（后台显示）
	Name string `db:"name" json:"name" orm:"name"`
	// 板块标题 【可空】
	Title zeronull.Text `db:"title" json:"title,omitempty" orm:"title"`
	// 板块副标题 【可空】
	Subtitle zeronull.Text `db:"subtitle" json:"subtitle,omitempty" orm:"subtitle"`
	// 内容负载（结构由板块自身定义）
	Payload types.ANY `db:"payload" json:"payload" orm:"payload"`
	// 所属页面: home/user/cart/common
	Scope     string         `db:"scope" json:"scope" orm:"scope"`
	Sort      int            `db:"sort" json:"sort" orm:"sort"`
	Status    int16          `db:"status" json:"status" orm:"status"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*SiteBlock) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "site_blocks", Schema: "public", Comment: "官网通用内容块",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "block_key", Type: "varchar(64)", Comment: "板块键", NotNull: true},
			{Name: "name", Type: "varchar(128)", Comment: "板块名", NotNull: true},
			{Name: "title", Type: "varchar(300)", Comment: "板块标题", NotNull: false},
			{Name: "subtitle", Type: "text", Comment: "板块副标题", NotNull: false},
			{Name: "payload", Type: "jsonb", Comment: "内容负载", NotNull: true, Default: "'{}'::jsonb"},
			{Name: "scope", Type: "varchar(32)", Comment: "所属页面", NotNull: true, Default: "'home'"},
			{Name: "sort", Type: "integer", Comment: "排序", NotNull: true, Default: "0"},
			{Name: "status", Type: "smallint", Comment: "状态: 1启用 0停用", NotNull: true, Default: "1"},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			// 唯一键是 (scope, block_key) 而不是单独的 block_key：内容块是"某个页面域
			// 下按键取用"的，home 和 user 各有一块 hero/faq 完全正常。索引名沿用旧名，
			// 这样 migrate 的 differ 会认出列变了、自动 DROP 再 CREATE（换个名字则是
			// 新增一个索引、旧的那个唯一约束会一直留着继续拦人）。
			{Name: "uk_site_blocks_key", Columns: []string{"scope", "block_key"}, Unique: true, Method: "btree"},
			{Name: "idx_site_blocks_scope_sort", Columns: []string{"scope", "sort"}, Unique: false, Method: "btree"},
		},
	}
}

/* ==================== 官网留言（销售线索） ==================== */

// SiteLead 「关于我们」页留言表单提交的一条线索（2.5.0.0）。
type SiteLead struct {
	Id      int64  `db:"id" json:"id" orm:"id,auto,pk"`
	Name    string `db:"name" json:"name" orm:"name"`
	Contact string `db:"contact" json:"contact" orm:"contact"`
	Message string `db:"message" json:"message" orm:"message"`
	// 提交时的来源 IP（排查灌水用）【可空】
	Ip zeronull.Text `db:"ip" json:"ip,omitempty" orm:"ip"`
	// 0 未处理 1 已处理
	Status int16 `db:"status" json:"status" orm:"status"`
	// 跟进备注 【可空】
	Remark    zeronull.Text  `db:"remark" json:"remark,omitempty" orm:"remark"`
	CreatedAt types.JsonTime `db:"created_at" json:"created_at" orm:"created_at"`
	UpdatedAt types.JsonTime `db:"updated_at" json:"updated_at" orm:"updated_at"`
}

func (*SiteLead) TableMeta() *migrate.TableMeta {
	return &migrate.TableMeta{
		Name: "site_leads", Schema: "public", Comment: "官网留言（销售线索）",
		Columns: []migrate.ColumnMeta{
			{Name: "id", Type: "bigint", Comment: "主键ID", NotNull: false, IsPK: true, IsAuto: true},
			{Name: "name", Type: "varchar(64)", Comment: "称呼", NotNull: true},
			{Name: "contact", Type: "varchar(128)", Comment: "联系方式", NotNull: true},
			{Name: "message", Type: "text", Comment: "需求描述", NotNull: true, Default: "''"},
			{Name: "ip", Type: "varchar(64)", Comment: "来源IP", NotNull: false},
			{Name: "status", Type: "smallint", Comment: "状态: 0未处理 1已处理", NotNull: true, Default: "0"},
			{Name: "remark", Type: "varchar(500)", Comment: "跟进备注", NotNull: false},
			{Name: "created_at", Type: "timestamptz", Comment: "创建时间", NotNull: true, Default: "now()"},
			{Name: "updated_at", Type: "timestamptz", Comment: "更新时间", NotNull: true, Default: "now()"},
		},
		Indexes: []migrate.IndexMeta{
			{Name: "idx_site_leads_status_id", Columns: []string{"status", "id"}, Unique: false, Method: "btree"},
		},
	}
}
