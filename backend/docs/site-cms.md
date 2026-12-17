# 官网内容（CMS）与模板管理

> **2.5.0.0 起官网改为服务端渲染。** 下面第 4、8–11 节里关于「静态模板 + site-bind.js 绑定」
> 「启动时种入模板原文」「服务端只注入一级导航」的描述是 2.5 之前的做法，留作历史背景；
> 现在的实现见本节。数据模型（第 2 节）、接口（第 3 节）、模板管理与安全边界（第 5–6 节）仍然有效。

## 0. 2.5.0.0：服务端渲染的官网

**为什么改**：旧官网是一套带演示内容的静态模板，页面脚本拉 `/api/v1/site/bootstrap` 再把内容换进去。
搜索引擎和分享卡片拿到的是模板占位文案；访客会先看到演示内容再被替换；「没配就隐藏」要靠脚本事后删节点。

**现在**：

| 位置 | 职责 |
|------|------|
| `internal/storefront` | 只管「数据 → HTML」和内嵌静态资源（`/_sf/`）。`data.go` 是视图模型，`tpl/*.gohtml` 是模板，`assets/` 是样式、脚本、默认配图。不碰数据库，测试直接喂数据渲染 |
| `biz/handler/sitecms/storefront.go` | 把库里的装修数据拼成视图模型（`buildStorefront`）+ 首页。与 bootstrap 接口同一套 60 秒缓存，`InvalidateBootstrap` 一并失效 |
| `biz/handler/sitecms/storefront_blocks.go` | 2.5 新增内容块的保存校验（`normalizeStorefrontBlock`）与读取（`sfExtras`） |
| `biz/handler/sitecms/storefront_pages.go` | 子页面、旧地址 301、`RegisterStorefrontRoutes`、`/api/v1/site/shell` |
| `biz/handler/sitecms/defaults.go` | `CleanupLegacyDemoContent`：升级时删除与旧出厂值一模一样的演示内容 |

**原则**：没配的栏目视图模型里就是空值，模板整块不输出；任何地方都不补演示内容。
出厂（只有商品）时首页 = 页头 + 用商品分类自动生成的首屏 + 商品 + 控制台能力 + 上云步骤 + 注册横条 + 页脚。

**页面地址**：`/`、`/products.html?cat=&sort=`、`/act/`、`/act/detail.html?key=`、`/solution/<标识>.html`、
`/news.html?category=&page=`、`/news/<id>.html`、`/help/`、`/help/<id>.html`（知识库 `kb_articles`）、`/about.html`。
筛选、排序、翻页都是查询参数、服务端渲染，不依赖脚本。没有路由认领的页面地址由 `webassets` 的兜底交给官网样式的 404。

**2.5 新增的 block_key**（scope=home，payload 形状见 `storefront_blocks.go` 里的类型）：
`notice`、`features`、`nodes`、`testimonials`、`certs`、`os_images`、`guarantees`、`help_cards`、`faqs`、
`footer_columns`、`friend_links`、`qrcodes`、`about_values`、`about_timeline`。
后台界面是「首页装修 → 更多栏目」，前端按 `block-schemas.ts` 的字段定义生成表单——加一个栏目 = 后端加一个 case + 前端加一段定义。

**2.6 新增 `home_copy`**（单个对象，官网几处原来写死的固定文字）：首页「热门产品」副标题 `products_sub`、
产品列表页头 `products_hero`（可写 `{n}` 代表在售数）、控制台能力区 `console_hidden` / `console_title` / `console_desc` /
`console_points`（一行一条，最多 8 行）、上云步骤区 `steps_hidden` / `steps_title` / `steps_desc` / `step1_title`…`step4_desc`、
关于我们留言框占位 `lead_placeholder`。**字段留空 = 出厂文字，没配这一块官网一个字都不变**（关于我们留言框的出厂占位
改成了中性的「简单说说你的需求……」，不再写「10 台香港云服务器」）。人工开通的业务（托管、代办）用它关掉
「控制台能力」、把「系统自动开通」改成自己的说法。字数上限和出厂文字见 `storefront_blocks.go` 的 `homeCopyBlock`
与 `internal/storefront/data.go` 的 `Copy`。

**商品卡起价**：官网卡片、分类「¥xx 起」、首屏价格和控制台目录、独立商店卡片同一口径（`pricing_service.EntryPrices`）：
各启用、带周期的方案里取「基础价 + 每个计价项最便宜一档 + 必选的随周期附加项」最小的那个，和选购页默认合计对得上；
没有带周期方案的商品退回最低基础价。

