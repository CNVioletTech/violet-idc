# 独立商店模板（scope = shop）

商店本身是一个**模板包**：一整套纯静态的 HTML/CSS/JS，直接调用平台已有的用户端
API 完成浏览、选配、下单、支付。换商店 = 换一个 zip，后端一行不用改。

- 入口：`GET /shop` → 302 到当前启用商店模板的 `entry_file`
  （未启用任何商店模板时返回一页「商店暂未开放」提示，不是 404）
- 资源：`/templates/shop/<key>/<文件>`（后台上传的包解压到 `<模板根目录>/shop/<key>/`）
- 出厂模板：`internal/builtintpl/assets/shop/default/`，随二进制 `go:embed`，
  启动时释放并登记；该 scope 没有启用中的模板时自动启用它

后台「官网管理 → 模板管理 → 独立商店」上传/切换/配置，与首页、用户中心等其它
页面域完全一致。一个 scope 同时只有一套启用中的模板（数据库部分唯一索引强制）。

## 模板包结构

```
shop-mytheme.zip
├── template.json      # 清单，必需
├── index.html         # entry 指向的入口
├── product.html  cart.html  orders.html  login.html
├── shop.css  shop.js
└── preview.png        # 可选，后台列表预览图
```

`template.json`：

```json
{
  "key": "mytheme",
  "scope": "shop",
  "name": "我的商店主题",
  "version": "1.0.0",
  "author": "…",
  "description": "…",
  "entry": "index.html",
  "preview": "preview.png",
  "config": [
    { "key": "brand_name", "label": "商店名称", "type": "text", "default": "紫薇 IDC 业务管理系统" },
    { "key": "primary_color", "label": "主色", "type": "color", "default": "#2f54eb" }
  ]
}
```

`config` 声明的项会在后台渲染成表单，管理员填的值通过
`GET /api/v1/site/template?scope=shop` 的 `config.values` 回给模板自己读取
（无需登录）。升级模板包时 `fields` 跟着新包更新，管理员已填的 `values` 保留。

包体校验规则（大小、文件类型白名单、zip-slip、软链接、条目数上限）见
`pkg/templatepkg`——**模板里的 JS 会在站点上执行**，上传入口只对管理员开放。

## 模板可以调用的接口

统一前缀 `/api/v1`，业务错误走 HTTP 200 + `code`/`success`/`message` 信封。
用户令牌用 `Authorization: Bearer <token>`，出厂模板存在 `localStorage.smart_shop_token`。

| 用途 | 接口 | 是否要登录 |
|------|------|-----------|
| 商店配置（品牌/主色/自定义项） | `GET /site/template?scope=shop` | 否 |
| 注册 / 登录（返回 `token`） | `POST /auth/register` `POST /auth/login` | 否 |
| 登录页配置 / 人机验证 / 邮件短信验证码 / 验证码登录 | `GET /auth/options` `GET /auth/captcha` `POST /auth/send-code` `POST /auth/login/code`（见 docs/auth-login-register.md；后台开启验证码后登录注册请求必须带 `captcha_*` 字段） | 否 |
| 商品分类（侧边栏用，见下方「商品分类」） | `GET /product-categories` | 否 |
| 商品列表（`page`/`limit`/`name`/`category_id`；`category_id` 含子分类） | `GET /products` | **是** |
| 商品详情（含 `spec_templates`、`pricing_plans`） | `GET /products/:id` | **是** |
| 可选镜像 | `GET /products/:id/images` | **是** |
| 实时计价 | `POST /pricing/calculate` | **是** |
| 购物车增删查、结算 | `GET/POST /cart`、`DELETE /cart/:id`、`POST /cart/checkout` | 是 |
| 直接下单 | `POST /orders` | 是 |
| 订单列表 / 支付 / 取消 | `GET /orders`、`POST /orders/:id/pay`、`POST /orders/:id/cancel` | 是 |
| 可用支付方式 | `GET /payment-methods` | 是 |

> **商品与计价接口都要登录**（之前这份文档写成"否"，与代码不符）。
> 这是有意为之，不是漏挂中间件：`/products*` 返回的是**完整商品表**——
> 包含内部/测试商品、全部规格模板与计价方案，匿名可读等于把整份价目表和
> 商品规划公开出去；`/pricing/calculate` 同理，匿名试算会把全部计价方案
> 连同会员/代理折扣一起摊开。判定写在 `biz/router/product/middleware.go` 与
> `biz/router/pricing/middleware.go` 的中间件注释里。
>
> 因此这套商店模板**整体是登录后的自助下单区，不是公开宣传页**。出厂模板
> `shop.js` 的 `gate()` 直接落实这一点：除 `login.html` 外只要没有票据就跳登录页，
> 匿名下压根不会去请求商品接口。自己写模板时照此处理，别指望匿名能拉到商品列表。
>
> 需要一个真正匿名可看的橱窗时，用官网侧的白名单投影
> `GET /api/v1/site/bootstrap`——那是专门挑出来给匿名看的商品子集，
> 不要为此把 `/products` 改成匿名可读。

### 商品分类（最多两级）

`GET /product-categories` 返回**扁平列表**，按树的先序排好：一级分类后面紧跟它的子分类，
同级按后台排序（数字越小越靠前）。只返回子树里有上架商品的启用分类；停用的一级分类连同
子分类一起不返回。每项字段：

| 字段 | 说明 |
|------|------|
| `id` / `name` | 分类 |
| `count` | 子树口径的上架商品数：自身 + 启用子分类里的商品 |
| `parent_id` | 上级分类 id，`0` 为一级 |
| `badge` | 角标短文案（如「不限流」），可能为空 |
| `icon` | 图标图片地址（后台上传，如地区旗帜），可能为空 |
| `description` | 一句话介绍，适合放在列表标题下当副标题，可能为空 |
| `code` | 分类编码 |

`GET /products?category_id=` 选一级分类时包含它所有（启用）子分类的商品，与上面的 `count` 对得上。
子分类有货、自身没有直属商品的一级分类也会出现在列表里——把它当分组标题用即可。

只认 `id` / `name` / `count` 的老模板不用改：拿到的仍是一张能直接平铺的列表，
点一级分类看到的是整组商品。出厂模板 `index.html` 的 `renderCats` 是两级渲染的参考写法。

关键字段：

- `billing_cycle`：`1` 月付 / `2` 季付 / `3` 半年付 / `4` 年付 / `5` 小时计费
- `specs`：键取自商品详情的 `spec_templates[].code`，**不要写死 cpu/memory_gb**
  ——不同商品的规格项完全不同（带宽包可能只有 `mbps`）
- `POST /orders` 的响应不含订单号，下单后到 `GET /orders` 取最新一单
- `POST /orders/:id/pay` 返回 `pay_status=paid`（余额已扣）、`pay_url`
  （跳网关）或 `instructions`（对公转账等人工方式），三选一都要处理

### 未登录的判定

用户身份缺失走的是业务码而不是 HTTP 401：购物车 `66790`、订单 `60750`。
只认 401 会把「没登录」显示成一条普通报错，用户点不到登录入口——
出厂模板 `shop.js` 里的 `AUTH_CODES` 就是干这个的。

## 本地验证

```bash
go run .                                   # 启动即安装内置商店模板
curl -i localhost:3002/shop                # 302 → /templates/shop/default/index.html
go test ./internal/builtintpl/             # 清单自洽 + 重装清目录
```
