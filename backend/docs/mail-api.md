# 企业邮箱业务接口（v1）

> 前端照这份写页面。实现：路由 `internal/app/mail_module.go`，handler `biz/handler/mail`，
> 业务 `biz/service/mail_service`。上游服务商插件的写法见 `docs/mail-provider-plugin.md`，
> 西部数码插件见 `docs/provider-westcn.md`。购物车、订单、支付、优惠券沿用域名那一套（`docs/domain-api.md` 第 0、2、3 节）。

## 0. 通用约定

- 统一回包：`{"code": 10000, "success": true, "message": "操作成功", "data": …}`。
  **业务成功一律 `code = 10000`**（购物车相关接口沿用购物车的成功码 `66700`），失败是第 8 节的错误码，HTTP 恒 200；
  只有未登录 / 令牌失效回 HTTP 401。
- 失败时 `message` 可能带具体原因（「…：example.com 不能开通企业邮箱（该域名已开通过企业邮箱）」），直接展示即可。
  带了原因的失败，`data.error` 也是这句原因。
- 分页列表：`?page=1&limit=20`，回 `data = {"list": [...], "count": 总数}`。`limit` 最大 200。
- 金额：字符串，两位小数，人民币（本位币 CNY）。
- 时间：`"2006-01-02 15:04:05"`（服务器时区），没有值是 `null`。
- 域名：一律小写；中文域名同时给 `domain`（punycode）和 `unicode_domain`（原文），**展示用 `unicode_domain`**。
- 鉴权：访客接口可不登录；客户端接口用户 JWT（租户由后端解析）；管理端接口管理员 JWT，权限点按路径推导（`tools/seed/seedmenu/mail.go` 已登记），超管全放行。

### 0.1 产品线是否可用

企业邮箱是系统自带的固定产品线，**启用了邮箱服务商插件、且有在售有价的版本**才可用。不单独开接口，看
`GET /api/v1/product-lines`（访客可调）里 `key = "mail"` 的那一行：

```json
{"key": "mail", "title": "企业邮箱", "available": true,
 "detail": {"available": true, "edition_count": 3, "features": {"upgrade_edition": true, "change_domain": true},
            "min_users": 5, "test_mode": true,
            "notice": {"no_refund": true, "text": "企业邮箱开通后不支持退款，请确认版本、用户数和年限后再下单。开通失败的会自动退回余额。", "domain_later": true}}}
```

| 字段 | 说明 |
|---|---|
| `available` / `reason` | 能不能用；不可用的原因（给管理员看：「没有已启用的邮箱服务商插件」「还没有在售的邮箱版本」） |
| `edition_count` | 在售版本数 |
| `features` | 已启用服务商的能力**并集**（某个邮箱具体支持什么看邮箱详情里的 `features`） |
| `min_users` | 在售版本里最少的起购用户数（「5 用户起」） |
| `test_mode` | 当前只有测试服务商 `mail_mock`：可以在页面上标「测试环境」 |
| `notice` | 购买须知，见 1.1 |

产品线的 `count`（客户有几个邮箱）不含开通失败和已关闭的。

---

## 1. 访客接口（可不登录）

### 1.1 在售版本与价格

`GET /api/v1/mail/editions`

```json
{"list": [
  {"id": 1, "provider": "mail_mock", "edition": "standard", "title": "标准版", "description": "适合一般办公收发信",
   "specs": [{"label": "每用户容量", "value": "5G"}, {"label": "单封附件", "value": "50M"}],
   "prices": {"first_year": "60.00", "renew": "120.00", "per_user": "120.00", "currency": "CNY"},
   "min_users": 5, "max_users": 1000, "min_years": 1, "max_years": 5,
   "upgrade_to": [{"id": 2, "title": "Pro 版"}],
   "features": {"upgrade_edition": true, "change_domain": true}, "is_test": true}
 ],
 "notice": {"no_refund": true, "text": "企业邮箱开通后不支持退款，请确认版本、用户数和年限后再下单。开通失败的会自动退回余额。", "domain_later": true}}
```

| 字段 | 说明 |
|---|---|
| `id` | **版本 id**，加车、升级都用它 |
| `edition` / `provider` | 服务商声明的版本标识 / 服务商插件名（展示不用） |
| `specs` | 服务商给的规格，照原样一行一条展示 |
| `prices.first_year` | 首年价，**每用户每年** |
| `prices.renew` | 续费价，每用户每年（新购第 2 年起也按它） |
| `prices.per_user` | 每用户单价，每用户每年（加用户、升级版本按剩余时间折算用） |
| `min_users` / `max_users` | 用户数范围 |
| `min_years` / `max_years` | 可购买 / 续费年限 |
| `upgrade_to` | 能升级到的版本（只升不降；空数组 = 不能升） |
| `features` | 服务商能力：`upgrade_edition` 能升级版本、`change_domain` 已开通的邮箱能换绑域名 |
| `is_test` | 测试服务商的版本（生产环境不会出现） |
| `notice.no_refund` | 恒为 `true`：**下单页、结算页都要显示 `notice.text`**（建议要求勾选「我已了解」再结算） |
| `notice.domain_later` | 恒为 `true`：可以先买、之后再绑定域名 |

价格口径（全部按用户 × 年）：