**分类说明多行**：「首页装修 → 官网商品」里分类的说明第一行是一句话说明，第二行起每行一条要点（最多 3 条，官网分类介绍卡上显示）；
控制台目录接口 `/api/v1/catalog/overview` 的 `tagline` 只给第一行。

**分类看不见的商品不上目录**（2.6.0.0 跟进 #14）：分类被删、停用或上级分类停用后，它下面的商品不再出现在买家侧的商品目录里——
控制台目录 `/api/v1/catalog/overview`（控制台 / 访客选购、概览页推荐、经典版选购）、公开商品列表 `/api/v1/products`（独立商店）、
官网商品投影（热门推荐、核心产品、分类区、最新产品、活动页 `/api/v1/site/products?ids=`，运营按编号勾的也一样；
白名单里的分类自己启用但上级停用的整组不展示）。口径同下单拦截（`product_service.CategoryHidden`），上级被删的按一级算，
SQL 条件是 `repo.BuyerVisibleProductCond`。后台商品列表（代客下单选商品）不受影响；`GET /api/v1/products/:id` 商品详情照常返回（升降配要读）。
商业版另外两处同样过滤：开放接口 `GET /api/open/v1/products`（和 `/api/v1/products` 同一个 handler）、下游魔方的 `GET /zjmf/api/v1/product`
（按编号取详情照旧，已导入的商品不受影响）。
`activities` 的 payload 多了 `ends_at`（倒计时）；`site_solutions` 多了 `advantages`、`product_ids` 两列
（读取用 `to_jsonb(s)->'列名'`，库没迁移时得到空值而不是报错）。

**访客选购外壳**：控制台对访客（未登录）的商品目录 / 选购 / 购物车，用 `/api/v1/site/shell` 返回的页头页脚 HTML
（与官网同一份模板）替掉侧栏和顶栏，前端 `src/layout/components/guest-shell.vue` 用 Shadow DOM 隔离样式。

**本地看效果**：`SF_DUMP=/tmp/sf go test ./internal/storefront/ ./biz/handler/sitecms/ -run 'Render|Storefront'`
会把各页面写成 HTML（连同静态资源），直接用浏览器打开。带 `_Live` 的测试用当前库的真实数据，库不可用时跳过。

**类名约定**：版心容器是 `.sf-in`；滚动入场动效的状态类是 `rv` / `rv-on`（只做淡入上移，不改尺寸）。
样式变量同时定义在 `:root` 和 `:host` 上，页头页脚嵌进 Shadow DOM 也能用。

面向两类读者：接手官网内容维护的**运营**，以及要改这块代码的**开发**。

- 运营只需看「后台怎么改内容」「模板怎么换」两节。
- 开发改任何模板相关代码前，**必须先读完「模板包安全边界」**——那一节写的是能不能被拿去挂马的问题。

---

## 1. 这套东西解决什么

官网（`Smart/homepage`）原先所有内容写死在 `js/mock-data.js` 里：改一句文案要改代码、发版。现在轮播、解决方案、新闻、站点信息、各营销板块都存在数据库，后台改完官网刷新即生效。

数据流向：

```
后台「官网内容」页  ──写──>  site_* 表  ──读──>  GET /api/v1/site/bootstrap  ──>  官网首页
                                                        (公开、免登录、只返回已启用内容)
```

官网仍保留 `mock-data.js` 作为**兜底**：接口拉不到时自动回退，控制台打印一条 warn。这是有意设计——官网是对外门面，后端抖动时不能白屏。

---

## 2. 数据模型

| 表 | 装什么 | 为什么这么设计 |
|---|---|---|
| `site_configs` | 站点名称、备案号、联系方式等 | KV 结构。这类字段增删频繁、形态各异，建成列会频繁改表 |
| `site_banners` | 首页轮播 | 需要独立排序与启停，给独立表 |
| `site_solutions` | 行业解决方案 | 同上，且要按 key 被子页面引用 |
| `site_articles` | 官网新闻/公告 | 需要分页、分类、置顶、浏览量 |
| `site_blocks` | 其余所有营销板块 | **JSONB 通用块**，见下 |
| `site_templates` | 模板包 | 见「模板管理」 |

### 为什么零散板块用一张 `site_blocks`

「数据指标」「为什么选择我们」「N+31+X」「合作伙伴」「快捷入口」这些板块结构差异极大，而且**数量只会继续增加**。如果每个板块建一张表，加一个板块就要建表 + 写 repo + 写接口 + 发版。

