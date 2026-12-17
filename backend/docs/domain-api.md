# 域名业务接口（v1）

> 前端照这份写页面。实现：路由 `internal/app/domain_module.go`，handler `biz/handler/domain`，
> 业务 `biz/service/domain_service`；购物车非商品行 `biz/service/cart_service/ext_lines.go`。
> 上游注册商插件的写法见 `docs/registrar-plugin.md`。

## 0. 通用约定

- 统一回包：`{"code": 10000, "success": true, "message": "操作成功", "data": …}`。
  **业务成功一律 `code = 10000`**（购物车相关接口沿用购物车的成功码 `66700`），失败是下面的错误码，HTTP 恒 200；
  只有未登录 / 令牌失效回 HTTP 401。
- 失败时 `message` 可能带具体原因（「…：example.com 已被注册，请从购物车删除」），直接展示即可。
  带了原因的失败，`data.error` 也是这句原因。
- 分页列表：`?page=1&limit=20`，回 `data = {"list": [...], "count": 总数}`。`limit` 最大 200。
- 金额：字符串，两位小数，人民币（本位币 CNY）。
- 时间：`"2006-01-02 15:04:05"`（服务器时区），没有值是 `null`。
- 域名：一律小写；中文域名同时给 `name`（punycode，如 `xn--fsqu00a.xn--fiqs8s`）和 `unicode_name`（`例子.中国`），**展示用 `unicode_name`**。
- 鉴权：
  - 访客接口：可不登录（带了用户令牌就按登录用户算）。
  - 客户端接口：用户 JWT（与现有控制台同一套），租户由后端解析。
  - 管理端接口：管理员 JWT；权限点按路径推导（`tools/seed/seedmenu/domain.go` 已登记），超管全放行。

### 0.1 产品线是否可用

域名是系统自带的固定产品线，**启用了注册商插件、且有在售后缀**才可用。前端据此决定菜单、入口、购买页显不显示。

| 方法 | 路径 | 鉴权 |
|---|---|---|
| GET | `/api/v1/product-lines` | 访客 |
| GET | `/api/v1/domain/availability` | 访客 |

`/api/v1/product-lines` 是新控制台的统一产品线接口（完整说明见 `docs/console-api-2026-12.md` 第 6 节）：
资源类型线（云服务器、物理机、证书…）和固定线（域名、以后的企业邮箱）都在里面，用 `type` 区分。
域名这一行（`type=fixed`）的 `key` / `title` / `available` / `reason` / `detail` 与本节早先的格式一致，
另外多了名称、图标、排序、面板种类和数量（登录客户的域名数）：

```json
{"list": [
  {"key": "rt-12", "type": "resource_type", "name": "云服务器", "title": "云服务器", "available": true, "...": "..."},
  {"key": "domain", "type": "fixed", "name": "域名", "title": "域名",
   "icon": {"type": "builtin", "value": "icons-product-3"}, "kind": "domain", "sort_order": 100,
   "visible": true, "available": true, "instance_count": 5,
   "detail": {"available": true, "suffix_count": 7,
              "features": {"transfer": true, "redeem": true, "change_contact": true, "transfer_out": true, "dns": true},
              "test_mode": true}}
]}
```

管理员在后台「产品线」把域名隐藏后，这一行不再返回（`/api/v1/domain/availability` 不受影响）。

`/api/v1/domain/availability` 直接返回上面的 `detail`：

| 字段 | 说明 |
|---|---|
| `available` | 能不能用 |
| `reason` | 不可用的原因（给管理员看，如「没有已启用的注册商插件」「还没有在售的域名后缀」） |
| `suffix_count` | 在售后缀数 |
| `features` | 已启用注册商的能力**并集**（某个域名具体支持什么，看域名详情里的 `features`） |
| `test_mode` | 当前只有测试用注册商 `registrar_mock`：可以在页面上标「测试环境」 |

---

## 1. 访客接口（可不登录）

### 1.1 在售后缀与价格

`GET /api/v1/domain/suffixes`（`?include_test=1`：非生产环境带上上游测试后缀，如 `.test`）

```json
{"list": [
  {"suffix": ".com",
   "prices": {"register": "66.00", "register_original": "66.00", "renew": "82.80", "transfer": "78.00",
              "redeem": "216.00", "promo_active": false, "currency": "CNY"},
   "min_years": 1, "max_years": 10, "transfer": true}
]}
```

| 字段 | 说明 |
|---|---|
| `prices.register` | **首年**注册价（特惠期内就是特惠价） |
| `prices.register_original` | 不含特惠的首年价（特惠时画删除线用） |
| `prices.renew` | 续费价 / 年（第 2 年起、以及之后续费都按它） |
| `prices.transfer` | 转入价（含续费 1 年） |
| `prices.redeem` | 赎回价（一次的总价） |
| `prices.promo_active` / `promo_ends_at` | 是否特惠中 / 特惠截止时间 |
| `min_years` / `max_years` | 可注册年限 |
| `transfer` | 是否支持转入 |
| `is_test` | 上游测试后缀（只在 `include_test=1` 时出现） |

价格口径：`注册 N 年 = 首年价 + 续费价 × (N-1)`；`续费 N 年 = 续费价 × N`；转入、赎回各一口价。

### 1.2 查询（单个 / 批量）

`POST /api/v1/domain/check`

两种问法，可以同时给：

```json
{"keyword": "example", "suffixes": [".com", ".net", ".cn"]}
{"names": ["example.com", "例子.中国\nfoo.net, bar.top"]}
```

- `keyword` 不带后缀时与 `suffixes` 组合；`keyword` 本身就是完整域名（`example.com`）时直接查它。
- `names` 每一项里可以用换行、逗号、空格分隔多个（批量查询框原样传）。
- 一次最多 **50** 个，超了回 `72004`。
- 人机验证字段（与登录同一套，见 1.3）：`captcha_id` + `captcha_code`（图形 / 点选题），或 `captcha_token`（极验、Turnstile 这类控件）。
- `query_pass`：之前过验证时拿到的通行证。

