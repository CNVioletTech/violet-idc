# 新控制台配套接口（2026-12）

六块：访问密钥、实例过户、顶栏全局搜索、工单附件、跨实例操作记录、产品线。
前端照这份写页面；与代码不一致时以代码为准（文末列了各块的源码位置）。

## 0. 通用约定

**鉴权**

| 前缀 | 鉴权 |
|---|---|
| `/api/v1/...` | 客户登录态（`Authorization: Bearer <用户 JWT>`）。子账号限权照旧：只读 / 财务子账号除下文注明的接口外只能 GET。例外：`GET /api/v1/product-lines` 访客可调 |
| `/api/v1/admin/...` | 管理员登录态 + 接口权限点（`admin:<路径段>:<方法>`，已补进 seedmenu，角色里可勾选） |
| `/api/open/v1/...` | 开放 API 的 HMAC 签名，见 `docs/open-api.md` |

**响应**

成功：

```json
{ "code": 10000, "success": true, "message": "操作成功", "data": { } }
```

分页接口的 `data` 统一是 `{ "list": [...], "count": 总数 }`，入参 `page`（从 1 开始）、`limit`。

失败：HTTP 200 + `success: false` + 业务码（只有登录失效是 HTTP 401）。部分接口失败时 `data` 里带补充信息（下文注明）。

```json
{ "code": 72690, "success": false, "message": "请输入关键词" }
```

**时间**：字符串 `YYYY-MM-DD HH:MM:SS`（服务器时区），空串表示没有。
**金额**：字符串、两位小数，如 `"59.90"`。
**模块开关**：控制台配套接口 `APP_MODULE_CONSOLE_ENABLED`（产品线客户端列表除外，它始终在）；访问密钥 `APP_MODULE_ACCESS_KEY_ENABLED`、实例过户 `APP_MODULE_INSTANCE_TRANSFER_ENABLED`（这两项是商业版功能）。默认全开；关掉后对应路由不注册（404）。

**错误码段 72600–72769**

| 段 | 功能 |
|---|---|
| 72601–72614 | 访问密钥 |
| 72641–72670 | 实例过户 |
| 72690–72692 | 全局搜索 |
| 72700–72710 | 工单附件 |
| 72730–72731 | 跨实例操作记录 |
| 72740–72749 | 产品线 |

各码文案见每节末尾；`pkg/i18n/locales/{zh,en}.json` 有中英文。

---

## 1. 访问密钥（商业版）

客户自助管理开放 API 密钥。签名方法、能调的开放接口、权限范围对应关系见 `docs/open-api.md` 第 10 节。

### 1.1 密钥对象 `AccessKey`

```json
{
  "id": 31,
  "key_id": "ck_3f9c1d2e4b5a6c7d8e9f0a1b",
  "remark": "对账脚本",
  "source": "console",
  "scopes": ["read", "trade"],
  "ip_whitelist": ["198.51.100.0/24", "198.51.100.20"],
  "status": 1,
  "disabled_by": "",
  "last_used_at": "2026-12-01 10:20:30",
  "created_at": "2026-11-30 09:00:00",
  "created_by": { "id": 12, "name": "alice" },
  "editable": true
}
```

| 字段 | 说明 |
|---|---|
| `key_id` | 访问密钥以 `ck_` 开头；代理商供货密钥以 `ak_` 开头 |
| `source` | `console`：在本页创建的访问密钥；`reseller`：代理商中心建的供货密钥（本页只读展示，`editable=false`，改动请去代理商中心） |
| `scopes` | 权限范围，见下表；`read` 恒在 |
| `ip_whitelist` | 来源 IP / CIDR，规范化后存（CIDR 存网络地址），空数组 = 不限 |
| `status` | `1` 启用 / `2` 停用 |
| `disabled_by` | `""` / `user`（客户自己停的）/ `admin`（平台停的，客户不能自行启用） |
| `last_used_at` | 从未用过为空串 |
| `editable` | 当前登录人能不能改这把（前端置灰按钮用） |

**权限范围 `scopes` 枚举**

| key | 名称 | 含义 |
|---|---|---|
| `read` | 只读 | 所有查询接口（恒有） |
| `manage` | 管理资源 | 开关机、重装、改密码、快照等不产生费用的写操作 |
| `trade` | 交易权限 | 下单、支付、续费、升配、退订、自动续费开关 |

`manage` 与 `trade` 互不包含。谁能授什么：所有者 / 管理员子账号三项都能授；财务、只读子账号只能授 `read`。
受限子账号（财务、只读）在本页只看得到、只管得了自己建的密钥。

### 1.2 `GET /api/v1/access-keys` 列表

无参数，不分页（每个客户最多几十把）。

```json
{
  "list": [ /* AccessKey */ ],
  "meta": {
    "limit": 20,
    "used": 3,
    "grantable_scopes": ["read", "manage", "trade"],
    "scopes": [
      { "key": "read", "label": "只读" },
      { "key": "manage", "label": "管理资源" },
      { "key": "trade", "label": "交易权限" }
    ]
  }
}
```

`meta.used` 是本客户全部密钥数（含看不到的同事的、含代理商密钥），与 `limit` 比较即可判断还能不能建。
`grantable_scopes` 是当前登录人能勾选的范围。

### 1.3 `POST /api/v1/access-keys` 创建

```json
{ "remark": "对账脚本", "scopes": ["trade"], "ip_whitelist": ["198.51.100.0/24"] }
```

`scopes` 不传 = 只读。返回 `AccessKey` 加 `secret`：