改用 `block_key` + JSONB `payload` 后，新增板块只需插一行数据。代价是后台编辑器只能给 JSON 文本框（已在界面上提示先备份），以及后端不校验 payload 结构。

判断标准：**需要独立排序/筛选/分页的内容给独立表，纯展示的配置型内容进 `site_blocks`**。

### 现有的 block_key

（scope 都是 `home`，后台「首页装修」各页签维护）

| key | 对应官网位置 | payload 形态 |
|---|---|---|
| `nav` | 顶栏导航（所有页面） | 对象，见 §10 |
| `activities` | 顶栏「最新活动」下拉 | `{tabs:[{key,name,desc,more_link,items[]}]}` |
| `home_products` | 顶栏「产品」下拉、云服务能力区、核心产品区 | 对象，见 §8 |
| `hero_cards` | Banner 下方快捷入口 | 数组 |
| `stats` | 数据指标（默认不显示） | 数组 |
| `partners` | 合作伙伴（默认不显示） | 数组 |
| `cloud-services` / `products` / `solutions` / … | 各区块的小标/标题/副标题 | `{}`（只用 name/title/subtitle） |

除 `nav` 外后端不校验 payload；`nav` 出现在每一页顶栏上，保存时由 `biz/handler/sitecms/nav.go` 校验并规整。

---

## 3. 接口

### 公开（免登录，官网调用）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/site/bootstrap` | **首屏一次性拉全部内容** |
| GET | `/api/v1/site/articles?category=&page=&limit=` | 新闻分页 |
| GET | `/api/v1/site/articles/:id` | 新闻详情（含正文，浏览量 +1） |
| GET | `/api/v1/site/template?scope=home` | 当前启用的模板 |

`bootstrap` 把站点配置、轮播、方案、新闻、内容块、当前模板打包成一个响应。合并是有意的：首屏原先要发十来个请求，串行的 DNS/TCP/TLS 开销直接拖慢首屏，而这些数据同库、总量很小。

**公开接口一律只返回 `status=1` 的内容**，草稿不会外泄。

### 管理端（需管理员 JWT）

```
GET|PUT     /api/v1/admin/site/configs
GET|POST    /api/v1/admin/site/banners      DELETE /banners/:id
GET|POST    /api/v1/admin/site/solutions    DELETE /solutions/:id
GET|POST    /api/v1/admin/site/articles     DELETE /articles/:id
GET|POST    /api/v1/admin/site/blocks       DELETE /blocks/:id
```

新增与更新共用 POST：带 `id` 即更新，不带即新增。

---

## 4. 初始化与部署

```bash
# 1. 建表
go run ./tools/migrate/ --dsn "postgres://..."

# 2. 导入初始内容（幂等，可重复执行，不会覆盖已有内容）
psql "$DSN" -f docs/seed_site_content.sql
```

种子数据从官网原来的 `mock-data.js` 导出，保证从 mock 切到真实接口后**首页内容一模一样**，不会突然变空。

官网侧只有一处配置：`homepage/js/config.js` 里的 `API_BASE`。生产同域名部署时留空（走同源，无 CORS、无预检）；本地开发自动指向 `:8848`，且只在本机域名下生效，避免开发地址被带上线。

---

## 5. 模板管理

按**页面域**划分，四个域各自独立启用一套模板：

| scope | 页面 |
|---|---|
| `home` | 官网首页 |
| `user` | 用户中心 |
| `admin` | 管理后台 |
| `cart` | 购物车 |

### 每域只有一套生效，由数据库保证

```sql
CREATE UNIQUE INDEX uk_site_templates_active_scope
  ON site_templates (scope) WHERE is_active;
```

这是**部分唯一索引**，不是应用层的自觉约定。切换模板时若忘了先停用旧的，数据库会直接报唯一冲突，不会出现「两套模板同时生效」的脏状态。切换动作放在同一事务里（先全部停用，再启用目标），避免中途失败导致该域一套都没启用。

### 模板包格式

zip 包，根部（或单层目录内）须有 `template.json`：

```json
{
  "key": "tech-blue",
  "scope": "home",
  "name": "科技蓝",
  "version": "1.0.0",
  "author": "…",
  "description": "…",
  "entry": "index.html",
  "preview": "preview.png",
  "config": [
    { "key": "primary", "label": "主色", "type": "color", "default": "#1657e0" }
  ]
}
```