返回：

```json
{"list": [
  {"input": "example.com", "name": "example.com", "unicode_name": "example.com", "suffix": ".com",
   "status": "available",
   "prices": {"register": "66.00", "register_original": "66.00", "renew": "82.80", "transfer": "78.00",
              "redeem": "216.00", "promo_active": false, "currency": "CNY"},
   "min_years": 1, "max_years": 10},
  {"input": "taken.com", "name": "taken.com", "unicode_name": "taken.com", "suffix": ".com",
   "status": "registered", "reason": "已被注册"}
],
 "query_pass": "9f1c…", "query_pass_expires_in": 1800}
```

`status` 枚举（只有 `available` 带 `prices`、能加车）：

| status | 说明 |
|---|---|
| `available` | 可注册 |
| `registered` | 已被注册 |
| `owned` | 已在本平台（有效记录或注册中） |
| `premium` | 溢价域名，暂不支持在线购买 |
| `reserved` | 保留域名 |
| `unsupported` | 后缀暂不支持 / 停售 |
| `invalid` | 格式不对（含 `www.example.com` 这种多段主体） |
| `error` | 上游查询失败，可以稍后重试 |

结果在服务端缓存 60 秒。

### 1.3 防刷：限频与人机验证

- 限频：访客按 IP 每分钟约 20 次（突发 10），登录用户按租户每分钟约 60 次（突发 30）。超了回 `72006`。
- 人机验证：**访客必须过**；登录用户 10 分钟内查询超过后台设置的次数（默认 60）后要过。
- 需要验证时回：

```json
{"code": 72005, "success": false, "message": "请先完成人机验证",
 "data": {"captcha": {"provider": "smart_captcha", "mode": "challenge", "params": {}}}}
```

  前端按 `mode` 渲染现有的人机验证组件：`challenge` 模式先 `GET /api/v1/auth/captcha` 拿题（`id`、`image`…），
  用户作答后把 `captcha_id` + `captcha_code` 随查询请求一起发；`widget` 模式把控件给的 token 作为 `captcha_token` 发。
- 过了验证，回包里会有 `query_pass`（30 分钟、同一 IP、最多 300 次）。之后的查询带上 `query_pass` 就不用再弹验证码；
  过期或换了网络会再回 `72005`，重新验证即可。

### 1.4 访客购物车

访客的车放在浏览器本地（沿用现有 `guest-cart.ts` 的做法），**结算时再登录**。
登录后把本地的域名行用 `POST /api/v1/cart/ext`（2.1）一次推到服务端，再清掉本地。
本地展示价格用 1.1 / 1.2 拿到的价格；以服务端结算为准。

---

## 2. 统一购物车里的域名行（登录）

购物车同时装商品行和「非商品行」（域名、以后的企业邮箱…），一起结算成**一张订单**。

### 2.1 加车 / 改行 / 删行

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/cart/ext` | 通用加车（单条或批量） |
| PUT | `/api/v1/cart/ext/:id` | 改一行（如改年限），body 是要改的 payload 字段 |
| DELETE | `/api/v1/cart/ext/:id` | 删一行 |
| POST | `/api/v1/domain/cart` | 域名专用的批量加车（与上面等价，少写 kind） |
| POST | `/api/v1/domain/transfer` | 转入：批量加「域名 + 转移码」进购物车 |
| DELETE | `/api/v1/cart` | 清空购物车（商品行与域名行一起清） |

通用加车：

```json
{"kind": "domain", "payload": {"name": "example.com", "years": 2}}
{"items": [
  {"kind": "domain", "payload": {"name": "example.com", "years": 1, "action": "register"}},
  {"kind": "domain", "payload": {"name": "example.net", "action": "transfer", "auth_code": "Ab12-xyz"}}
]}
```

域名专用：

```json
POST /api/v1/domain/cart      {"items": [{"name": "example.com", "years": 1}, {"name": "example.cn", "years": 3}]}
POST /api/v1/domain/transfer  {"items": [{"name": "example.net", "auth_code": "Ab12-xyz"}]}
```

回 `code = 66700`，`data = {"ids": [12, 13]}`。

payload 字段：

| 字段 | 说明 |
|---|---|
| `name` | 域名（中文域名也行） |
| `action` | `register`（默认）/ `transfer` |
| `years` | 注册年限，1–10，按后缀的 `min_years`–`max_years`；转入固定 1（附带续费 1 年） |
| `auth_code` | 转入必填 |

规则：

- 同一个域名再加一次 = 覆盖原行（比如改了年限），不会出现两行。
- 批量里有一条不合格整批都不加，错误码与原因指向那一条（如 `72041`：「example.net 缺少转移码」）。
- 平台上已有的域名 / 本人已有待支付或处理中的订单 → `72042`。

改年限：`PUT /api/v1/cart/ext/12 {"years": 3}`。

### 2.2 购物车列表

`GET /api/v1/cart`（原有接口，多了 `ext_list`）：

```json
{"list": [ …商品行，原样… ],
 "ext_list": [
   {"id": 12, "kind": "domain", "title": "example.com", "subtitle": "注册 · 2 年",
    "payload": {"name": "example.com", "unicode_name": "example.com", "suffix": ".com", "years": 2,
                "action": "register", "has_auth_code": false},
    "amount": "148.80",
    "extra": {"prices": {"register": "66.00", "register_original": "66.00", "renew": "82.80", "transfer": "78.00",
                         "redeem": "216.00", "promo_active": false, "currency": "CNY"},
              "min_years": 1, "max_years": 10, "registrar": "registrar_mock", "is_test": false}},
   {"id": 13, "kind": "domain", "title": "taken-now.com", "subtitle": "注册 · 1 年", "payload": {…},
    "amount": "0.00", "unavailable": true, "reason": "taken-now.com 已在平台上"}
 ],
 "total": "148.80", "product_total": "0.00", "ext_total": "148.80", "count": 2}