```
新购 N 年  = 用户数 × (首年价 + 续费价 × (N − 1))
续费 N 年  = 用户数 × 续费价 × N
加用户     = 新增用户数 × 每用户单价 × 剩余天数 / 365
升级版本   = 用户数 × (新版本每用户单价 − 原版本每用户单价) × 剩余天数 / 365
```

折算结果向上取整到分；剩余天数不足一天按一天算。

### 1.2 新购报价

`GET /api/v1/mail/quote?edition_id=1&users=5&years=2`（`users`、`years` 不传取最小值）

```json
{"action": "create", "amount": "900.00", "unit_price": "60.00", "users": 5, "years": 2,
 "formula": "5 用户 × (首年 60.00 + 续费 120.00 × 1)",
 "prices": {"first_year": "60.00", "renew": "120.00", "per_user": "120.00", "currency": "CNY"}}
```

用户数不在范围 `72405`，年限不对 `72406`，版本停售 `72403`，没定价 `72404`。前端可以自己按 1.1 的公式算，以这个接口和结算为准。

### 1.3 访客购物车

与域名一样：访客的车放在浏览器本地，**结算时再登录**，登录后把本地的邮箱行用 `POST /api/v1/cart/ext`（`kind = "mail"`）推到服务端。

---

## 2. 统一购物车里的邮箱行（登录）

购物车里的邮箱行只用于**新购**；续费、加用户、升级直接建单（第 4 节）。邮箱行可以和域名、云主机一起结算成一张订单。

### 2.1 加车 / 改行 / 删行

| 方法 | 路径 | 说明 |
|---|---|---|
| POST | `/api/v1/cart/ext` | 通用加车：`{"kind": "mail", "payload": {...}}` 或 `{"items": [...]}` |
| PUT | `/api/v1/cart/ext/:id` | 改一行（改用户数 / 年限 / 域名），body 是要改的 payload 字段 |
| DELETE | `/api/v1/cart/ext/:id` | 删一行 |
| POST | `/api/v1/mail/cart` | 邮箱专用的加车（与上面等价，少写 kind） |

```json
POST /api/v1/cart/ext   {"kind": "mail", "payload": {"edition_id": 1, "users": 5, "years": 1, "domain": "example.com"}}
POST /api/v1/mail/cart  {"items": [{"edition_id": 1, "users": 5, "years": 1, "domain": ""},
                                   {"edition_id": 2, "users": 10, "years": 2, "domain": "example.net"}]}
```

回 `code = 66700`，`data = {"ids": [32, 33]}`。

payload 字段：

| 字段 | 说明 |
|---|---|
| `edition_id` | 版本 id（1.1） |
| `users` | 用户数，按版本的 `min_users`–`max_users`；不传取最小值 |
| `years` | 年限，`min_years`–`max_years`；不传取最小值 |
| `domain` | 邮箱域名，**可不填**（先买，之后在邮箱详情里绑定）。可以填 `admin@example.com`、`https://www.example.com/` 这类，后端会规范化 |

规则：

- 填了同一个域名再加一次 = 覆盖原行；没填域名的每次都是新的一行。
- 批量里有一条不合格整批都不加，错误码与原因指向那一条。
- 域名已绑定了别的企业邮箱 / 本人有这个域名待支付或处理中的开通单 → `72408`；域名格式不对 → `72407`。

改一行：`PUT /api/v1/cart/ext/32 {"users": 8}`。

### 2.2 购物车列表

`GET /api/v1/cart`（原有接口），邮箱行在 `ext_list` 里：

```json
{"id": 32, "kind": "mail", "title": "企业邮箱 · 标准版", "subtitle": "5 用户 · 1 年 · example.com",
 "payload": {"edition_id": 1, "users": 5, "years": 1, "domain": "example.com", "unicode_domain": "example.com"},
 "amount": "300.00",
 "extra": {"prices": {"first_year": "60.00", "renew": "120.00", "per_user": "120.00", "currency": "CNY"},
           "min_users": 5, "max_users": 1000, "min_years": 1, "max_years": 5,
           "provider": "mail_mock", "edition": "standard", "is_test": true,
           "notice": {"no_refund": true, "text": "企业邮箱开通后不支持退款，…", "domain_later": true}}}
```

- 没填域名的行 `subtitle` 是「5 用户 · 1 年 · 稍后绑定域名」，`payload.domain` 为空。
- `unavailable: true` 的行金额为 0、不计入合计，`reason` 写明原因（版本停售、域名已被占用…），前端标灰并提示删除。
- `extra` 里是改用户数 / 年限下拉要用的范围和单价；**`extra.notice.text` 要在购物车 / 结算页显示**。

### 2.3 结算

`POST /api/v1/cart/checkout`（原有接口），邮箱设置放 `ext_settings.mail`，一单共用一份：

```json
{"coupon_code": "", "ext_settings": {"mail": {"auto_renew": true}, "domain": {"contact_id": 12}}}
```

| 字段 | 说明 |
|---|---|
| `auto_renew` | 到期前自动续费 1 年（从余额扣款）。可以之后在邮箱列表里改 |

成功回 `code = 66700`（与域名同一个结构）：

```json
{"order_id": 478, "order_no": "C17957902059610779189", "payable_amount": "300.00", "amount": "300.00",
 "total_amount": "300.00", "discount_amount": "0.00", "coupon_base": "0.00", "item_count": 0, "ext_count": 1}
```

拿 `order_id` 走现有支付：`POST /api/v1/orders/:id/pay {"pay_method": "balance"}`（或 `alipay`、`balance+alipay`）。