`config` 声明的字段会在后台渲染成表单，运营填的值存进 `site_templates.config.values`；字段声明本身来自模板包，后台不可改。

打包时习惯把内容放在一个文件夹里（`tech-blue/index.html`），解析时会自动剥掉这层。

---

## 6. 模板包安全边界 ⚠️

**改这块代码前必须读完本节。**

模板包里是会被浏览器执行的 HTML/JS，启用后直接对所有访客提供。也就是说，**能上传模板 = 能在站点上执行任意脚本**：窃取访客 Cookie、挂马、篡改支付引导页都做得到。

这是该功能的固有属性（WordPress 主题同理），**无法靠代码消除**，只能收敛。当前的收敛措施（全部在 `pkg/templatepkg`）：

| 防护 | 不做会怎样 |
|---|---|
| 拒绝含 `..` 的条目、绝对路径、Windows 盘符 | zip-slip：可写到目标目录外，覆盖系统二进制或 cron → **直接 RCE** |
| 拒绝符号链接条目 | 可指向 `/etc/passwd` 实现越权读取 |
| 文件类型白名单（只放行前端静态资源） | `.php`/`.jsp` 等可能被其它中间件执行 |
| 解压总量上限 + 条目数上限 | zip 炸弹写满磁盘 |
| 校验在**写盘前**完成，不合格整包拒绝 | 「部分解压」会留下半个恶意模板 |
| 资源存 `storage/templates`，与 `storage/uploads` 隔离 | 混放会让用户上传的普通附件有机会被当模板提供 → 任意文件上传升级为站点 XSS |

`Extract` 里**重复**做了一遍路径与类型判定，是刻意的纵深防御：即便将来有人改动调用顺序、跳过了 `Inspect`，写盘这一层也不会被绕过。

### 一个真实的教训

首版 `safeJoin` 用 `path.Clean("/" + name)` 归一化路径，结果 `../../../../etc/cron.d/pwned.txt` 被**静默压成** `etc/cron.d/pwned.txt` —— 虽然没逃逸出目标目录（不构成 RCE），但攻击路径被悄悄改写成了另一个合法路径，既掩盖了恶意意图，也让排查时完全看不出问题。

这是 `templatepkg_test.go` 的攻击测试发现的。现在改为**显式拒绝**：合法模板包不可能需要 `..`，遇到就响亮地失败。

> 结论：这类校验一定要写攻击测试。"看起来安全"和"被证明拒绝了攻击输入"是两回事。

### 运营侧约束

- 上传接口挂管理员 JWT，上传/启用/删除都记 `[TEMPLATE]` 日志
- 上传后**不自动启用**，避免误传的包立刻对全站生效
- 启用中的模板不可删（删了页面直接失去样式）
- `source=builtin` 的内置模板不可删，保证任何情况下都能回退

**最终建议：只上传自己或可信来源的模板包。这个功能的安全性最终取决于管理员账号的安全性。**

---

## 7. 代码位置

| 位置 | 内容 |
|---|---|
| `biz/model/entity/site_*.entity.go` | 表结构定义 |
| `biz/handler/sitecms/sitecms.go` | 公开只读接口 |
| `biz/handler/sitecms/admin.go` | 管理端 CRUD |
| `biz/handler/sitecms/products.go` | 官网商品投影（两级分类、自动选取、最新产品） |
| `biz/handler/sitecms/nav.go` | 顶栏导航的保存校验 |
| `biz/handler/sitecms/defaults.go` | 出厂配置键与出厂内容（含顶栏导航） |
| `internal/webassets/brand.go` / `nav.go` | 官网 HTML 的品牌、Logo、一级导航服务端注入 |
| homepage `assets/js/site-bind.js` | 官网按 bootstrap 绑定内容（导航下拉、产品菜单、轮播…） |
| homepage `assets/js/header.js` | 顶栏交互（可重入绑定） |
| `biz/handler/sitecms/template.go` | 模板上传/启用/配置/删除 |
| `biz/handler/sitecms/docs.go` | 文档接口（后台内嵌用） |
| `pkg/templatepkg/` | 模板包解析与**安全解压** |
| `internal/app/common_routes.go` | 路由注册 |
| `docs/seed_site_content.sql` | 初始内容 |
| eleadmin `src/views/site/content/` | 后台：官网内容 |
| eleadmin `src/views/site/design/` | 后台：首页装修（含 `components/nav-editor.vue` 顶部导航） |
| eleadmin `src/views/site/template/` | 后台：模板管理 |
| eleadmin `src/api/smart/site-cms.ts` | 后台接口层 |