```

- `total` = 整车应付（商品 + 域名，不含不可结算的行），`product_total` / `ext_total` 分开给。
- `unavailable` 的行金额为 0、不计入合计，`reason` 写明原因（停售、已被注册、缺转移码…），前端标灰并提示删除。
- 转移码不回显，只给 `has_auth_code`。
- `extra.prices` 是年限下拉要用的单价：首年 `register` + 每年 `renew`。

### 2.3 结算（域名设置一单共用一份）

`POST /api/v1/cart/checkout`（原有接口，多了 `ext_settings`）

```json
{"coupon_code": "",
 "ext_settings": {
   "domain": {"contact_id": 12, "dns_mode": "default", "name_servers": [], "auto_renew": true}
 }}
```

| 字段 | 说明 |
|---|---|
| `contact_id` | 持有人信息模板。必须在**这一单所有域名的注册商**都审核通过 |
| `dns_mode` | `default`（注册商默认 DNS）/ `custom`（自定义） |
| `name_servers` | `custom` 时 2–8 个主机名（`ns1.example.com`） |
| `auto_renew` | 到期前自动续费 1 年（从余额扣款） |

成功回 `code = 66700`：

```json
{"order_id": 401, "order_no": "C17957693384799025874", "payable_amount": "214.80", "amount": "214.80",
 "total_amount": "214.80", "discount_amount": "0.00", "coupon_base": "0.00", "item_count": 0, "ext_count": 2}
```

拿 `order_id` 走现有支付：`POST /api/v1/orders/:id/pay {"pay_method": "balance"}`（或 `alipay`、`balance+alipay` 组合支付）。

**拦截（行都留在车里，前端按码提示）：**

| code | 场景 | 前端 |
|---|---|---|
| `72020` | 没有任何在这些注册商审核通过的模板 | 提示「先建信息模板并完成实名」，给去建模板的入口 |
| `72028` | 有可用模板但没选 | 提示选择持有人 |
| `72021` | 所选模板在某注册商没通过（message 带注册商与状态） | 提示换模板或等审核 |
| `72022` | 模板不存在 | — |
| `72040` | 自定义 DNS 不合法（2–8 个） | 表单校验 |
| `72008` | 加车后被别人抢注了（message 列出域名） | 提示从车里删除 |
| `72042` / `72003` / `72044` / `72041` | 已在平台上 / 后缀停售 / 未定价 / 缺转移码 | — |
| `60730` 等优惠券码 | 券不适用（见 2.4） | — |

### 2.4 优惠券

- 域名行**默认不享受优惠券**。券模板的适用范围勾了「域名」才适用。
- 管理端券模板（现有接口 `POST/PUT /api/v1/admin/coupon-templates`）在 `extra` 里加：

```json
{"extra": {"ext_scopes": ["domain"], "ext_only": false}}
```

| 键 | 说明 |
|---|---|
| `ext_scopes` | 券也适用于这些非商品业务。`["domain"]` = 适用于域名 |
| `ext_only` | `true` = 券**只**用于所选业务，商品行不参与（只在勾了业务时生效） |

  注意：修改模板时 `extra` 是整个覆盖的（code / 币种 / 描述 / 封顶这些保留键后端会再补上），前端要把原 `extra` 带全。
- 一张券作用于整单：抵扣基数 = 适用行的金额之和，抵扣额按金额比例**分摊到各适用行**；域名行失败退款按它分摊后的实付退。

---

## 3. 订单、履约与状态

### 3.1 流程

```
结算 → 订单（待支付）→ 付款 → 每个域名各建一个上游任务 → 逐个提交注册商 → 轮询到出结果
                                      成功：域名生效
                                      失败：这一个自动退回余额（refunded）
                                      上游余额不足：挂起（suspended），不退款，管理员给上游充值后一键重试
```

订单的 `orders.status` 不变（付了就是已支付）；域名部分的履约状态在 `fulfillment`：

| fulfillment | 说明 |
|---|---|
| 空 | 还没付款 |
| `processing` | 处理中 |
| `done` | 全部成功 |
| `partial` | **部分完成**：有的成功、有的失败（失败的已退款） |
| `failed` | 全部失败（已退款） |
| `suspended` | 有挂起的行，等管理员处理 |

通用订单列表（`GET /api/v1/orders`）里，纯域名订单的商品名显示为「域名注册 example.com 等 2 个」。

一张订单里同时有域名和企业邮箱时，`fulfillment` 是两者合起来的状态（各业务的分项在 `orders.extra.fulfillment_parts`，合并规则见 `biz/service/order_service/ext_fulfillment.go`）。

### 3.2 域名订单

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/domain/orders` | 我的域名订单行，筛选 `order_id`、`status`、`action`、`keyword`（域名 / 订单号） |
| GET | `/api/v1/domain/orders/:order_id` | 一张订单的域名部分（含履约状态） |

`GET /api/v1/domain/orders/401`：

```json
{"order_id": 401, "order_no": "C17957693384799025874", "order_status": 1, "payable_amount": "214.80",
 "paid_at": "2026-11-27 16:48:58", "fulfillment": "partial",
 "items": [
   {"id": 53, "order_id": 401, "tenant_id": 902, "domain_id": 41, "name": "example.com", "unicode_name": "example.com",
    "suffix": ".com", "registrar": "registrar_mock", "action": "register", "years": 2,
    "amount": "148.80", "discount": "0.00", "paid_amount": "148.80", "status": "success",
    "refund_amount": "0.00", "refund_no": "", "fail_reason": "",
    "order_no": "C17957693384799025874", "order_status": 1,
    "contact_id": 41, "dns_mode": "default", "name_servers": [], "auto_renew": true,
    "task": {"id": 57, "task_no": "DT17957693385404397c9", "status": "success", "upstream_task_id": "MOCK-000002",
             "fail_code": "", "last_error": "", "submit_seq": 1},
    "created_at": "2026-11-27 16:48:58", "updated_at": "2026-11-27 16:48:58"},
   {"id": 54, "name": "fail-demo.com", "status": "refunded", "paid_amount": "66.00", "refund_amount": "66.00",
    "refund_no": "RF…", "fail_reason": "域名已被注册（上游拒绝注册）", "…": "…"}
 ]}
```