**拦截（行都留在车里）：** 结算前会问服务商一次「这个域名能不能开通」，不能的回 `72409`（message 列出域名与原因，提示换域名或先不填域名）；
同一个域名在车里出现两次 `72408`；其余同 2.1。

### 2.4 优惠券

邮箱行**默认不享受优惠券**。券模板的 `extra.ext_scopes` 勾了 `"mail"` 才适用（`ext_only` 同域名），写法见 `docs/domain-api.md` 2.4。
券对续费、加用户、升级的建单接口（第 4 节的 `coupon_code`）同样按 `ext_scopes` 判定。

---

## 3. 订单、履约与状态

### 3.1 流程

```
结算 → 订单（待支付）→ 付款 → 每个邮箱建一条记录：
        填了域名的：开通中 → 向服务商提交开通 → 成功：邮箱生效
                                             → 失败：这一个自动退回余额
                                             → 服务商说域名不能用：不退款，邮箱退回「待绑定域名」，客户换一个域名
                                             → 上游余额不足：挂起，不退款，管理员给上游充值后一键重试
        没填域名的：待绑定域名（客户绑定后才向服务商开通，到期时间从开通那天算）
```

**开通后不退款**：只有开通、续费、加用户、升级在上游失败时才自动退回余额，没有客户自助退款。

订单 `orders.status` 不变（付了就是已支付）；履约状态在 `fulfillment`（与域名同一套值，一张订单里有域名又有邮箱时是两者合起来的状态）：

| fulfillment | 说明 |
|---|---|
| 空 | 还没付款 |
| `processing` | 处理中 |
| `done` | 全部完成（**待绑定域名的邮箱算已交付**） |
| `partial` | 部分完成：有的成功、有的失败（失败的已退款） |
| `failed` | 全部失败（已退款） |
| `suspended` | 有挂起的行，等管理员处理 |

通用订单列表（`GET /api/v1/orders`）里，纯邮箱订单的商品名显示为「企业邮箱开通 example.com 等 2 个」。

### 3.2 邮箱订单

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/mail/orders` | 我的邮箱订单行，筛选 `order_id`、`mailbox_id`、`status`、`action`、`keyword`（域名 / 订单号） |
| GET | `/api/v1/mail/orders/:order_id` | 一张订单的邮箱部分 |

```json
{"order_id": 478, "order_no": "C17957902059610779189", "order_status": 1, "payable_amount": "300.00",
 "paid_at": "2026-11-27 22:36:45", "fulfillment": "done", "mail_fulfillment": "done",
 "items": [
   {"id": 33, "order_id": 478, "tenant_id": 1077, "mailbox_id": 22, "provider": "mail_mock",
    "edition_id": 1, "edition": "standard", "edition_title": "标准版", "target_edition_id": 0,
    "action": "create", "action_label": "开通", "domain": "example.com", "unicode_domain": "example.com",
    "users": 5, "add_users": 0, "years": 1, "days": 0,
    "amount": "300.00", "discount": "0.00", "paid_amount": "300.00", "status": "success",
    "refund_amount": "0.00", "refund_no": "", "fail_reason": "", "auto_renew": true,
    "order_no": "C17957902059610779189", "order_status": 1,
    "task": {"id": 35, "task_no": "MT1795790205978f961e2", "status": "success", "upstream_task_id": "MAILMOCK-000001",
             "fail_code": "", "last_error": "", "submit_seq": 1},
    "created_at": "2026-11-27 22:36:45", "updated_at": "2026-11-27 22:36:45"}
 ]}
```

`fulfillment` 是整张订单的；`mail_fulfillment` 只算邮箱行。

订单行 `status`：

| status | 说明 |
|---|---|
| `unpaid` | 订单未付款 |
| `cancelled` | 订单已取消 / 关闭（只在接口里这么展示） |
| `awaiting_domain` | 已付款，等客户绑定域名后开通 |
| `queued` | 等提交上游 |
| `processing` | 已提交上游，处理中 |
| `success` | 成功 |
| `failed` | 失败（退款未能自动完成时停在这里，`fail_reason` 里有说明，客服处理） |
| `refunded` | 失败且已退回余额（`refund_amount`、`refund_no`） |
| `suspended` | 挂起：上游余额不足 / 长时间无结果，等管理员 |

`action`：`create` 开通 / `renew` 续费 / `add_users` 增加用户（`add_users` 是增加的个数，`days` 是折算天数）/
`upgrade` 升级版本（`target_edition_id`、`target_edition_title` 是升到的版本）。

---

## 4. 我的企业邮箱（登录）

### 4.1 总览、列表、详情

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/mail/overview` | 总览数字 |
| GET | `/api/v1/mail/mailboxes` | 列表 |
| GET | `/api/v1/mail/mailboxes/:id` | 详情 |

总览：

```json
{"total": 2, "active": 2, "pending_domain": 0, "opening": 0, "expiring_30": 0, "expired": 0,
 "auto_renew": 1, "users": 11, "tasks_active": 0}
```

列表筛选：`keyword`（域名 / 版本名）、`status`（见 4.2；`expiring` = 30 天内到期；不传 = 除开通失败外全部）、
`expiring_days`（N 天内到期）、`auto_renew`（`1`/`0`）、`page`、`limit`。待绑定域名的排在最前。

邮箱对象（列表与详情同一个形状）：