```json
{ "id": 31, "key_id": "ck_…", "secret": "64 位十六进制串", "scopes": ["read", "trade"], "...": "..." }
```

**`secret` 只在这里出现一次**，之后任何接口都不再返回；页面上要醒目提示复制保存。

### 1.4 `PUT /api/v1/access-keys/:id` 修改

字段都可选，不传不改：

```json
{ "remark": "新备注", "scopes": ["manage"], "ip_whitelist": [] }
```

`ip_whitelist: []` 表示改成不限。返回更新后的 `AccessKey`（无 secret）。
不能授超过自己的范围，也不能授超过**创建人**当前角色的范围（否则调用时也会被截掉）。

### 1.5 启用 / 停用 / 重置 / 删除

| 方法 | 路径 | 返回 |
|---|---|---|
| POST | `/api/v1/access-keys/:id/enable` | `AccessKey`（已是启用直接成功） |
| POST | `/api/v1/access-keys/:id/disable` | `AccessKey`（已是停用直接成功） |
| POST | `/api/v1/access-keys/:id/reset-secret` | `AccessKey` + `secret`（旧 secret 立即失效，新的只给这一次） |
| DELETE | `/api/v1/access-keys/:id` | `null`（不可恢复） |

### 1.6 `GET /api/v1/access-keys/logs` 操作记录

分页（`page`、`limit` ≤ 100）。受限子账号只看自己做的。

```json
{
  "list": [
    {
      "id": 501, "tenant_id": 9, "actor_type": "user", "actor_id": 12, "actor_name": "alice",
      "ip": "198.51.100.8", "category": "access_key", "action": "create",
      "target_id": 31, "target_label": "ck_3f9c…", "detail": { "remark": "对账脚本", "scopes": ["read","trade"], "ip_whitelist": [] },
      "created_at": "2026-11-30 09:00:00"
    }
  ],
  "count": 1
}
```

`action` 枚举：`create` 创建、`update` 修改（`detail` 里只有改了的字段）、`disable` 停用、`enable` 启用、`reset_secret` 重置、`delete` 删除、`admin_disable` 平台停用、`admin_enable` 平台恢复。
`actor_type`：`user` / `admin`。