订单行 `status`：

| status | 说明 |
|---|---|
| `unpaid` | 订单未付款 |
| `cancelled` | 订单已取消 / 关闭（只在接口里这么展示） |
| `queued` | 已付款，等提交上游 |
| `processing` | 已提交上游，处理中 |
| `success` | 成功 |
| `failed` | 失败（退款未能自动完成时停在这里，`fail_reason` 里有说明，客服处理） |
| `refunded` | 失败且已退回余额（`refund_amount`、`refund_no`） |
| `suspended` | 挂起：上游余额不足 / 长时间无结果，等管理员 |

`action`：`register` 注册 / `renew` 续费 / `transfer` 转入 / `redeem` 赎回。

---

## 4. 我的域名（登录）

### 4.1 列表、详情、总览、搜索

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/domain/overview` | 总览数字 |
| GET | `/api/v1/domains` | 列表 |
| GET | `/api/v1/domains/:id` | 详情 |
| GET | `/api/v1/domain/search?keyword=&limit=` | 按关键词搜本人的域名（最多 20 条，给顶栏搜索用） |

列表筛选：`keyword`、`status`（见 4.2；`expiring` = 30 天内到期；不传 = 除注册失败外全部）、
`expiring_days`（N 天内到期）、`auto_renew`（`1`/`0`）、`suffix`、`order_by`（`expires_at` 默认 / `created_at` / `name`）、`page`、`limit`。

域名对象（列表与详情同一个形状）：

```json
{"id": 41, "tenant_id": 902, "name": "example.com", "unicode_name": "example.com", "suffix": ".com",
 "registrar": "registrar_mock", "registrar_title": "测试注册商（仅开发测试）",
 "contact_id": 41, "contact_owner": "张三",
 "status": "active", "source": "register",
 "registered_at": "2026-11-27 16:48:58", "expires_at": "2027-11-27 16:48:58", "days_left": 364,
 "auto_renew": false, "dns_mode": "default", "name_servers": ["ns1.example.net", "ns2.example.net"],
 "locked": true, "upstream_status": "ok", "last_synced_at": "2026-11-27 16:48:58",
 "features": {"transfer": true, "redeem": true, "change_contact": true, "transfer_out": true, "dns": true},
 "busy_actions": [], "renew_price": "82.80",
 "created_at": "2026-11-27 16:48:58", "updated_at": "2026-11-27 16:48:58"}
```

| 字段 | 说明 |
|---|---|
| `days_left` | 距到期天数（过期为负），未生效为 `null` |
| `features` | 该域名所在注册商支持的功能。**`dns=false` 时不显示「解析记录」**；`change_contact` 过户、`transfer_out` 转移码与锁定、`redeem` 赎回同理 |
| `busy_actions` | 正在处理中的操作（如 `["nameservers"]`），对应按钮置灰 |
| `renew_price` | 续费价 / 年（注册商停用或未定价时没有这个字段） |
| `redeem_price` | 赎回价（只在赎回期出现） |
| `source` | `register` / `transfer` |
| `upstream_status` | 注册商原始状态（ok / clientHold / redemptionPeriod …），展示用 |

总览：

```json
{"total": 1, "active": 1, "expiring_30": 0, "expired": 0, "redemption": 0, "pending": 0,
 "auto_renew": 0, "tasks_active": 0, "contacts": 1, "contacts_approved": 1}
```

### 4.2 域名状态

| status | 说明 | 能做什么 |
|---|---|---|
| `pending` | 已付款，注册中 | 等 |
| `transferring` | 转入中 | 等 |
| `active` | 正常 | 续费、改 DNS、解析、过户、转移码/锁、自动续费 |
| `expired` | 已过期，在续费期内 | 续费（同 active） |
| `redemption` | 赎回期 | 只能赎回 |
| `failed` | 注册 / 转入失败（已退款） | 默认不出现在列表里 |
| `deleted` | 过了赎回期 / 已转出 | 只读 |

过期 → 赎回期 → 删除的天数以注册商同步为准，本地按后台设置（默认续费期 30 天、赎回期 30 天）推算兜底。

### 4.3 续费（单个 / 批量）

`POST /api/v1/domain/renew`

```json
{"ids": [41, 42], "years": 1, "coupon_code": ""}
```

回（`code = 10000`）：

```json
{"order_id": 402, "order_no": "D1795769338512002345", "total_amount": "165.60", "discount_amount": "0.00",
 "payable_amount": "165.60", "item_count": 2}
```

然后走 `POST /api/v1/orders/:id/pay`。规则：

- 状态 `active` / `expired` 才能续费；赎回期回 `72061`（提示走赎回）。
- 已有待支付或处理中的续费 → `72064`。
- 年限按后缀范围；续费后到期时间不能超过 10 年 → `72009`。
- 后缀停售了也能续费（只要注册商还在、有价格）。

### 4.4 自动续费（单个 / 批量开关）

`PUT /api/v1/domain/auto-renew`

```json
{"ids": [41, 42], "enabled": true}
```

回：`{"results": [{"id": 41, "name": "example.com", "ok": true}, {"id": 42, "name": "…", "ok": false, "code": 72061, "message": "域名已失效"}]}`

系统每天在到期前 N 天（后台设置，默认 15 天）给开了自动续费的域名续 1 年、扣余额；
余额不足不建单，发「自动续费失败」提醒（站内信 + 邮件，每个域名每天最多一条），第二天再试。

### 4.5 修改 DNS 服务器（单个 / 批量）

`PUT /api/v1/domain/nameservers`

```json
{"ids": [41], "dns_mode": "custom", "name_servers": ["ns1.example.com", "ns2.example.com"]}
{"ids": [41], "dns_mode": "default"}
```

回：`{"results": [{"id": 41, "name": "example.com", "ok": true, "task_id": 88}]}`，异步执行，进度看操作记录。
同一域名已有改 DNS 在处理 → 该条 `code = 72064`。

### 4.6 过户（换持有人模板）

`PUT /api/v1/domains/:id/contact {"contact_id": 15}` → `{"task_id": 89}`（异步）。
新模板须在该域名的注册商审核通过（否则 `72021`）；注册商不支持过户回 `72062`。

### 4.7 转移码与注册商锁

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/domains/:id/auth-code` | `{"auth_code": "…"}`，每次现取、不落库；域名锁定中取不到（上游报错 `72063`，先解锁） |
| PUT | `/api/v1/domains/:id/lock` | `{"locked": false}` |