---

## 8. 官网商品（顶栏「产品」菜单 / 云服务能力区 / 核心产品区）

`bootstrap.products` 由 `biz/handler/sitecms/products.go` 生成，来源是 `site_blocks` 里
`block_key='home_products'` 的配置（后台「首页装修 → 官网商品」）：

```json
{
  "limit": 4,
  "categories": [
    { "id": 166, "name": "云服务器", "tagline": "弹性可扩展的云计算服务",
      "products": [140, 141] }
  ],
  "hot": { "products": [140, 205], "feature": { "label": "推荐上云" } },
  "featured": [140, 205, 301, 302]
}
```

### 两级分类

`product_categories.parent_id` 把分类分成两级，商品可以挂在任一级。`categories[].id` 选**一级分类**，
它的二级分类与商品自动带上：

- 返回的每个分类带 `groups[]`（顶栏「产品」菜单右侧的分组）：有二级分类时每个二级分类一组
  （按 `sort_order` 升序），直接挂在一级分类下的商品单独一组、标题用一级分类名、排最前；没有二级分类时只有一组。
  更深的历史层级归到所在的二级分类那一组。
- `products[]` 是各组摊平后的结果（云服务能力区的 tab 用它）。
- `products` 留空时每组自动取 `status=1` 的前 `limit` 个；显式勾了商品就按勾选顺序全量展示、按所在分类分组。
- 分类 `status≠1`、已软删，或二级分类被停用，都不展示。
- `name`/`icon` 可选，填了就覆盖数据库里的分类名（官网想换个叫法时用）。

另有两个只读字段：`latest[]` = 展示中的分类（含子树）里按 `created_at` 最新的 4 个上架商品（「产品」菜单的「最新产品」），
`auto` = 分类是否为自动选取。「产品」菜单的热门大卡取 `hot.products`，没配时用各分类的第一个商品；
「产品动态」是 `bootstrap.articles` 的前 3 篇，与商品配置无关。

### 没配分类时：自动展示真实目录（2.3.0 起）

`categories` 为空时，自动取「已启用、且子树里有已上架商品」的一级分类，按 `sort_order` 升序最多 6 个。
之前这里返回 `null`、官网回退到模板示例 —— 结果真实访客看到的是「香港高防弹性云」
「主题云 2023 年中秋国庆放假公告」这种演示内容，比展示真实目录更像事故。

代价是：库里**启用着且有上架商品**的测试分类会出现在官网上（开发库里的 `px-cat-…` 就是这样）。
上线前把测试分类停用、测试商品下架，或者显式配置白名单。官网匿名可读的商品详情/试算接口
（`whitelistedProductIDs`）以「当前官网上展示着的商品」为准，自动选取的也算在内；
这份结果与 bootstrap 同一 TTL 缓存、同一时机失效，匿名接口不会每次都把十几条分类/商品查询跑一遍。

bootstrap 成功后官网不再保留任何模板演示商品/公告：有数据换数据，没数据的区块（热门、最新产品、产品动态）整块拿掉，
一个上架商品都没有时「产品」菜单显示「暂无上架产品」。

## 9. 首屏轮播

`site_banners` 里启用的前 3 条（官网模板只有三屏的位置）。配了几条就只显示几屏（多余的屏、左侧清单、
背景媒体一起删掉，计数改成真实条数）；一条都没启用时保持模板自带的三屏。配了轮播时模板里的演示内容
一律不留：小标只留角标（没填角标整行不显示）、描述/按钮留空就不显示、模板的次按钮（「了解云服务器 ↗」）去掉。
标题同时认 `<h1>`（第一屏）和 `<h2>`（后两屏）。

## 10. 顶栏导航（block_key = nav）

官网 21 个页面的顶栏是同一份标记，由这一个内容块驱动。payload（结构定义在 `internal/webassets/nav.go` 的 `NavConfig`）：