### 1.7 管理端

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/access-keys` | 全部客户的密钥。参数：`tenant_id`、`keyword`（key_id / 备注 / 客户名称模糊）、`status`（1/2）、`source`（console/reseller）、`page`、`limit`。条目是 `AccessKey` 加 `tenant_id`、`tenant_name`，`editable` 恒为 false |
| POST | `/api/v1/admin/access-keys/:id/disable` | 平台停用（`disabled_by=admin`，客户不能自行启用） |
| POST | `/api/v1/admin/access-keys/:id/enable` | 平台恢复 |
| GET | `/api/v1/admin/access-keys/logs` | 操作记录。参数：`tenant_id`、`key_id`（密钥的 `id`）、`page`、`limit` |
| GET | `/api/v1/admin/access-keys/settings` | `{ "max_per_tenant": 20 }` |
| PUT | `/api/v1/admin/access-keys/settings` | body 同上，取值 1–1000。同一个值也在「系统配置」页（键 `access_key.max_per_tenant`） |

### 1.8 错误码

| code | 文案 |
|---|---|
| 72601 | 访问密钥不存在（别人的密钥、受限子账号看不到的密钥也回这个） |
| 72602 | 访问密钥数量已达上限 |
| 72603 | 权限范围不合法 |
| 72604 | 不能授予超过你自己权限的范围 |
| 72605 | 来源 IP 格式不对，请填写 IP 或 CIDR |
| 72606 | 备注太长（最多 64 个字） |
| 72607 | 只能管理自己创建的密钥（预留；目前受限子账号操作别人的密钥统一回 72601） |
| 72608 | 保存失败，请稍后再试 |
| 72609 | 用户身份缺失 |
| 72610 | 这把密钥已被平台停用，请联系客服 |
| 72611 | 设置取值不合法 |
| 72612 | 来源 IP 最多 20 条 |
| 72614 | 这把密钥是代理商供货密钥，请在代理商中心管理 |

---

## 2. 实例过户（商业版）

A 把一台实例转给 B：A 发起 → B 看到续费价、到期时间后接受才生效；A 在 B 处理前可撤回；72 小时没人处理自动失效；平台可强制取消。第一版不收转让费。

站点开关：站点信息 › 功能开关 `features.instance_transfer`（`/api/v1/site/bootstrap` 的 `site["features.instance_transfer"]`，`"false"` 表示关）。关掉后发起、接受一律回 72641，列表和详情照常能看。

### 2.1 过户对象 `Transfer`

```json
{
  "id": 88,
  "transfer_no": "TR202612011030150427",
  "status": "pending",
  "direction": "incoming",
  "instance": {
    "id": 1203, "name": "web-01", "instance_no": "INS1795767515000",
    "product_name": "通用型云服务器", "resource_type_id": 12, "product_line": "rt-12",
    "status": 1, "billing_cycle": "monthly", "renewal_price": "59.90",
    "expires_at": "2026-12-20 23:59:59", "auto_renew": true, "live": true
  },
  "target_hint": "",
  "from_name": "张***丰",
  "remark": "公司内部调整",
  "deadline": "2026-12-04 10:30:15",
  "created_at": "2026-12-01 10:30:15",
  "handled_at": "",
  "handle_note": "",
  "actions": { "cancel": false, "accept": true, "reject": true },
  "voided_invoice_ids": []
}
```

| 字段 | 说明 |
|---|---|
| `status` | 见下表 |
| `direction` | `outgoing` 我发起的 / `incoming` 转给我的 |
| `instance.live` | `true`：实时数据（待处理期间，或我现在就是实例主人）；`false`：发起时的快照（过户完成后 A 回头看，只能看到当时的样子） |
| `instance.renewal_price` | 续费单周期价（与续费 / 自动续费同一口径），配合 `billing_cycle` 显示"59.90 元/月" |
| `instance.billing_cycle` | `monthly` / `quarterly` / `semi_annually` / `annually` / `biennially` / `triennially` 等 |
| `target_hint` | 只给发起方：自己填的对方标识，已打码（`u***@example.com`、`138****8000`、`a***e`） |
| `from_name` | 只给接收方：发起方客户名称，已打码 |
| `deadline` | 处理截止时间（发起 + 72 小时） |
| `handle_note` | 平台取消时的原因；接受时发现实例已不在发起方名下（被管理员转走等），自动按 `admin_cancelled` 关单，`handle_note` 为 `instance_owner_changed` |
| `actions` | 当前登录人能做的操作（只有所有者 / 管理员子账号为 true） |
| `voided_invoice_ids` | 只给发起方：生效时作废的账单 ID |
| `may_restart` | 待处理时才可能为 true：接受以后机器会关机重启一次，内网 IP 也可能变 |

**状态 `status` 枚举**

| 值 | 含义 |
|---|---|
| `pending` | 待对方接受 |
| `accepted` | 已接受（已生效） |
| `rejected` | 对方已拒绝 |
| `cancelled` | 发起方已撤回 |
| `expired` | 超过 72 小时没人处理，已失效 |
| `admin_cancelled` | 被平台取消 |

### 2.2 `GET /api/v1/instance-transfers/check?service_instance_id=` 发起前预检

不落库，给"过户"按钮决定能不能点、点不了时列出原因：

```json
{
  "transferable": false,
  "reasons": [
    { "code": 72657, "message": "这台实例有未完成的订单，请先支付或取消" },
    { "code": 72661, "message": "实例有待生效的降配，生效后再过户" }
  ],
  "may_restart": false
}
```

`may_restart=true`：这台机器过户以后要到上游改归属，机器会关机重启一次，内网 IP 也可能变。发起和接受之前都要写明（`Transfer` 里也有这个字段，只在待处理时为 true）。

实例不是自己的回 72643。只读 / 财务子账号能查，但 `reasons` 里会多一条 72667（无权发起）。

### 2.3 `POST /api/v1/instance-transfers` 发起

```json
{ "service_instance_id": 1203, "target": "partner@example.com", "remark": "公司内部调整" }
```

`target`：对方的登录账号、手机号或邮箱（邮箱不区分大小写；纯数字先按手机找，找不到再按账号找）。
`remark` 可选，最多 200 字，接收方看得到。成功返回 `Transfer`（`direction=outgoing`）。

失败时若是"不能过户"类原因，`data.reasons` 列出全部原因（与预检同格式），`code` 是第一条：

```json
{ "code": 72657, "success": false, "message": "…", "data": { "reasons": [ { "code": 72657, "message": "…" } ] } }
```

为了不暴露对方信息：对方不存在、是别家的子账号、账号被冻结 / 注销 / 未激活，一律回 72646。

### 2.4 列表

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/instance-transfers/outgoing` | 我发起的。参数 `status`（可选，枚举见上）、`page`、`limit`（≤ 50） |
| GET | `/api/v1/instance-transfers/incoming` | 转给我的。「待我接受」传 `status=pending` |
| GET | `/api/v1/instance-transfers/:id` | 详情（双方都能看，别人回 72642） |

打开列表时会顺手把本客户相关、已超时的过户关掉（并发通知），所以列表里的状态是准的。

### 2.5 操作

| 方法 | 路径 | 谁能做 | 返回 |
|---|---|---|---|
| POST | `/api/v1/instance-transfers/:id/cancel` | 发起方（所有者 / 管理员子账号） | `Transfer` |
| POST | `/api/v1/instance-transfers/:id/accept` | 接收方（所有者 / 管理员子账号） | `Transfer`（`status=accepted`） |
| POST | `/api/v1/instance-transfers/:id/reject` | 接收方 | `Transfer` |

接受时会**重新检查一遍**所有不能过户的条件（发起后才出现的未付订单、欠费等），不满足回对应错误码 + `data.reasons`，过户保持待处理。
已超时的回 72645（同时置为 `expired`）；已处理的回 72644；发起方点接受、接收方点撤回回 72667。
接收方账号被冻结时接受会被租户状态闸拦下（沿用全站的冻结错误码）。

**生效时做的事**（一个事务）：
1. 作废发起方名下、只含这台实例且分文未付的待支付账单（备注写 `[void] 实例过户 <单号>`）；
2. 实例改归接收方。附加资源（规格里的增值服务、附加 IP、实例配置项）、自动续费开关都挂在实例上，一起过去；监控数据、未处理的优化建议跟着走；
3. 过户单置为 `accepted`。

机器开在客户自己的上游用户名下的渠道（`may_restart=true` 的），同一个事务里落一条后台任务，随后到上游改归属：
做完之前新主人的实例带 `sync_pending.verb=transfer`，双方在这个渠道下都不能打开上游面板（动作置灰，点了回 68232）。

之后双方的实例操作记录各多一条（发起方 `transfer.out`，接收方 `transfer.in`）。

### 2.6 不能过户的情况