`features.transfer_out = false` 时回 `72062`，不显示这一块。

### 4.8 赎回

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/domains/:id/redeem-quote` | `{"amount": "216.00"}` |
| POST | `/api/v1/domains/:id/redeem` | `{"coupon_code": ""}` → 同续费的建单结果，然后去付款 |

只有 `status = redemption` 才能赎回（否则 `72061`），注册商不支持回 `72062`。

### 4.9 解析记录（注册商自带的免费 DNS）

平台不自建 DNS，管理的是注册商的解析。**只有 `features.dns = true` 才显示**；而且域名要在用注册商默认 DNS 时才生效（改成自定义 DNS 后解析在别处）。

| 方法 | 路径 | body |
|---|---|---|
| GET | `/api/v1/domains/:id/records` | — → `{"list": [记录]}` |
| POST | `/api/v1/domains/:id/records` | 记录（不带 id）→ 新记录 |
| PUT | `/api/v1/domains/:id/records/:rid` | 记录 |
| DELETE | `/api/v1/domains/:id/records/:rid` | — |

记录：

```json
{"id": "R12", "host": "www", "type": "A", "value": "198.51.100.10", "ttl": 600, "priority": 0, "line": ""}
```

- `type`：`A` / `AAAA` / `CNAME` / `MX` / `TXT` / `NS` / `CAA` / `SRV`
- `host`：`@`、`www`、`*`、`mail` 这类
- A 必须是 IPv4，AAAA 是 IPv6，CNAME / NS / MX 是主机名；MX 的 `priority` 0–65535；`ttl` 60–86400（0 = 上游默认）
- `line` 线路，上游不支持的忽略
- 校验不过 `72065`，上游拒绝 `72063`（message 带上游原话）

### 4.10 操作记录

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/domain/tasks` | 我的全部上游操作，筛选 `status`、`action`、`keyword`、`domain_id` |
| GET | `/api/v1/domains/:id/tasks` | 某个域名的操作 |

任务对象：

```json
{"id": 57, "task_no": "DT17957693385404397c9", "tenant_id": 902, "domain_id": 41, "order_item_id": 53, "order_id": 401,
 "registrar": "registrar_mock", "action": "register", "action_label": "注册", "name": "example.com",
 "status": "success", "upstream_task_id": "MOCK-000002", "submit_seq": 1, "attempts": 0,
 "fail_code": "", "last_error": "", "actor_type": "system", "actor_id": 0, "order_no": "C17957693384799025874",
 "result": {"status": "success", "task_id": "MOCK-000002", "domain": {"…": "上游原始结果"}},
 "next_run_at": "…", "submitted_at": "…", "finished_at": "…", "created_at": "…", "updated_at": "…",
 "retryable": false, "cancellable": false}
```

任务 `status`：`queued` 等提交 / `running` 执行中 / `polling` 已提交等结果 / `success` / `failed` / `suspended` 挂起 / `cancelled` 管理员取消。
`action` 多两种：`nameservers` 修改 DNS、`change_contact` 过户。
`fail_code`：`insufficient_funds` 上游余额不足 / `domain_taken` 已被注册 / `invalid_contact` 模板不可用 /
`invalid_auth_code` 转移码错误 / `not_renewable` 不能续费 / `unsupported` 不支持 / `upstream_error` 其它 / `timeout` 上游长时间无结果。

---

## 5. 信息模板（持有人）与实名

核心存一份持有人资料；**每个注册商各建一份上游模板、各自过实名**。只有在某注册商审核通过的模板，才能用于在该注册商注册 / 转入 / 过户。
平台**不保存证件照片**，只转交注册商审核、留下审核结果；证件号只存掩码。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/domain/contacts` | 我的模板（含各注册商状态） |
| POST | `/api/v1/domain/contacts` | 新建 |
| GET | `/api/v1/domain/contacts/:id` | 详情 |
| PUT | `/api/v1/domain/contacts/:id` | 修改 |
| DELETE | `/api/v1/domain/contacts/:id` | 删除（有有效域名在用 → `72024`） |
| POST | `/api/v1/domain/contacts/:id/submit` | 提交实名到一个注册商 |
| POST | `/api/v1/domain/contacts/:id/refresh` | 立即查一次审核结果（后台每 5 分钟自动查） |

新建 / 修改 body：

```json
{"alias": "公司主体", "type": "enterprise", "owner": "示例科技有限公司", "owner_en": "Example Tech Co., Ltd.",
 "contact": "李四", "contact_en": "Li Si", "country": "CN", "province": "上海", "city": "上海",
 "address": "示例大道 8 号", "address_en": "No.8 Example Ave", "zip": "200000",
 "phone": "+86.02100000000", "email": "biz@example.com", "id_type": "business_license", "id_number": "91310000MA1FL0000X"}