```json
{
  "items": [
    { "key": "activities", "label": "最新活动", "badge": "HOT", "menu": "activities" },
    { "key": "products", "label": "产品", "menu": "products" },
    { "key": "solutions", "label": "解决方案", "menu": "groups",
      "all_text": "全部解决方案", "all_link": "/solution/index.html",
      "summary_title": "让技术落到业务现场", "summary_desc": "…",
      "groups": [
        { "title": "行业解决方案", "desc": "…", "more_text": "探索全部方案", "more_link": "/solution/index.html#industry",
          "style": "list",
          "links": [ { "title": "金融云", "desc": "…", "link": "/solution/finance.html", "badge": "银行 · 证券 · 保险" } ] }
      ] },
    { "key": "infrastructure", "label": "基础设施", "menu": "none", "link": "/#infrastructure",
      "new_window": false, "hidden": false }
  ],
  "search_keywords": ["云服务器", "对象存储"],
  "docs": { "label": "文档", "link": "/news.html" },
  "console": { "label": "控制台", "link": "/console/" }
}
```

- `menu`：`none`（点了跳 `link`）/ `products`（模板现成的「产品」面板，内容见 §8）/ `activities`（「最新活动」面板）/
  `groups`（自定义链接分组：每项生成一个桌面下拉面板 + 一个手机端子面板）。
- `groups[].style`：`list` 图文列表，`badge` 显示为卡片底部的灰色标签行；`icon` 图标卡片，`badge` 是左上角的图标字，
  没填 `badge` 的链接排成底部横幅（模板「快速入门」那条）。
- `key` 是 `[a-z][a-z0-9_-]*`，自定义分组的面板按它关联；`products`/`activities`/`root` 留给内置面板。
  出厂 key 沿用模板的 `data-menu`，子页（如解决方案详情页）靠它把当前栏目高亮还回去。
- 存 `hidden` 而不是 `visible`：漏写字段的数据默认显示。
- 保存校验（`nav.go`）：链接只放行 http(s)、站内路径、#锚点（与 `htmlsan.SafeLink` 同规则）；最多 12 项、
  每项 6 个分组、每组 12 条链接、10 个搜索热词；至少显示一项。

出厂数据（`defaults.go` 的 `defaultNavPayload`）就是模板原来写死的那一套，老库升级上来会补种这一行，
运营不改官网就一个字都不变。

### 为什么一级导航在服务端画

一级导航在首屏直接可见。只靠 `site-bind.js` 拉完 bootstrap 再换，改过导航的站点每次打开都会先闪一下模板文案。
所以 `internal/webassets/brand.go` 在吐 HTML 时就按配置画好**一级导航（桌面 + 手机抽屉根列表）和右侧文档/控制台链接**
（`sitecms.SiteConfigs` 把 nav 块的 payload 以 `block.nav` 键一并交给 webassets，跟品牌注入同一个 60 秒缓存、同一个失效时机）。
`site-bind.js` 的 `bindNav` 拿到 bootstrap 后按同一份配置再画一遍——两边输出的标记一致，所以看不出变化，
同时兜住本地开发（vite 直出、没有服务端注入）的情况。下拉面板首屏是收起的，只由 `bindNav` 生成，不存在闪动问题。
**改一级导航的标记时 `nav.go` 和 `site-bind.js` 两边要一起改**，链接放行规则也要两边一致（`navHref`）。

`header.js` 的菜单触发器、下拉面板、手机抽屉都改成了可重入绑定 / 事件委托，节点被整体换掉后调用
`XYHeader.rebind()` 即可；搜索热词通过 `XYHeader.setHotKeywords()`（或 `window.__xyHotKeywords`）设置。

## 11. 站点 Logo 与「Logo 已包含站名」

`site.logo` 配了图片时，官网顶栏 `.brand` / 页脚 `.footer-brand` 的内置云朵 SVG 换成 `<img>`（服务端 `brand.go` 的
`renderLogo` 首屏就换好，`site-bind.js` 的 `bindSite` 输出同样结构）。`site.logo_only`（布尔，默认 `false`，
后台「站点信息 › Logo 已包含站名（隐藏文字）」）打开时，文字站名 `<span data-site-name>` 加 `hidden` 只显示图片，
链接的 `aria-label` 与图片 `alt` 仍是站名；控制台左上角同理（`siteBrand.logoOnly`，不渲染 `logoTitle` 插槽），
登录页也读这个开关。没配 Logo 时开关不生效。控制台的 Logo 按原始比例显示、限制在 160×32 以内
（覆盖了组件库把 Logo 固定成 30×30 的默认样式），侧栏折叠时等比缩小。

## 12. 已知缺口

- **模板只管资源，不管数据**。当前模板包提供 HTML/CSS/JS，页面数据仍由 CMS 提供；模板若要自带数据结构，需要另设约定。
- **云服务能力区 / 核心产品区**：仍沿用 §8 的数据，没配「核心产品」时保留模板示例卡片。