| code | 情况 |
|---|---|
| 72651 | 实例还没开通（status=0） |
| 72652 | 实例已暂停或被冻结（status=2） |
| 72653 | 实例已过期（status=3） |
| 72654 | 实例已退订（status=4） |
| 72664 | 不是包年包月（预付费）实例：按量 / 后付费的未出账用量按出账时的归属记账，中途换主人会让对方替你付钱 |
| 72655 | 有欠费：实例计费状态为欠费 / 宽限期，或有逾期账单，或账号处于欠费状态 |
| 72656 | 账号已冻结 |
| 72657 | 实例有未完成（待支付）的订单：新购、续费、升降配单都算 |
| 72658 | 有与其他实例合并、或已部分支付的未结账单（这种没法只作废这台的部分），请先结清 |
| 72659 | 正在变配（变配任务排队 / 执行中 / 失败待重试） |
| 72660 | 有进行中的其他任务（开通、续费、暂停等） |
| 72661 | 有待下周期生效的降配 |
| 72662 | 购买订单经魔方对接进货，或经代理商供货密钥下单：实例绑定了下游系统的主机编号，换主人后上游回推会推错人。客户自己用访问密钥下的单不算 |
| 72663 | 发起方是审核通过的代理商：实例现价按代理折扣定、续费沿用现价，转给普通客户等于把代理价一起转出去 |
| 72648 | 这台实例已有待处理的过户 |
| 72641 | 功能已关闭 |
| 72667 | 无权发起（只读 / 财务子账号） |

### 2.7 通知

双方都收站内信 + 邮件（走后台通知模板，事件可在「邮件模板」里改文案）：

| 事件 | 发给 | 时机 |
|---|---|---|
| `instance.transfer_incoming` | 接收方 | 有人发起过户 |
| `instance.transfer_outgoing` | 发起方 | 自己发起了过户 |
| `instance.transfer_done_out` | 发起方 | 对方已接受，实例已转出 |
| `instance.transfer_done_in` | 接收方 | 实例已转入 |
| `instance.transfer_closed_out` | 发起方 | 被拒 / 已撤回 / 超时 / 平台取消（变量 `{result}` 说明是哪种） |
| `instance.transfer_closed_in` | 接收方 | 同上 |

模板变量：`name`（实例名）、`transfer_no`、`deadline`、`expires_at`、`renewal_price`、`billing_cycle`（中文）、`result`。

### 2.8 管理端

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/instance-transfers` | 全部过户记录。参数：`status`、`tenant_id`（发起或接收方）、`service_instance_id`、`keyword`（单号精确 / 实例名模糊）、`page`、`limit` |
| GET | `/api/v1/admin/instance-transfers/:id` | 详情 |
| POST | `/api/v1/admin/instance-transfers/:id/cancel` | 强制取消待处理的过户，body `{ "reason": "客户投诉" }`（可选，≤ 200 字） |
| GET | `/api/v1/admin/instance-transfers/settings` | `{ "enabled": true }` |
| PUT | `/api/v1/admin/instance-transfers/settings` | body 同上；与站点信息里的开关是同一个键 |

管理端条目（不打码）：

```json
{
  "id": 88, "transfer_no": "TR202612011030150427", "status": "pending",
  "instance": { "id": 1203, "name": "web-01", "instance_no": "INS…", "billing_cycle": "monthly", "renewal_price": "59.90", "expires_at": "2026-12-20 23:59:59", "live": false, "...": "..." },
  "from": { "tenant_id": 9, "name": "张三丰" }, "to": { "tenant_id": 15, "name": "示例科技" },
  "from_user_id": 12, "to_user_id": 40, "target_hint": "p***@example.com", "remark": "…",
  "deadline": "…", "created_at": "…", "handled_at": "", "handled_by_type": "", "handled_by_id": 0,
  "handle_note": "", "voided_invoice_ids": [], "can_cancel": true
}
```

`handled_by_type`：`user` / `admin` / `system`（超时）。

### 2.9 其余错误码

| code | 文案 |
|---|---|
| 72642 | 过户记录不存在 |
| 72643 | 实例不存在 |
| 72644 | 这条过户已处理，不能再操作 |
| 72645 | 这条过户已超时失效 |
| 72646 | 未找到可接收过户的账号 |
| 72647 | 不能过户给自己 |
| 72649 | 请填写对方的账号、手机或邮箱 |
| 72650 | 过户失败，请稍后再试 |
| 72666 | 留言太长（最多 200 个字） |
| 72668 | 设置取值不合法 |
| 72669 | 用户身份缺失 |
| 72670 | 有还没处理的退款申请，处理完才能过户 |

---

## 3. 顶栏全局搜索

### 3.1 `GET /api/v1/search` 客户端

| 参数 | 说明 |
|---|---|
| `keyword` | 必填，最多 64 字 |
| `types` | 可选，逗号分隔只搜这几类，如 `instance,order` |
| `limit` | 每类最多几条，默认 5，最大 10 |

```json
{
  "keyword": "web",
  "groups": [
    {
      "type": "instance", "label": "实例",
      "items": [
        {
          "type": "instance", "id": 1203, "title": "web-01",
          "subtitle": "INS1795767515000 · 198.51.100.20 · 通用型云服务器 · 运行中",
          "extra": { "instance_id": 1203, "instance_no": "INS1795767515000", "resource_type_id": 12,
                     "product_line": "rt-12", "status": 1, "ip": "198.51.100.20" }
        }
      ]
    },
    { "type": "order", "label": "订单", "items": [ { "type": "order", "id": 501, "title": "SO2026…", "subtitle": "续费 · 59.90 元 · 待支付 · 2026-12-01 10:00", "extra": { "order_id": 501, "order_no": "SO2026…", "status": 0 } } ] }
  ]
}
```

没结果的类型不出现在 `groups` 里；`groups` 按固定顺序：实例、域名、企业邮箱、订单、账单、工单、帮助文档（以后注册的类型插在中间）。

**客户端类型与匹配规则**

| type | 匹配 | extra（跳转用） |
|---|---|---|
| `instance` | 名称、实例编号（identifier）、主 IP、附加 IP / IPv6（包含即中）、实例 ID（纯数字或 `#12`）；已退订的排在后面 | `instance_id`、`instance_no`、`resource_type_id`、`product_line`（按它找产品线、选面板）、`status`、`ip` |
| `order` | 订单号（精确优先，再包含） | `order_id`、`order_no`、`status` |
| `invoice` | 账单号 | `invoice_id`、`invoice_no`、`status` |
| `ticket` | 标题、工单号；只读 / 财务子账号只搜得到自己提的 | `ticket_id`、`ticket_no`、`status` |
| `domain` | 域名（`name` / `unicode_name` 包含即中；域名模块提供，模块没编进来就没有这一类） | `domain_id`、`name`、`unicode_name`、`status` |
| `mail` | 企业邮箱（域名 / 版本名包含即中；企业邮箱模块提供，模块没编进来就没有这一类） | `mailbox_id`、`domain`、`unicode_domain`、`status` |
| `kb` | 帮助文档（已发布）标题 | `article_id` |