```

| 字段 | 必填 | 说明 |
|---|---|---|
| `type` | 是 | `personal` 个人 / `enterprise` 企业 |
| `owner` | 是 | 个人姓名 / 企业名称 |
| `contact` | 企业必填 | 联系人（个人不填 = 同 owner） |
| `country` | 否 | 两位代码，默认 `CN` |
| `province` `city` `address` | 是 | — |
| `phone` | 是 | `+86.13800000000` 或 `13800000000` |
| `email` | 是 | — |
| `id_type` | 否 | 个人默认 `id_card`，企业默认 `business_license` |
| `id_number` | 否 | 只用来生成掩码（提交实名时要再填一次） |
| 其余 | 否 | 英文资料给需要英文 WHOIS 的注册商 |

资料不合格 `72023`（message 说明哪一项）。**提交过实名的模板（`locked = true`）不能再改 `type`、`owner`、`id_type`、证件号**（`72025`，要换就新建模板）；联系方式、地址可以改。

模板对象：

```json
{"id": 41, "tenant_id": 902, "alias": "", "type": "personal", "owner": "张三", "owner_en": "Zhang San",
 "contact": "张三", "contact_en": "", "country": "CN", "province": "北京", "city": "北京", "address": "示例路 1 号",
 "address_en": "", "zip": "", "phone": "+86.13800000000", "email": "owner@example.com",
 "id_type": "id_card", "id_number_masked": "110***********1234", "locked": true,
 "registrars": [
   {"registrar": "registrar_mock", "registrar_title": "测试注册商（仅开发测试）", "status": "approved", "reason": "",
    "submitted_at": "2026-11-27 16:48:58", "reviewed_at": "2026-11-27 16:48:58",
    "need_documents": true, "document_kinds": ["id_front", "id_back"]}
 ],
 "domain_count": 1, "usable": true,
 "created_at": "2026-11-27 16:48:58", "updated_at": "2026-11-27 16:48:58"}
```

- `registrars`：**每个已启用的注册商都有一行**；没提交过的是 `draft`。
- `status`：`draft` 未提交 / `pending` 审核中 / `approved` 已通过 / `rejected` 未通过（`reason`）。
- `need_documents`：该注册商要交证件照；`document_kinds`：这种持有人类型要交哪几张。
- `usable`：至少在一个注册商通过（结算页的模板下拉用它过滤，并按这一单的注册商再看 `registrars`）。
- `domain_count`：用着这个模板的有效域名数（「已用于 5 个域名」）。

### 5.1 提交实名

`POST /api/v1/domain/contacts/:id/submit`，两种格式，**整个请求不超过 4MB**（建议每张图压到 1MB 内）：

multipart/form-data：字段 `registrar`、`id_number`，文件字段名就是证件类型：

```
registrar=registrar_mock
id_number=110101199001011234
id_front=<文件>
id_back=<文件>
```

或 JSON（`data` 是 base64 或 data URL）：

```json
{"registrar": "registrar_mock", "id_number": "110101199001011234",
 "documents": [{"kind": "id_front", "filename": "front.jpg", "data": "data:image/jpeg;base64,/9j/4AAQ…"},
               {"kind": "id_back", "filename": "back.jpg", "data": "/9j/4AAQ…"}]}
```

- 证件类型：`id_front` 证件正面 / `id_back` 证件反面 / `license` 营业执照 / `other` 其它；
  要交哪几张看该注册商的 `document_kinds`（mock：个人 = 正反面，企业 = 营业执照）。
- 只收 JPG / PNG / PDF（按文件头判断），单张 ≤ 2MB，最多 4 张；不合格 `72027`。
- `id_number` 必填，必须与模板里填过的一致（比对掩码）。
- 审核中不能重复提交；已通过不用再提交；驳回后可以补资料重新提交。上游报错 `72026`（带原话）。
- 回模板对象（该注册商通常变成 `pending`，有的注册商当场 `approved` / `rejected`）。
- 审核出结果会发站内信 + 邮件（事件 `domain.contact_reviewed`）。

---

## 6. 管理端接口（管理员登录）

注册商插件的**启用与配置走现有「插件管理」**（`/api/v1/admin/plugins`，类型 `registrar`）；
外部 HTTP 注册商插件在「外部插件」里登记（`/api/v1/admin/external-plugins`），与其它类型一样。

### 6.1 注册商与外部插件确认

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/domain/registrars` | 全部注册商插件（含未启用） |
| GET | `/api/v1/admin/domain/registrars/:name/consent` | 需不需要确认、确认过没有 |
| POST | `/api/v1/admin/domain/registrars/:name/consent` | 确认「证件会发到该插件服务器」 |

```json
{"list": [
  {"name": "registrar_mock", "title": "测试注册商（仅开发测试）", "version": "1.0.0", "enabled": true,
   "external": false, "offline": false, "test_only": true,
   "features": {"transfer": true, "redeem": true, "change_contact": true, "transfer_out": true, "dns": true},
   "contact_verification": true, "default_name_servers": ["ns1.example.net", "ns2.example.net"],
   "test_suffixes": [".test"], "suffix_count": 7,
   "consent": {"plugin": "registrar_mock", "required": false, "confirmed": false}}
]}
```

**外部注册商插件启用前必须确认**（外部插件会经手客户的实名证件）：

1. 管理员在插件管理里点「启用」（`POST /api/v1/admin/plugins/:name/enable`）。
2. 没确认过时启用被拦，回：

```json
{"code": 72114, "success": false, "message": "启用前请先确认：实名证件会发送到该插件的服务器",
 "data": {"consent": {"plugin": "reg_west", "required": true, "confirmed": false, "base_url": "https://plugin.example.com",
          "notice": "启用后，客户提交域名实名资料时，身份证、营业执照等证件照片会发送到该插件的服务器（plugin.example.com），再由它转交注册商。平台本地不保存证件照片。请确认你信任这个插件的提供方。"}}}
```

3. 前端弹确认框显示 `notice`，管理员确认 → `POST /api/v1/admin/domain/registrars/reg_west/consent` → 再调一次启用。
   也可以在点启用前先 `GET …/consent` 看 `required && !confirmed` 主动弹框。
4. 插件地址变了（删了重新登记到别的服务器）确认作废，要重新确认。内置插件 `required = false`。

`consent` 确认后多 `confirmed_by`（管理员 id）、`confirmed_at`。