```json
{"id": 22, "tenant_id": 1077, "provider": "mail_mock", "provider_title": "测试邮箱服务商（仅开发测试）",
 "edition_id": 1, "edition": "standard", "edition_title": "标准版",
 "domain": "example.com", "unicode_domain": "example.com", "users": 5, "years": 1,
 "status": "active", "upstream_id": "MB000002", "upstream_status": "normal",
 "opened_at": "2026-11-27 22:36:45", "expires_at": "2027-11-27 22:36:45", "days_left": 365,
 "auto_renew": true, "webmail_url": "https://mail-mock.example.com/?domain=example.com",
 "admin_account": "postmaster@example.com", "password_set": false, "fail_reason": "",
 "features": {"upgrade_edition": true, "change_domain": true}, "busy_actions": [],
 "prices": {"first_year": "60.00", "renew": "120.00", "per_user": "120.00", "currency": "CNY"},
 "renew_price": "600.00", "upgrade_to": [{"id": 2, "title": "Pro 版"}], "min_users": 5, "max_users": 1000,
 "last_synced_at": "2026-11-27 22:36:45", "created_at": "2026-11-27 22:36:45", "updated_at": "2026-11-27 22:36:45"}
```

| 字段 | 说明 |
|---|---|
| `domain` | 待绑定时为空 |
| `days_left` | 距到期天数（过期为负），未开通为 `null` |
| `webmail_url` | **登录 webmail 的入口**（服务商给的，开通后才有）；空 = 服务商没提供，就不显示入口 |
| `admin_account` | 管理员账号（如 `postmaster@example.com`），在 webmail 里用它建其他成员 |
| `password_set` | 客户设置过管理员密码。**平台不保存邮箱密码**：开通时用的是随机密码，`false` 时提示「先设置管理员密码」（4.4） |
| `fail_reason` | 待绑定状态下：上一次绑定的域名为什么不能用（「域名 x 不能开通企业邮箱：…」），给个提示条 |
| `features` | 该邮箱所在服务商：`upgrade_edition=false` 不显示「升级版本」，`change_domain=false` 不显示「换绑域名」 |
| `busy_actions` | 正在处理中或待支付的操作（`renew`/`add_users`/`upgrade`/`change_domain`/`create`），续费、加用户、升级、换绑按钮都置灰 |
| `renew_price` | 当前用户数续费 1 年的金额（版本停售或服务商停用时没有这个字段） |
| `upgrade_to` | 能升级到的版本（空 = 不显示升级） |
| `min_users` / `max_users` | 用户数范围（加用户的上限 = `max_users - users`） |
| `upstream_status` | 服务商原始状态，展示用 |

### 4.2 邮箱状态

| status | 说明 | 能做什么 |
|---|---|---|
| `pending_domain` | 已付款，待绑定域名 | 绑定域名（4.3） |
| `opening` | 开通中 | 等 |
| `active` | 正常 | 续费、加用户、升级、换绑域名、重置密码、解析记录、自动续费、登录 webmail |
| `expired` | 已过期（保留期内） | 续费；重置密码、解析记录照常 |
| `failed` | 开通失败（已退款） | 默认不出现在列表里 |
| `closed` | 过期超过保留期（后台设置，默认 30 天）已关闭 | 只读 |

### 4.3 绑定 / 换绑域名

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/mail/mailboxes/:id/domain-check?domain=example.com` | 绑定前检查（输入框失焦时调） |
| PUT | `/api/v1/mail/mailboxes/:id/domain` | 绑定 / 换绑 `{"domain": "example.com"}` |

检查结果：

```json
{"domain": "example.com", "unicode_domain": "example.com", "available": true, "reason": "",
 "on_platform": true, "one_click_dns": true}
```

`available=false` 时显示 `reason`（「已绑定了别的企业邮箱」或服务商原话）。`on_platform`：域名在本平台（本账号）；
`one_click_dns`：开通后能一键添加解析（可以在绑定页提示一句）。

绑定 / 换绑回：

```json
{"task_id": 88, "action": "create", "mailbox": { …邮箱对象… }}
```

- **待绑定**的邮箱：`action = "create"`，邮箱变成 `opening`，向服务商开通（异步，进度看操作记录 4.8）。
  服务商最后说域名不能用：邮箱退回 `pending_domain`（`fail_reason` 写原因，发站内信），**钱不退**，换一个域名再绑。
- **已开通**的邮箱：服务商支持换绑（`features.change_domain`）才行，`action = "change_domain"`，不收费；
  成功后 `domain` 换成新域名、`webmail_url` 更新，要给新域名重新加解析。不支持回 `72422`，已有换绑在处理 `72424`。
- 域名格式不对 `72407`，已被别的邮箱占用 / 服务商说不能开通 `72409`（message 带原因），已经绑的就是这个域名 `72402`，
  其它状态 `72421`。

### 4.4 重置管理员密码

`POST /api/v1/mail/mailboxes/:id/reset-password`

```json
{"password": "Abcd1234"}     // 客户自己设
{"password": ""}             // 留空：平台生成一个随机密码
```

回：

```json
{"admin_account": "postmaster@example.com", "generated": true, "password": "q7XkM2pR9vTa4Wce"}
```

- `password` 只在平台生成时返回，**只回这一次，平台不保存**，前端显示后提示客户记下来。
- 平台侧规则：8–32 位、同时包含字母和数字、不能有空格和中文；服务商还会按自己的规则再校验。不合规 `72425`（message 是规则说明或服务商原话）。
- 待绑定的邮箱回 `72427`。成功后 `password_set` 变成 `true`。

### 4.5 解析记录（一键添加）

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/mail/mailboxes/:id/dns` | 需要的解析记录 + 现状 + 能不能一键添加 |
| POST | `/api/v1/mail/mailboxes/:id/dns/apply` | 一键添加缺的记录 |