`GET /api/v1/search/types` 返回 `{ "list": [ { "type": "instance", "label": "实例" }, ... ] }`。

### 3.2 `GET /api/v1/admin/search` 管理端

参数同上。结果类型按管理员的权限点过滤：没有某类列表页的查看权限就搜不到那一类，全都没有就是空数组。接口本身任何管理员都能调（免权限点）。

| type | 匹配 | 需要的权限点 | extra |
|---|---|---|---|
| `customer` | 用户名 / 邮箱 / 手机精确优先，再按用户名、昵称、邮箱、手机、客户名称、公司名称包含 | `admin:tenants:get`（租户-查看） | `tenant_id`、`user_id`、`status` |
| `instance` | 同客户端（全平台） | `admin:service-instances:get` | 同客户端 + `tenant_id` |
| `order` | 订单号 | `admin:orders:get` | 同客户端 + `tenant_id` |
| `ticket` | 标题、工单号 | `admin:tickets:get` | 同客户端 + `tenant_id` |

管理端的 `subtitle` 末尾带客户名称。`GET /api/v1/admin/search/types` 返回当前管理员能搜的类型。

### 3.3 扩展

后端新模块在自己的包里调 `search_service.RegisterUserSource` / `RegisterAdminSource` 接入（域名已接：`biz/service/domain_service/search_source.go`，`type=domain`、`Order: 25`；企业邮箱已接：`biz/service/mail_service/productline.go`，`type=mail`），前端按 `type` 认图标和跳转即可。

### 3.4 错误码

| code | 文案 |
|---|---|
| 72690 | 请输入关键词 |
| 72691 | 关键词太长（最多 64 个字） |
| 72692 | 用户身份缺失 |

---

## 4. 工单附件

### 4.1 流程

1. 选文件时逐个 `POST /api/v1/ticket-attachments`（multipart，字段名 `file`）上传，拿到附件 ID；
2. 新建工单 `POST /api/v1/tickets` 或回复 `POST /api/v1/tickets/:id/reply` 时，`attachments` 传**附件 ID 数组的 JSON 串**：

```json
{ "title": "无法登录", "content": "见截图", "attachments": "[12,13]" }
```

3. 工单详情 `GET /api/v1/tickets/:id`：`ticket.attachments` 是正文附件、`replies[].attachments` 是每条回复的附件，都是**附件对象数组的 JSON 串**（没有附件为空串）：

```json
"[{\"id\":12,\"name\":\"截图.png\",\"size\":20480,\"mime\":\"image/png\",\"kind\":\"image\"}]"
```

4. 展示 / 下载：用下面的下载接口，不要拼 `/uploads/` 地址（附件不在公开目录里）。

管理端回复 `POST /api/v1/admin/tickets/:id/reply` 同样的 `attachments` 写法，上传走 `/api/v1/admin/ticket-attachments`。

上传了但没提交的附件 7 天后自动清理；同一个附件只能挂一次；别人传的附件 ID 填进来整条请求失败（72706）。
老格式 `[{"name","url","size"}]` 仍兼容（不建议再用）。

### 4.2 附件对象

| 字段 | 说明 |
|---|---|
| `id` | 附件 ID |
| `name` | 原文件名（图片扩展名与实际类型不符时按实际类型改过） |
| `size` | 字节 |
| `mime` | 服务端判定的类型 |
| `kind` | `image`（可预览）/ `file` |

### 4.3 限制 `GET /api/v1/ticket-attachments/policy`

```json
{
  "max_size_bytes": 3145728, "max_size_mb": 3, "max_count": 5,
  "image_exts": ["gif", "jpeg", "jpg", "png", "webp"],
  "doc_exts": ["csv", "doc", "docx", "pdf", "ppt", "pptx", "rar", "txt", "xls", "xlsx", "zip"]
}
```