### 6.2 业务设置

| 方法 | 路径 |
|---|---|
| GET | `/api/v1/admin/domain/settings` |
| PUT | `/api/v1/admin/domain/settings` |

```json
{"default_markup": {"type": "percent", "value": "20.00"},
 "auto_renew_days_before": 15, "reminder_days": [30, 7, 1],
 "grace_days": 30, "redemption_days": 30, "guest_captcha": true, "user_query_limit": 60}
```

| 字段 | 说明 |
|---|---|
| `default_markup` | 默认加价规则：`percent`（按成本百分比，`20` = 加 20%）/ `fixed`（成本加固定金额，元） |
| `auto_renew_days_before` | 到期前几天自动续费（1–60） |
| `reminder_days` | 到期提醒档位（1–5 个，每个 1–90 天） |
| `grace_days` / `redemption_days` | 本地推算用的续费期 / 赎回期天数（以上游同步为准） |
| `guest_captcha` | 访客查询要人机验证 |
| `user_query_limit` | 登录用户 10 分钟内免验证的查询次数 |

PUT 传要改的字段即可（没传的保持原值），回保存后的完整设置。不合法 `72111` / `72010`。

### 6.3 后缀与价格

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/domain/suffixes` | 全部后缀，筛选 `registrar`、`keyword`、`enabled`（`1`/`0`） |
| POST | `/api/v1/admin/domain/suffixes/sync` | 从注册商同步成本价 `{"registrar": "registrar_mock", "enable_new": false}` |
| POST | `/api/v1/admin/domain/suffixes` | 手工加后缀 `{"suffix": ".com", "registrar": "registrar_mock"}` → `{"id": 1}` |
| PUT | `/api/v1/admin/domain/suffixes/:id` | 改价 / 特惠 / 加价规则 / 上下架 / 归属注册商 |
| POST | `/api/v1/admin/domain/suffixes/batch-enable` | 批量上下架 `{"ids": [1, 2], "enabled": true}` → `{"updated": 2}` |
| DELETE | `/api/v1/admin/domain/suffixes/:id` | 删除（只影响新购） |

后缀对象：

```json
{"id": 1, "suffix": ".com", "registrar": "registrar_mock", "registrar_title": "测试注册商（仅开发测试）", "registrar_ready": true,
 "enabled": true, "is_test": false, "cost_currency": "CNY",
 "cost_register": "55.00", "cost_renew": "69.00", "cost_transfer": "65.00", "cost_redeem": "180.00",
 "markup_type": "", "markup_value": "0.0000", "effective_markup": {"type": "percent", "value": "20.00"},
 "price_register": null, "price_renew": null, "price_transfer": null, "price_redeem": null,
 "promo_price": null, "promo_start": null, "promo_end": null,
 "min_years": 1, "max_years": 10, "sort_order": 0, "synced_at": "2026-11-27 16:48:58",
 "prices": {"register": "66.00", "register_original": "66.00", "renew": "82.80", "transfer": "78.00",
            "redeem": "216.00", "promo_active": false, "currency": "CNY"},
 "below_cost": [], "created_at": "…", "updated_at": "…"}
```

- `cost_*`：上游成本（已折本位币；`cost_currency` 是上游报价币种，非 CNY 时按「币种与汇率」折算，没汇率同步会失败）。
- `markup_type` 空 = 用默认规则；`effective_markup` 是实际生效的规则。
- `price_*`：手填价，`null` = 按成本加价。`promo_*`：特惠（只影响**首年**注册价）。
- `prices`：按上面算出来的当前售价（客户看到的就是它）。
- `below_cost`：售价低于成本的项（`register` / `renew` / `transfer` / `redeem`），标红提醒，不拦截。
- `registrar_ready`：归属的注册商插件已启用。

同步规则：新后缀默认**停售**（`enable_new = true` 直接上架）；已归属别的注册商的后缀不动（`skipped`），一个后缀只从一个上游买。
回：`{"registrar": "registrar_mock", "created": [".com"], "updated": [".net"], "skipped": []}`，上游报错 `72112`。

改一个后缀（字段都可选；价格字段传 `""` = 清空手填价；时间格式 `2006-01-02 15:04:05`，传 `""` 清空）：

```json
{"enabled": true, "registrar": "registrar_mock",
 "markup_type": "fixed", "markup_value": "5",
 "price_register": "", "price_renew": "79", "price_transfer": "", "price_redeem": "",
 "promo_price": "9.9", "promo_start": "2026-12-01 00:00:00", "promo_end": "2026-12-31 23:59:59",
 "min_years": 1, "max_years": 10, "sort_order": 10}
```

回 `{"warnings": []}`；特惠价没设截止时间会在 `warnings` 里提醒（已保存）。金额不合法 `72111`，后缀不存在 `72110`。

### 6.4 全部域名

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/domain/domains` | 全部客户的域名；筛选同 4.1，另加 `tenant_id`、`registrar` |
| GET | `/api/v1/admin/domain/domains/:id` | 详情 |
| POST | `/api/v1/admin/domain/domains/:id/sync` | 手动从注册商同步一次状态（到期时间、DNS、锁、赎回期），回最新域名对象 |

对象同 4.1，多 `tenant_name`。注册 / 转入中的域名不能同步（`72061`）。