```json
{"domain": "example.com", "unicode_domain": "example.com",
 "records": [
   {"host": "@", "type": "MX", "value": "mx1.mail-mock.example.com", "ttl": 600, "priority": 5,
    "purpose": "mx", "purpose_label": "收信（MX）", "status": "missing"},
   {"host": "@", "type": "TXT", "value": "v=spf1 include:spf.mail-mock.example.com -all", "ttl": 600,
    "purpose": "spf", "purpose_label": "发信验证（SPF）", "status": "ok"},
   {"host": "mail", "type": "CNAME", "value": "webmail.mail-mock.example.com", "ttl": 600,
    "purpose": "webmail", "purpose_label": "网页登录", "status": "conflict", "current": "A 198.51.100.10"},
   {"host": "imap", "type": "CNAME", "value": "imap.mail-mock.example.com", "ttl": 600,
    "purpose": "imap", "purpose_label": "收信服务器（IMAP）", "optional": true, "status": "missing"}
 ],
 "on_platform": true, "one_click": true, "reason": "", "domain_id": 41}
```

- `one_click = true`（域名在本平台、本账号，注册商支持解析记录，用的是注册商默认 DNS，域名已生效）：显示「一键添加」按钮。
- `one_click = false`：**只展示表格让客户自己去加**，`reason` 照原样提示（「域名不在本平台…」「用的是自定义 DNS…」「域名还没生效…」）；
  `on_platform = true` 时可以给个跳到域名解析页（`domain_id`）的入口。
- `status`：`ok` 已添加 / `missing` 没有 / `conflict` 主机记录被占（`current` 是现有的记录，一键添加不会动它，请客户先删）/
  `unknown` 查不了（域名不在本平台）。
- `purpose`：`mx` / `spf` / `dkim` / `dmarc` / `webmail` / `smtp` / `pop3` / `imap` / `verify` / `autodiscover` / `other`，中文见 `purpose_label`。
  `optional = true` 的记录不加也能收发信。

一键添加回：

```json
{"results": [
  {"host": "@", "type": "MX", "value": "mx1.mail-mock.example.com", "ok": true},
  {"host": "@", "type": "TXT", "value": "v=spf1 …", "ok": true, "skipped": true, "message": "已存在"},
  {"host": "mail", "type": "CNAME", "value": "webmail.mail-mock.example.com", "ok": false,
   "message": "主机记录 mail 已有 A 198.51.100.10，请先删掉再添加"}
]}
```

不能一键添加时回 `72428`（message 是原因）。

### 4.6 续费、加用户、升级版本

先报价，再建单，然后走 `POST /api/v1/orders/:id/pay`。三种变更同一时刻只允许一个（有待支付或处理中的回 `72424`，
message 里写明是哪张单；传过付款凭证、在等财务确认的单也算，不想等可以先取消那张单）。

付款时会再核对一次：开单以后邮箱的用户数、版本变了（加用户、升级单还看到期日），这张单不能再按原价付，回 `72430`；
同一个邮箱刚付过的另一张变更单还没办完，回 `72431`。渠道已经把钱收了的，记成「没算进订单」，由管理员退款。

| 方法 | 路径 | body / 参数 |
|---|---|---|
| GET | `/api/v1/mail/mailboxes/:id/quote` | `?action=renew&years=1` / `?action=add_users&add_users=5` / `?action=upgrade&edition_id=2` |
| POST | `/api/v1/mail/renew` | `{"ids": [22, 23], "years": 1, "coupon_code": ""}`（批量） |
| POST | `/api/v1/mail/mailboxes/:id/add-users` | `{"add_users": 5, "coupon_code": ""}` |
| POST | `/api/v1/mail/mailboxes/:id/upgrade` | `{"edition_id": 2, "coupon_code": ""}` |

报价（加用户）：

```json
{"action": "add_users", "amount": "600.00", "unit_price": "120.00", "users": 10, "add_users": 5, "days": 365,
 "formula": "5 用户 × 120.00 × 365 / 365 天",
 "prices": {"first_year": "60.00", "renew": "120.00", "per_user": "120.00", "currency": "CNY"}}
```

报价（升级；`unit_price` 是两个版本每用户单价的差额，`prices` 是新版本的价格）：

```json
{"action": "upgrade", "amount": "600.00", "unit_price": "120.00", "users": 5, "days": 365,
 "formula": "5 用户 × (240.00 − 120.00) × 365 / 365 天",
 "prices": {"first_year": "144.00", "renew": "240.00", "per_user": "240.00", "currency": "CNY"}}
```

报价（续费）：`{"action": "renew", "amount": "600.00", "unit_price": "120.00", "users": 5, "years": 1, "formula": "5 用户 × 续费 120.00 × 1 年", …}`

建单回（`code = 10000`）：

```json
{"order_id": 480, "order_no": "M1795790205978077123", "total_amount": "600.00", "discount_amount": "0.00",
 "payable_amount": "600.00", "item_count": 1}
```