`max_count` 是一个工单正文或一条回复最多带几个。`max_size_bytes` 是实际生效值：配置值再被服务器请求体上限（默认 4 MiB，`APP_SERVER_MAX_REQUEST_BODY_SIZE`）压一道。
管理端同名接口 `GET /api/v1/admin/ticket-attachments/policy`（免权限点）。

### 4.4 上传 `POST /api/v1/ticket-attachments`

multipart，字段 `file`。返回附件对象。只有能回复工单的角色能传（只读 / 财务子账号被子账号限权挡住）。
图片按文件头认真实类型（改个扩展名的 HTML 进不来）；SVG、可执行文件不收。

### 4.5 下载

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/ticket-attachments/:id` | 带登录态下载（前端用 blob 方式取）。图片 `Content-Disposition: inline`，其余 `attachment` |
| GET | `/api/v1/ticket-attachments/:id/link` | 现签一个 5 分钟有效的地址：`{ "url": "/api/v1/ticket-files/<令牌>", "expires_at": "…" }`，给 `<img src>` 预览、`<a download>` 用 |
| GET | `/api/v1/ticket-files/:token` | 短链下载，不要登录态；过期或篡改回 72707 |
| GET | `/api/v1/admin/ticket-attachments/:id` | 管理端下载 |
| GET | `/api/v1/admin/ticket-attachments/:id/link` | 管理端短链 |

权限：客户只能下载自己租户工单的附件（只读 / 财务子账号只能下自己提的工单的）；还没提交的附件只有上传人自己能下（上传后预览）。
管理员要同时有「工单附件-下载」与「工单-详情」两个权限点。看不了一律回 72704，不区分"没有"和"没权限"。

### 4.6 管理端设置

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/ticket-attachments/settings` | `{ "max_size_mb": 3, "max_count": 5, "effective_max_size_bytes": 3145728 }` |
| PUT | `/api/v1/admin/ticket-attachments/settings` | body `{ "max_size_mb": 3, "max_count": 5 }`，取值 1–100 / 1–20。也在「系统配置」页（键 `ticket.attachment_max_mb`、`ticket.attachment_max_count`） |

### 4.7 错误码

| code | 文案 |
|---|---|
| 72700 | 请选择要上传的文件 |
| 72701 | 不支持的文件类型 |
| 72702 | 文件超过大小上限 |
| 72703 | 附件数量超过上限（一条消息超过 `max_count`；或 24 小时内攒了 60 个没提交的附件） |
| 72704 | 附件不存在 |
| 72705 | 附件上传失败 |
| 72706 | 附件参数不对，或附件已被使用 |
| 72707 | 下载链接已失效，请重新获取 |
| 72708 | 读取附件失败 |
| 72709 | 设置取值不合法 |
| 72710 | 用户身份缺失 |

---

## 5. 跨实例操作记录

### 5.1 `GET /api/v1/instance-activities`

本客户所有实例的操作记录，新→旧，分页。

| 参数 | 说明 |
|---|---|
| `resource_type_id` | 产品线（资源类型 ID），每条产品线自己的「操作记录」页传它 |
| `service_instance_id` | 某台实例 |
| `group` | 操作类型分组，枚举见 5.2 |
| `actor_type` | `user` 客户 / `admin` 平台 / `system` 系统 / `openapi` 访问密钥 |
| `start` / `end` | `YYYY-MM-DD` 或 `YYYY-MM-DD HH:MM:SS`；`end` 只给日期时含当天 |
| `page` / `limit` | `limit` ≤ 100 |

```json
{
  "list": [
    {
      "id": 9001, "created_at": "2026-12-01 10:00:00",
      "action": "power.reboot", "action_label": "重启", "group": "power",
      "result": "ok", "error": "", "duration_ms": 820,
      "actor": { "type": "user", "name": "alice" }, "ip": "198.51.100.8",
      "params": { "action": "reboot" },
      "instance": { "id": 1203, "name": "web-01", "instance_no": "INS1795767515000",
                    "resource_type_id": 12, "product_line": "rt-12", "owned": true }
    }
  ],
  "count": 1
}
```

| 字段 | 说明 |
|---|---|
| `action` | 原始动作名（`资源.动词`）；`action_label` 是中文名，没有对应中文时等于 `action` |
| `result` | `ok` / `fail`；失败时 `error` 是原因（平台管理员的操作只给业务文案，比如「操作执行失败」，不给渠道原话；其它的去掉了地址和 IP） |
| `actor` | 平台管理员显示为「平台管理员」、`ip` 为空；系统动作显示「系统」或上游名称；访问密钥显示「访问密钥 ck_xxx」 |
| `params` | 请求参数（密码类字段已打码为 `***`）；平台管理员的操作为空对象；系统动作只给 `transfer_no`、`voided_invoice_ids`、`status`、`billing_state`、`public_ip` |
| `instance.owned` | 实例现在还在本客户名下。已过户转走的只留 `id`，`name` / `instance_no` 为空 |

### 5.2 `GET /api/v1/instance-activities/groups` 操作类型

返回 `{ "list": [ { "key": "power", "label": "开关机" }, ... ] }`：