### 6.5 域名订单与上游任务

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/domain/orders` | 全部域名订单行（含任务状态），筛选同 3.2，另加 `tenant_id` |
| GET | `/api/v1/admin/domain/orders/:order_id` | 一张订单的域名部分 |
| GET | `/api/v1/admin/domain/tasks` | 全部上游任务，筛选 `status`（如 `suspended`）、`action`、`keyword`（域名 / 任务号 / 上游任务号）、`tenant_id`、`domain_id` |
| POST | `/api/v1/admin/domain/tasks/:id/retry` | 挂起任务**一键重试** |
| POST | `/api/v1/admin/domain/tasks/:id/cancel` | 放弃挂起任务并给客户退款 `{"reason": "上游确认未注册"}` |

任务对象同 4.10，多 `tenant_name`，以及按钮开关 `retryable`、`cancellable`。

- 重试：上游余额不足挂起的 → 换新幂等键重新提交（`submit_seq + 1`）；长时间无结果挂起的 → 保留上游任务号继续轮询。
  失败的「改 DNS / 过户」任务也可以重试。其它状态 `72101`。
- 取消：只对挂起的任务；订单行判失败并退回余额。
- 任务挂起会通知运营（钉钉 / 企微 / Webhook + 官网「联系我们」里的客服邮箱，事件 `domain.task_suspended`）。

### 6.6 信息模板审核状态

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/domain/contacts` | 全部客户的模板，筛选 `tenant_id`、`keyword`（持有人 / 备注 / 邮箱 / 电话）、`registrar`、`status`（某注册商的 `draft`/`pending`/`approved`/`rejected`） |
| GET | `/api/v1/admin/domain/contacts/:id` | 详情 |
| POST | `/api/v1/admin/domain/contacts/:id/refresh` | 立即向上游查一次 |

对象同第 5 节，多 `tenant_name`。平台不存证件照，这里只有资料与审核结果。

---

## 7. 通知事件

后台「邮件模板 / 发送设置」里能看到「域名」分类（文案在 `pkg/i18n/locales` 的 `notice.domain_*`）：

| 事件 | 发给 | 时机 |
|---|---|---|
| `domain.registered` | 客户 | 注册成功 |
| `domain.transferred` | 客户 | 转入成功 |
| `domain.renewed` | 客户 | 续费 / 赎回成功 |
| `domain.task_failed` | 客户 | 注册 / 续费 / 转入 / 赎回 / 改 DNS / 过户失败（含退款说明） |
| `domain.expiring` | 客户 | 到期前 30 / 7 / 1 天（后台可改档位），每档一次 |
| `domain.expired` | 客户 | 过期当天 |
| `domain.auto_renew_failed` | 客户 | 自动续费没成功（余额不足等） |
| `domain.contact_reviewed` | 客户 | 模板在某注册商审核出结果 |
| `domain.task_suspended` | 运营 | 上游余额不足 / 长时间无结果挂起 |

---

## 8. 错误码（72000–72399）

| code | 含义 |
|---|---|
| 72001 | 域名业务暂未开通（没有可用的注册商或在售后缀） |
| 72002 | 域名格式不正确 |
| 72003 | 暂不支持该后缀 / 停售 |
| 72004 | 一次查询的域名太多（最多 50） |
| 72005 | 需要人机验证（`data.captcha`） |
| 72006 | 查询太频繁 |
| 72007 | 查询失败 |
| 72008 | 域名不可注册（结算前复查发现已被注册） |
| 72009 | 年限不正确 |
| 72010 | 参数不正确 |
| 72020 | 没有审核通过的信息模板 |
| 72021 | 所选模板在该注册商未通过审核 |
| 72022 | 信息模板不存在 |
| 72023 | 模板资料不完整 / 格式不对 |
| 72024 | 模板正在被域名使用，不能删除 |
| 72025 | 已提交实名的模板不能改持有人和证件 |
| 72026 | 提交实名失败（上游原话） |
| 72027 | 证件照不符合要求 |
| 72028 | 结算没选持有人模板 |
| 72040 | DNS 服务器不合法（2–8 个） |
| 72041 | 转入缺少转移码 |
| 72042 | 域名已在平台上 / 有待支付或处理中的订单 |
| 72043 | 建单失败 |
| 72044 | 该后缀暂未定价 / 停售 |
| 72060 | 域名不存在 |
| 72061 | 当前状态不能执行该操作 |
| 72062 | 注册商不支持该功能 |
| 72063 | 注册商操作失败（上游原话） |
| 72064 | 已有同类操作在处理中 |
| 72065 | 解析记录不合法 |
| 72100 | 任务不存在 |
| 72101 | 任务当前状态不能重试 / 取消 |
| 72110 | 后缀不存在 |
| 72111 | 价格或加价规则不合法 |
| 72112 | 同步失败（上游原话） |
| 72113 | 注册商插件不存在或未启用 |
| 72114 | 外部注册商插件启用前须确认证件外发（`data.consent`） |
| 72115 | 保存失败 |
| 66720 | 购物车：不支持的条目类型（该业务未启用） |

还会遇到的现有码：`66700` 购物车成功、`66705` 购物车为空、`66790` 未识别到租户、`10003` 请求格式不对、
`60730` 等优惠券码、`110005` 订单不存在、`60610` 余额不足（付款时）。

---

## 9. 测试用注册商 `registrar_mock`

只用于开发和测试，不连任何真实注册商，生产环境默认拒绝使用（插件配置里「允许在生产环境使用」只该在演示站打开）。
在「插件管理」里启用它，再到「后缀与价格」点同步（建议 `enable_new = true`），整条链路就能跑通。

| 怎么触发 | 行为 |
|---|---|
| 域名第一段含 `taken` | 查询显示已注册 |
| 第一段 `premium` 开头 | 溢价域名 |
| 第一段 `reserved` 开头 | 保留域名 |
| 第一段 `fail` 开头 | 能查到可注册，但注册任务最终失败（测部分失败退款） |
| 转入时转移码填 `bad` 或 `wrong` | 转入失败（转移码错误） |
| 配置「模拟上游余额不足」= 提交时 / 任务执行时 | 注册、续费、转入、赎回因上游余额不足失败 → 挂起，测一键重试 |
| 配置「任务轮询几次才出结果」 | `0` = 提交即完成；N = 前 N 次查询返回处理中 |
| 配置「模板实名审核」 | 提交即通过 / 查询一次后通过（默认）/ 一律驳回 |
| 后缀 `.test` | 上游测试后缀，非生产环境 `include_test=1` 时可见 |

已注册域名、任务、模板、解析记录存在 `plugin_kv` 表（键 `registrar_mock:state`），重启不丢。