规则：

- 续费：`active` / `expired` 可续；年限按版本范围，续费后到期时间不能超过 10 年（`72406`）。版本停售了也能续费（只要服务商还在、版本行还在、有价格）。
- 加用户、升级：只有 `active` 可做；已过期回 `72429`（先续费）；待绑定回 `72427`。加完的总数不能超过 `max_users`（`72405`）。
- 升级只能升到 `upgrade_to` 里的版本（`72426`，**不能降级**）；服务商不支持升级 `72422`；两个版本单价没有差额 `72404`。
- 付款后异步向服务商提交，失败自动退回这一单的实付。

### 4.7 自动续费

`PUT /api/v1/mail/auto-renew {"ids": [22, 23], "enabled": true}`

回：`{"results": [{"id": 22, "domain": "example.com", "ok": true}, {"id": 23, "domain": "", "ok": false, "code": 72421, "message": "邮箱已失效"}]}`

系统每天在到期前 N 天（后台设置，默认 15 天）给开了自动续费的邮箱续 1 年、扣余额；
余额不足不建单，发「自动续费失败」提醒（每个邮箱每天最多一条），第二天再试。

### 4.8 操作记录

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/mail/tasks` | 我的全部上游操作，筛选 `mailbox_id`、`status`、`action`、`keyword` |
| GET | `/api/v1/mail/mailboxes/:id/tasks` | 某个邮箱的操作 |

任务对象：

```json
{"id": 35, "task_no": "MT1795790205978f961e2", "tenant_id": 1077, "mailbox_id": 22, "order_item_id": 33, "order_id": 478,
 "provider": "mail_mock", "action": "create", "action_label": "开通", "domain": "example.com",
 "status": "success", "upstream_task_id": "MAILMOCK-000001", "submit_seq": 1, "attempts": 0,
 "request": {"domain": "example.com", "edition": "standard", "users": 5, "years": 1},
 "result": {"status": "success", "task_id": "MAILMOCK-000001", "mailbox": {"…": "上游原始结果"}},
 "fail_code": "", "last_error": "", "actor_type": "system", "actor_id": 0, "order_no": "C17957902059610779189",
 "next_run_at": "…", "submitted_at": "…", "finished_at": "…", "created_at": "…", "updated_at": "…",
 "retryable": false, "cancellable": false}
```

任务 `status`：`queued` 等提交 / `running` 执行中 / `polling` 已提交等结果 / `success` / `failed` / `suspended` 挂起 / `cancelled` 管理员取消。
`action`：`create` 开通 / `renew` 续费 / `add_users` 增加用户 / `upgrade` 升级版本 / `change_domain` 换绑域名。
`fail_code`：`insufficient_funds` 上游余额不足 / `domain_unavailable` 域名不能用 / `invalid_request` 服务商不接受这次的配置 /
`not_renewable` 当前不能续费 / `unsupported` 不支持 / `upstream_error` 其它 / `timeout` 上游长时间无结果。

---

## 5. 管理端接口（管理员登录）

邮箱服务商插件的**启用与配置走现有「插件管理」**（`/api/v1/admin/plugins`，类型 `mail_provider`）；
外部 HTTP 邮箱服务商插件在「外部插件」里登记（`/api/v1/admin/external-plugins`），与其它类型一样。

### 5.1 服务商

`GET /api/v1/admin/mail/providers`

```json
{"list": [
  {"name": "mail_mock", "title": "测试邮箱服务商（仅开发测试）", "version": "1.0.0", "enabled": true,
   "external": false, "offline": false, "test_only": true,
   "features": {"upgrade_edition": true, "change_domain": true},
   "editions": [{"code": "standard", "title": "标准版", "description": "适合一般办公收发信", "upgrade_to": ["pro"],
                 "specs": [{"label": "每用户容量", "value": "5G"}]}],
   "min_users": 5, "max_users": 2000, "min_years": 1, "max_years": 5,
   "password_rule": "8–32 位，同时包含字母和数字", "edition_count": 3,
   "description": "只用于开发和测试…"}
]}
```

`editions` 是插件声明的版本；`edition_count` 是后台「版本与价格」里归属它的行数（含停售）。`description` 里有插件自己的说明
（西部数码插件写着「未经真实联调」，后台配置页照原样显示）。

### 5.2 业务设置

| 方法 | 路径 |
|---|---|
| GET | `/api/v1/admin/mail/settings` |
| PUT | `/api/v1/admin/mail/settings` |

```json
{"default_markup": {"type": "percent", "value": "20.00"}, "min_users": 5, "max_users": 1000, "max_years": 5,
 "auto_renew_days_before": 15, "reminder_days": [30, 7, 1], "grace_days": 30,
 "no_refund_notice": "企业邮箱开通后不支持退款，请确认版本、用户数和年限后再下单。开通失败的会自动退回余额。"}