| key | 名称 | 包含的 action |
|---|---|---|
| `power` | 开关机 | `power.*` |
| `reinstall` | 重装系统 | `reinstall` |
| `password` | 密码与登录信息 | `reset-password`、`credentials.read` |
| `snapshot` | 快照 | `snapshots.*` |
| `backup` | 备份 | `backups.*` |
| `firewall` | 防火墙 | `firewall.*` |
| `network` | IP 与反解 | `ips.*`、`rdns` |
| `iso` | ISO 挂载 | `isos.*` |
| `rescue` | 救援模式 | `rescue` |
| `console` | 远程控制台与面板 | `console.read`、`panel-url.read` |
| `ssl` | 证书 | `ssl.*` |
| `spec` | 变配 | `change-specs`（管理端改配） |
| `billing` | 到期与计费调整 | `billing.update`（管理端改到期时间等） |
| `transfer` | 过户与转移 | `transfer.*`（客户过户）、`transfer`（管理端转移归属） |
| `provision` | 开通与同步 | `provision`、`activate`、`sync`、`host.update` |
| `plugin` | 扩展操作 | `actions.*`（插件自定义动作） |
| `upstream` | 上游通知 | `webhook:*` |

**没有的**：客户自助续费、升降配走订单，不写这张表——这类在订单页看。不在上表里的 action 归到 `other`（不能单独筛）。

过户相关 action：`transfer.create` 发起、`transfer.cancel` 撤回、`transfer.rejected` 被拒、`transfer.expired` 超时、`transfer.admin_cancel` 平台取消、`transfer.out` 转出（发起方）、`transfer.in` 转入（接收方）。

### 5.3 单台实例的日志

`GET /api/v1/service-instances/:id/logs` 仍可用。本次修了它的越权：此前不校验实例归属。

2.6.0.2 起只返回这台实例在当前主人名下的记录（过户前原主人的记录不给），字段只有 `id`、`created_at`、`action`、`result`、`error`、`actor_type`、`actor_id`、`actor_name`、`ip`、`duration_ms`。平台管理员的操作 `actor_name` 为「平台管理员」、`actor_id` 为 0、`ip` 为空，`error` 只给业务文案；不再返回 `params`、`tenant_id`、`task_id`、`service_instance_id`。

### 5.4 错误码

| code | 文案 |
|---|---|
| 72730 | 用户身份缺失 |
| 72731 | 时间范围不对 |

---

## 6. 产品线

一个客户端接口 `GET /api/v1/product-lines` 出全部产品线，两类：

- **资源类型线**（`type=resource_type`）：就是后台的资源类型。管理员可以改名称、图标、排序、是否显示、面板种类。
- **固定线**（`type=fixed`）：系统自带的域名（`domain`）、企业邮箱（`mail`）。不是资源类型，**有没有、可不可用由对应业务模块报告**：模块没编进来（社区版剔除）就没有这一行；编进来了但没启用上游插件 / 没在售后缀或版本，`available=false`。管理员可以改名称、图标、排序、是否显示，不能改种类、不能删。

> 合并说明（2026-12）：域名模块先发布的同名接口只返回固定线（`{key,title,available,reason,detail}`），现在合成这一个接口。原来那几个字段**原样保留**（`title` 与 `name` 相同），前端照域名文档读 `available` / `detail` 不用改。

### 6.1 产品线对象 `Line`

资源类型线：

```json
{
  "key": "rt-12",
  "type": "resource_type",
  "resource_type_id": 12,
  "code": "pve_vm",
  "name": "云服务器",
  "title": "云服务器",
  "icon": { "type": "builtin", "value": "icons-product-1" },
  "kind": "vm",
  "kind_source": "auto",
  "sort_order": 10,
  "visible": true,
  "available": true,
  "instance_count": 3
}
```

固定线（域名）：

```json
{
  "key": "domain",
  "type": "fixed",
  "resource_type_id": 0,
  "code": "domain",
  "name": "域名",
  "title": "域名",
  "icon": { "type": "builtin", "value": "icons-product-3" },
  "kind": "domain",
  "kind_source": "fixed",
  "sort_order": 100,
  "visible": true,
  "available": true,
  "instance_count": 5,
  "detail": { "available": true, "suffix_count": 7,
              "features": { "transfer": true, "redeem": true, "change_contact": true, "transfer_out": true, "dns": true },
              "test_mode": false }
}
```

| 字段 | 说明 |
|---|---|
| `key` | 产品线标识：资源类型线 `rt-<资源类型ID>`，固定线 `domain` / `mail`。前端路由、筛选都用它 |
| `type` | `resource_type` / `fixed` |
| `name` / `title` | 名称（两个字段同值） |
| `icon` | `type=builtin`：内置 3D 图标，`value` 与 `src/assets/line/*.webp` 文件名一致；`type=image`：管理员上传的图片地址（`/uploads/...` 或 https） |
| `kind` | 面板种类，见下表。前端按它选内置页面结构 |
| `kind_source` | `manual` 管理员手选 / `auto` 自动识别 / `fixed` 固定线 |
| `available` | 资源类型线：资源类型是启用状态；固定线：对应模块报告可用（**前端按它决定固定线显不显示**） |
| `reason` | 仅固定线、不可用时：原因（给管理员看的），前端可不显示 |
| `detail` | 仅固定线：业务自己的细节。域名见 `docs/domain-api.md` 0.1（与 `GET /api/v1/domain/availability` 返回的相同）；企业邮箱见 `docs/mail-api.md` 0.1 |
| `instance_count` | 登录客户：本客户在这条线下的数量（资源类型线 = 未退订的实例数；域名 = 未失败、未删除的域名数；企业邮箱 = 未失败、未关闭的邮箱数）。访客为 0。管理端：全平台数量 |

**面板种类 `kind` 枚举**

| key | 名称 | 说明 |
|---|---|---|
| `vm` | 云主机 | |
| `dedicated` | 物理机 | |
| `ssl` | 证书 | |
| `generic` | 通用 | |
| `domain` | 域名 | 固定线 |
| `mail` | 企业邮箱 | 固定线 |