```

| 字段 | 说明 |
|---|---|
| `default_markup` | 默认加价规则：`percent`（按成本百分比，`20` = 加 20%）/ `fixed`（每用户每年成本加固定金额，元） |
| `min_users` | 最少购买用户数（默认 5，1–1000）；与服务商、版本声明的取较大值 |
| `max_users` | 一个邮箱最多用户数（默认 1000）；与服务商、版本声明的取较小值 |
| `max_years` | 一次最多买 / 续几年（1–10） |
| `auto_renew_days_before` | 到期前几天自动续费（1–60） |
| `reminder_days` | 到期提醒档位（1–5 个，每个 1–90 天） |
| `grace_days` | 过期后保留几天可以续费，过了本地标为已关闭（1–180，以服务商同步为准） |
| `no_refund_notice` | 下单页「开通后不退款」提示文案（≤ 300 字） |

PUT 传要改的字段即可，回保存后的完整设置。不合法 `72402` / `72512`。

### 5.3 版本与价格

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/mail/editions` | 全部版本，筛选 `provider`、`enabled`（`1`/`0`） |
| POST | `/api/v1/admin/mail/editions/sync` | 从服务商同步版本与成本价 `{"provider": "mail_mock", "enable_new": false}` |
| PUT | `/api/v1/admin/mail/editions/:id` | 改展示名 / 上下架 / 加价规则 / 手填价 / 用户数范围 / 排序 |
| POST | `/api/v1/admin/mail/editions/batch-enable` | 批量上下架 `{"ids": [1, 2], "enabled": true}` → `{"updated": 2}` |
| DELETE | `/api/v1/admin/mail/editions/:id` | 删除（只影响新购；已有邮箱续费、加用户、升级找不到价格时会提示暂停销售） |

版本对象：

```json
{"id": 1, "provider": "mail_mock", "provider_title": "测试邮箱服务商（仅开发测试）", "provider_ready": true,
 "edition": "standard", "title": "", "description": "", "declared_title": "标准版", "declared": true,
 "effective_title": "标准版", "specs": [{"label": "每用户容量", "value": "5G"}],
 "enabled": true, "cost_currency": "CNY", "cost_first_year": "50.00", "cost_renew": "100.00", "cost_per_user": "100.00",
 "markup_type": "", "markup_value": "0.0000", "effective_markup": {"type": "percent", "value": "20.00"},
 "price_first_year": null, "price_renew": null, "price_per_user": null,
 "prices": {"first_year": "60.00", "renew": "120.00", "per_user": "120.00", "currency": "CNY"},
 "min_users": 0, "max_users": 0, "effective_min_users": 5, "effective_max_users": 1000,
 "upgrade_to": [{"id": 2, "title": "Pro 版"}], "below_cost": [], "sort_order": 10,
 "synced_at": "2026-11-27 22:36:45", "created_at": "…", "updated_at": "…"}
```

- `cost_*`：上游成本（每用户每年，已折本位币；`cost_currency` 是上游报价币种，非 CNY 时按「币种与汇率」折算）。`cost_per_user` 为 0 时每用户单价按续费价算。
- `title` / `description` 空 = 用插件声明的（`declared_title`）；`effective_title` 是实际展示名。`declared = false`：插件已经不再声明这个版本（建议下架）。
- `markup_type` 空 = 用默认规则；`effective_markup` 是实际生效的规则。
- `price_*`：**逐个版本覆盖**的手填价（首年价、续费价、每用户单价），`null` = 按成本加价。
- `prices`：算出来的当前售价（客户看到的就是它）。`below_cost`：售价低于成本的项（`first_year` / `renew` / `per_user`），标红提醒，不拦截。
- `min_users` / `max_users`：版本行自己的限制（0 = 不限），`effective_*` 是和设置、插件声明合起来的实际范围。
- `provider_ready`：服务商插件已启用。

同步规则：插件声明的每个版本一行，新版本默认**停售**（`enable_new = true` 直接上架）；已有的只更新成本价。
回：`{"provider": "mail_mock", "created": ["standard"], "updated": ["pro"], "missing": []}`，`missing` 是后台有、插件已不声明的版本。上游报错 `72511`。

改一个版本（字段都可选；价格传 `""` = 清空手填价；`title`/`description` 传 `""` = 用插件的）：

```json
{"enabled": true, "title": "企业邮箱标准版", "description": "",
 "markup_type": "fixed", "markup_value": "10",
 "price_first_year": "49.90", "price_renew": "", "price_per_user": "110",
 "min_users": 0, "max_users": 0, "sort_order": 10}
```

回 `null`（成功）。金额不合法 `72512`，版本不存在 `72403`。

### 5.4 全部邮箱

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/mail/mailboxes` | 全部客户的邮箱；筛选同 4.1，另加 `tenant_id`、`provider` |
| GET | `/api/v1/admin/mail/mailboxes/:id` | 详情 |
| POST | `/api/v1/admin/mail/mailboxes/:id/sync` | 手动从服务商同步一次（到期时间、用户数、webmail 地址），回最新邮箱对象 |

对象同 4.1，多 `tenant_name`。待绑定 / 开通中的不能同步（`72427` / `72421`），上游报错 `72511`。

### 5.5 邮箱订单与上游任务

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/mail/orders` | 全部邮箱订单行（含任务状态），筛选同 3.2，另加 `tenant_id` |
| GET | `/api/v1/admin/mail/orders/:order_id` | 一张订单的邮箱部分 |
| GET | `/api/v1/admin/mail/tasks` | 全部上游任务，筛选 `status`（如 `suspended`）、`action`、`keyword`（域名 / 任务号 / 上游任务号）、`tenant_id`、`mailbox_id` |
| POST | `/api/v1/admin/mail/tasks/:id/retry` | 挂起任务**一键重试** |
| POST | `/api/v1/admin/mail/tasks/:id/cancel` | 放弃挂起任务并给客户退款 `{"reason": "上游确认未开通"}` |

任务对象同 4.8，多 `tenant_name`，以及按钮开关 `retryable`、`cancellable`。

- 重试：上游余额不足挂起的 → 换新幂等键重新提交（`submit_seq + 1`）；长时间无结果挂起的 → 保留上游任务号继续轮询。
  失败的「换绑域名」任务也可以重试。其它状态 `72501`。
- 取消：只对挂起的任务；订单行判失败并退回余额。
- 任务挂起会通知运营（钉钉 / 企微 / Webhook + 官网「联系我们」里的客服邮箱，事件 `mail.task_suspended`）。

---

## 6. 通知事件

后台「邮件模板 / 发送设置」里能看到「企业邮箱」分类（出厂邮件模板已种；站内信文案在 `pkg/i18n/locales` 的 `notice.mail_*`）：

| 事件 | 发给 | 时机 |
|---|---|---|
| `mail.opened` | 客户 | 开通成功（提示先设管理员密码、再加解析） |
| `mail.renewed` | 客户 | 续费成功 |
| `mail.updated` | 客户 | 加用户 / 升级版本 / 换绑域名成功 |
| `mail.task_failed` | 客户 | 开通 / 续费 / 加用户 / 升级 / 换绑失败（含退款说明） |
| `mail.domain_rejected` | 客户 | 开通时服务商说域名不能用，邮箱退回待绑定（不退款） |
| `mail.expiring` | 客户 | 到期前 30 / 7 / 1 天（后台可改档位），每档一次 |
| `mail.expired` | 客户 | 过期当天 |
| `mail.auto_renew_failed` | 客户 | 自动续费没成功（余额不足等） |
| `mail.task_suspended` | 运营 | 上游余额不足 / 长时间无结果挂起 |

全局搜索（顶栏）里多了「企业邮箱」一类（`type = "mail"`），按域名 / 版本名搜本人的邮箱，`extra.mailbox_id` 跳详情。

---

## 7. 测试用服务商 `mail_mock`

只用于开发和测试，不连任何真实服务商，**默认不启用**（在「插件管理」里打开），生产环境默认拒绝使用（配置「允许在生产环境使用」只该在演示站打开）。
启用后到「版本与价格」点同步（建议 `enable_new = true`），整条链路就能跑通。

| 怎么触发 | 行为 |
|---|---|
| 版本 | 标准版（可升 Pro）、Pro 版、外贸版；成本 每用户每年 首年 50 / 续费 100、120 / 200、150 / 180 |
| 域名第一段含 `taken` | 绑定 / 加车结算时显示「已开通过企业邮箱」，不能开 |
| 第一段 `fail` 开头 | 能过检查，但开通任务最终失败（测失败退款） |
| 第一段 `reject` 开头 | 能过检查，开通时服务商说域名不能用（测退回待绑定、不退款） |
| 配置「模拟上游余额不足」= 提交时 / 任务执行时 | 开通、续费、加用户、升级因上游余额不足失败 → 挂起，测一键重试 |
| 配置「任务轮询几次才出结果」 | `0` = 提交即完成；N = 前 N 次查询返回处理中 |
| 解析记录 | MX ×2、SPF、mail CNAME、imap CNAME（可选），值都是 `*.mail-mock.example.com` |

状态存在 `plugin_kv` 表（键 `mail_mock:state`），重启不丢。

---

## 8. 错误码（72400–72599）

| code | 含义 |
|---|---|
| 72401 | 企业邮箱暂未开通 |
| 72402 | 参数不正确 |
| 72403 | 版本不存在或已停售 |
| 72404 | 该版本暂未定价 / 升级没有差价 |
| 72405 | 用户数不在允许范围（message 带范围） |
| 72406 | 年限不正确 |
| 72407 | 域名格式不正确 |
| 72408 | 域名已绑定了企业邮箱 / 有待支付或处理中的开通单 / 车里重复 |
| 72409 | 该域名不能开通企业邮箱（message 带服务商原因） |
| 72410 | 建单失败 |
| 72420 | 邮箱不存在 |
| 72421 | 当前状态不能执行该操作 |
| 72422 | 服务商不支持该功能（升级 / 换绑） |
| 72423 | 服务商操作失败（message 带原话） |
| 72424 | 已有同类操作在处理中或待支付 |
| 72425 | 管理员密码不符合要求（message 带规则） |
| 72426 | 不能升级到该版本（不能降级） |
| 72427 | 请先绑定域名 |
| 72428 | 不能一键添加解析（message 带原因） |
| 72429 | 邮箱已过期，先续费 |
| 72430 | 付款时：开单以后邮箱的用户数、版本或到期日变了，这张单不能再付，取消后重新下单 |
| 72431 | 付款时：同一个邮箱刚付过的另一张变更单还没办完，办完再付 |
| 72500 | 任务不存在 |
| 72501 | 任务当前状态不能重试 / 取消 |
| 72510 | 邮箱服务商插件不存在或未启用 |
| 72511 | 同步失败（message 带上游原话） |
| 72512 | 价格或加价规则不合法 |
| 72513 | 保存失败 |
| 66720 | 购物车：不支持的条目类型（该业务未启用） |

还会遇到的现有码：`66700` 购物车成功、`66705` 购物车为空、`66790` 未识别到租户、`10003` 请求格式不对、
`60730` 等优惠券码、`110005` 订单不存在、`60610` 余额不足（付款时）。