资源类型线没手选种类时自动识别：编码 / 名称带 dedicated、dcim、物理 → 物理机；对接插件实现了证书接口 → 证书、实现了电源接口 → 云主机；编码 / 名称带 ssl、证书 / vps、云主机等 → 对应种类；其余 → 通用。

没配图标时按种类给默认内置图标：`vm`→`icons-product-1`、`dedicated`→`icons-product-2`、`domain`→`icons-product-3`、`generic`→`icons-product-5`、`ssl`→`icons-product-6`、`mail`→`icons-product-mail`。

### 6.2 `GET /api/v1/product-lines` 客户端（访客可调）

可以不登录；带了用户令牌就按登录客户算 `instance_count`。返回 `{ "list": [Line, ...] }`，已按 `sort_order` 排好（同序时资源类型线在前）。只包含：

- 资源类型线：管理员设为显示，且（登录客户名下有这条线的实例，**或**资源类型启用中且有在售商品）。资源类型停用、商品下架了，客户名下还有机器的照样显示；访客只看得到在售的；
- 固定线：管理员设为显示的（不论可用不可用，看 `available`）。

这个接口始终注册（不受 `APP_MODULE_CONSOLE_ENABLED` 控制）。

### 6.3 实例列表按产品线筛

`GET /api/v1/service-instances?resource_type_id=12&page=1&limit=20`（新增参数 `resource_type_id`，其余参数不变；可与 `exclude_terminated=true` 一起用）。
`key` 为 `rt-12` 的产品线就传 `resource_type_id=12`。域名列表走域名模块自己的 `GET /api/v1/domains`，企业邮箱列表走 `GET /api/v1/mail/mailboxes`。

### 6.4 管理端

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/product-lines` | 全部产品线（含隐藏的、停用的、不可用的固定线），`Line` 多几个字段：`product_count` 商品数、`on_sale_count` 在售商品数、`provisioner_type` 对接模块、`status` 资源类型状态（1 启用 2 停用）、`auto_kind` 自动识别出的种类；固定线的 `instance_count` 是全平台数量 |
| GET | `/api/v1/admin/product-lines/options` | 表单选项：`{ "icons": ["icons-product-1", ...], "kinds": [ { "key": "vm", "label": "云主机" }, ... ] }`（只含 vm/dedicated/ssl/generic） |
| POST | `/api/v1/admin/product-lines` | 新建 = 新建一个资源类型。body：`name`（必填）、`provisioner_type`（必填，对接模块，同资源类型页）、`code`（可选，留空自动生成）、`icon`、`kind`、`sort_order`、`visible` |
| PUT | `/api/v1/admin/product-lines/:key` | 改。body 字段都可选：`name`、`icon`（`""` = 用默认图标）、`kind`（`""` = 自动识别）、`sort_order`、`visible`。资源类型线的名称、图标、排序直接改在资源类型上；固定线改的是展示配置，不能改种类 |
| DELETE | `/api/v1/admin/product-lines/:key` | 删 = 软删资源类型。还有未删除的商品或实例在用时拒绝（72745）；固定线不能删（72744），可以隐藏 |

图标上传：用现有的后台配图上传 `POST /api/v1/admin/site/upload` 拿到 `/uploads/...` 地址，再作为 `icon` 提交。

### 6.5 固定线接入（后端）

业务模块在自己的包里 `init()` 往 `pkg/productline` 登记（域名见 `biz/service/domain_service/productline.go`，企业邮箱见 `biz/service/mail_service/productline.go`）：

```go
productline.Register(productline.Line{
	Key: "mail", Title: "企业邮箱", Sort: 110,
	Status:     func(ctx context.Context) productline.Status { /* Available / Reason / Detail */ },
	Count:      func(ctx context.Context, tenantID int64) int64 { /* 本客户有几个 */ },   // 可选
	AdminCount: func(ctx context.Context) int64 { /* 全平台有几个 */ },                  // 可选
	// Icon、Kind 可选：mail 的默认图标 icons-product-mail、种类 mail 已内置，不用填
})
```

名称、图标、排序、显示的管理员改动存在 `product_line_settings`（键就是 `Key`），登记里给的是默认值。

### 6.6 错误码

| code | 文案 |
|---|---|
| 72740 | 产品线不存在 |
| 72741 | 面板种类不对 |
| 72742 | 图标不对：请选内置图标，或上传图片 |
| 72743 | 请填写名称（名称最多 64 字） |
| 72744 | 系统自带的产品线不能删除，可以隐藏 |
| 72745 | 还有商品或实例在用这条产品线，不能删除 |
| 72746 | 保存失败，请稍后再试 |
| 72747 | 编码已存在 |
| 72748 | 请选择对接模块 |
| 72749 | 用户身份缺失 |

---

## 附：源码位置

| 块 | 路由 | 业务 |
|---|---|---|
| 访问密钥 | `internal/app/commercial_modules.go` | `biz/service/accesskey_service`、钩子 `biz/middleware/open_api_key_policy.go` |
| 实例过户 | `internal/app/commercial_modules.go` | `biz/service/transfer_service` |
| 全局搜索 | `internal/app/console_modules.go` | `biz/service/search_service` |
| 工单附件 | `internal/app/console_modules.go` | `biz/service/ticketattach_service`、`biz/service/ticket_service/attachments.go` |
| 跨实例操作记录 | `internal/app/console_modules.go` | `biz/service/activity_service` |
| 产品线 | `internal/app/console_modules.go` | `biz/service/productline_service`；固定线登记表 `pkg/productline` |
