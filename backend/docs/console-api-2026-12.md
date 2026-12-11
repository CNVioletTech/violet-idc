# 新控制台配套接口（2026-12）

四块：顶栏全局搜索、工单附件、跨实例操作记录、产品线。
前端照这份写页面；与代码不一致时以代码为准（文末列了各块的源码位置）。

## 0. 通用约定

**鉴权**

| 前缀 | 鉴权 |
|---|---|
| `/api/v1/...` | 客户登录态（`Authorization: Bearer <用户 JWT>`）。子账号限权照旧：只读 / 财务子账号除下文注明的接口外只能 GET。例外：`GET /api/v1/product-lines` 访客可调 |
| `/api/v1/admin/...` | 管理员登录态 + 接口权限点（`admin:<路径段>:<方法>`，已补进 seedmenu，角色里可勾选） |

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
**模块开关**：控制台配套接口 `APP_MODULE_CONSOLE_ENABLED`（产品线客户端列表除外，它始终在）。默认打开；关掉后对应路由不注册（404）。

**错误码段 72600–72769**

| 段 | 功能 |
|---|---|
| 72690–72692 | 全局搜索 |
| 72700–72710 | 工单附件 |
| 72730–72731 | 跨实例操作记录 |
| 72740–72749 | 产品线 |

各码文案见每节末尾；`pkg/i18n/locales/{zh,en}.json` 有中英文。

---


## 1. 顶栏全局搜索

### 1.1 `GET /api/v1/search` 客户端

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

没结果的类型不出现在 `groups` 里；`groups` 按固定顺序：实例、订单、账单、工单、帮助文档（以后注册的类型插在中间）。

**客户端类型与匹配规则**

| type | 匹配 | extra（跳转用） |
|---|---|---|
| `instance` | 名称、实例编号（identifier）、主 IP、附加 IP / IPv6（包含即中）、实例 ID（纯数字或 `#12`）；已退订的排在后面 | `instance_id`、`instance_no`、`resource_type_id`、`product_line`（按它找产品线、选面板）、`status`、`ip` |
| `order` | 订单号（精确优先，再包含） | `order_id`、`order_no`、`status` |
| `invoice` | 账单号 | `invoice_id`、`invoice_no`、`status` |
| `ticket` | 标题、工单号；只读 / 财务子账号只搜得到自己提的 | `ticket_id`、`ticket_no`、`status` |
| `kb` | 帮助文档（已发布）标题 | `article_id` |

`GET /api/v1/search/types` 返回 `{ "list": [ { "type": "instance", "label": "实例" }, ... ] }`。

### 1.2 `GET /api/v1/admin/search` 管理端

参数同上。结果类型按管理员的权限点过滤：没有某类列表页的查看权限就搜不到那一类，全都没有就是空数组。接口本身任何管理员都能调（免权限点）。

| type | 匹配 | 需要的权限点 | extra |
|---|---|---|---|
| `customer` | 用户名 / 邮箱 / 手机精确优先，再按用户名、昵称、邮箱、手机、客户名称、公司名称包含 | `admin:tenants:get`（租户-查看） | `tenant_id`、`user_id`、`status` |
| `instance` | 同客户端（全平台） | `admin:service-instances:get` | 同客户端 + `tenant_id` |
| `order` | 订单号 | `admin:orders:get` | 同客户端 + `tenant_id` |
| `ticket` | 标题、工单号 | `admin:tickets:get` | 同客户端 + `tenant_id` |

管理端的 `subtitle` 末尾带客户名称。`GET /api/v1/admin/search/types` 返回当前管理员能搜的类型。

### 1.3 扩展

后端新模块在自己的包里调 `search_service.RegisterUserSource` / `RegisterAdminSource` 接入，前端按 `type` 认图标和跳转即可。

### 1.4 错误码

| code | 文案 |
|---|---|
| 72690 | 请输入关键词 |
| 72691 | 关键词太长（最多 64 个字） |
| 72692 | 用户身份缺失 |

---

## 2. 工单附件

### 2.1 流程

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

### 2.2 附件对象

| 字段 | 说明 |
|---|---|
| `id` | 附件 ID |
| `name` | 原文件名（图片扩展名与实际类型不符时按实际类型改过） |
| `size` | 字节 |
| `mime` | 服务端判定的类型 |
| `kind` | `image`（可预览）/ `file` |

### 2.3 限制 `GET /api/v1/ticket-attachments/policy`

```json
{
  "max_size_bytes": 3145728, "max_size_mb": 3, "max_count": 5,
  "image_exts": ["gif", "jpeg", "jpg", "png", "webp"],
  "doc_exts": ["csv", "doc", "docx", "pdf", "ppt", "pptx", "rar", "txt", "xls", "xlsx", "zip"]
}
```

`max_count` 是一个工单正文或一条回复最多带几个。`max_size_bytes` 是实际生效值：配置值再被服务器请求体上限（默认 4 MiB，`APP_SERVER_MAX_REQUEST_BODY_SIZE`）压一道。
管理端同名接口 `GET /api/v1/admin/ticket-attachments/policy`（免权限点）。

### 2.4 上传 `POST /api/v1/ticket-attachments`

multipart，字段 `file`。返回附件对象。只有能回复工单的角色能传（只读 / 财务子账号被子账号限权挡住）。
图片按文件头认真实类型（改个扩展名的 HTML 进不来）；SVG、可执行文件不收。

### 2.5 下载

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/ticket-attachments/:id` | 带登录态下载（前端用 blob 方式取）。图片 `Content-Disposition: inline`，其余 `attachment` |
| GET | `/api/v1/ticket-attachments/:id/link` | 现签一个 5 分钟有效的地址：`{ "url": "/api/v1/ticket-files/<令牌>", "expires_at": "…" }`，给 `<img src>` 预览、`<a download>` 用 |
| GET | `/api/v1/ticket-files/:token` | 短链下载，不要登录态；过期或篡改回 72707 |
| GET | `/api/v1/admin/ticket-attachments/:id` | 管理端下载 |
| GET | `/api/v1/admin/ticket-attachments/:id/link` | 管理端短链 |

权限：客户只能下载自己租户工单的附件（只读 / 财务子账号只能下自己提的工单的）；还没提交的附件只有上传人自己能下（上传后预览）。
管理员要同时有「工单附件-下载」与「工单-详情」两个权限点。看不了一律回 72704，不区分"没有"和"没权限"。

### 2.6 管理端设置

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/ticket-attachments/settings` | `{ "max_size_mb": 3, "max_count": 5, "effective_max_size_bytes": 3145728 }` |
| PUT | `/api/v1/admin/ticket-attachments/settings` | body `{ "max_size_mb": 3, "max_count": 5 }`，取值 1–100 / 1–20。也在「系统配置」页（键 `ticket.attachment_max_mb`、`ticket.attachment_max_count`） |

### 2.7 错误码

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

## 3. 跨实例操作记录

### 3.1 `GET /api/v1/instance-activities`

本客户所有实例的操作记录，新→旧，分页。

| 参数 | 说明 |
|---|---|
| `resource_type_id` | 产品线（资源类型 ID），每条产品线自己的「操作记录」页传它 |
| `service_instance_id` | 某台实例 |
| `group` | 操作类型分组，枚举见 3.2 |
| `actor_type` | `user` 客户 / `admin` 平台 / `system` 系统 |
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
| `actor` | 平台管理员显示为「平台管理员」、`ip` 为空；系统动作显示「系统」或渠道名称 |
| `params` | 请求参数（密码类字段已打码为 `***`）；平台管理员的操作为空对象；系统动作只给 `transfer_no`、`voided_invoice_ids`、`status`、`billing_state`、`public_ip` |
| `instance.owned` | 实例现在还在本客户名下。已转走的只留 `id`，`name` / `instance_no` 为空 |

### 3.2 `GET /api/v1/instance-activities/groups` 操作类型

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
| `transfer` | 转移 | `transfer`（管理端转移归属） |
| `provision` | 开通与同步 | `provision`、`activate`、`sync`、`host.update` |
| `plugin` | 扩展操作 | `actions.*`（插件自定义动作） |
| `upstream` | 上游通知 | `webhook:*` |

**没有的**：客户自助续费、升降配走订单，不写这张表——这类在订单页看。不在上表里的 action 归到 `other`（不能单独筛）。


### 3.3 单台实例的日志

`GET /api/v1/service-instances/:id/logs` 仍可用。本次修了它的越权：此前不校验实例归属。

2.6.0.2 起只返回这台实例在当前主人名下的记录（过户前原主人的记录不给），字段只有 `id`、`created_at`、`action`、`result`、`error`、`actor_type`、`actor_id`、`actor_name`、`ip`、`duration_ms`。平台管理员的操作 `actor_name` 为「平台管理员」、`actor_id` 为 0、`ip` 为空，`error` 只给业务文案；不再返回 `params`、`tenant_id`、`task_id`、`service_instance_id`。

### 3.4 错误码

| code | 文案 |
|---|---|
| 72730 | 用户身份缺失 |
| 72731 | 时间范围不对 |

---

## 4. 产品线

一个客户端接口 `GET /api/v1/product-lines` 出全部产品线，支持两类：

- **资源类型线**（`type=resource_type`）：就是后台的资源类型。管理员可以改名称、图标、排序、是否显示、面板种类。
- **固定线**（`type=fixed`）：供系统原生业务模块登记的扩展机制（通过 `pkg/productline` 注册），管理员可以改名称、图标、排序、是否显示，不能改种类、不能删。

### 4.1 产品线对象 `Line`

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


| 字段 | 说明 |
|---|---|
| `key` | 产品线标识：资源类型线 `rt-<资源类型ID>`，固定线为模块登记的 key。前端路由、筛选都用它 |
| `type` | `resource_type` / `fixed` |
| `name` / `title` | 名称（两个字段同值） |
| `icon` | `type=builtin`：内置 3D 图标，`value` 与 `src/assets/line/*.webp` 文件名一致；`type=image`：管理员上传的图片地址（`/uploads/...` 或 https） |
| `kind` | 面板种类，见下表。前端按它选内置页面结构 |
| `kind_source` | `manual` 管理员手选 / `auto` 自动识别 / `fixed` 固定线 |
| `available` | 资源类型线：资源类型是启用状态；固定线：对应模块报告可用（**前端按它决定固定线显不显示**） |
| `reason` | 仅固定线、不可用时：原因（给管理员看的），前端可不显示 |
| `detail` | 仅固定线：业务模块自定义的附加字段 |
| `instance_count` | 登录客户：本客户在这条线下的数量（资源类型线 = 未退订的实例数）。访客为 0。管理端：全平台数量 |

**面板种类 `kind` 枚举**

| key | 名称 | 说明 |
|---|---|---|
| `vm` | 云主机 | |
| `dedicated` | 物理机 | |
| `ssl` | 证书 | |
| `generic` | 通用 | |

资源类型线没手选种类时自动识别：编码 / 名称带 dedicated、dcim、物理 → 物理机；对接插件实现了证书接口 → 证书、实现了电源接口 → 云主机；编码 / 名称带 ssl、证书 / vps、云主机等 → 对应种类；其余 → 通用。

没配图标时按种类给默认内置图标：`vm`→`icons-product-1`、`dedicated`→`icons-product-2`、`generic`→`icons-product-5`、`ssl`→`icons-product-6`。

### 4.2 `GET /api/v1/product-lines` 客户端（访客可调）

可以不登录；带了用户令牌就按登录客户算 `instance_count`。返回 `{ "list": [Line, ...] }`，已按 `sort_order` 排好（同序时资源类型线在前）。只包含：

- 资源类型线：管理员设为显示，且（登录客户名下有这条线的实例，**或**资源类型启用中且有在售商品）。资源类型停用、商品下架了，客户名下还有机器的照样显示；访客只看得到在售的；
- 固定线：管理员设为显示的（不论可用不可用，看 `available`）。

这个接口始终注册（不受 `APP_MODULE_CONSOLE_ENABLED` 控制）。

### 4.3 实例列表按产品线筛

`GET /api/v1/service-instances?resource_type_id=12&page=1&limit=20`（新增参数 `resource_type_id`，其余参数不变；可与 `exclude_terminated=true` 一起用）。
`key` 为 `rt-12` 的产品线就传 `resource_type_id=12`。

### 4.4 管理端

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/api/v1/admin/product-lines` | 全部产品线（含隐藏的、停用的、不可用的固定线），`Line` 多几个字段：`product_count` 商品数、`on_sale_count` 在售商品数、`provisioner_type` 对接模块、`status` 资源类型状态（1 启用 2 停用）、`auto_kind` 自动识别出的种类；固定线的 `instance_count` 是全平台数量 |
| GET | `/api/v1/admin/product-lines/options` | 表单选项：`{ "icons": ["icons-product-1", ...], "kinds": [ { "key": "vm", "label": "云主机" }, ... ] }`（只含 vm/dedicated/ssl/generic） |
| POST | `/api/v1/admin/product-lines` | 新建 = 新建一个资源类型。body：`name`（必填）、`provisioner_type`（必填，对接模块，同资源类型页）、`code`（可选，留空自动生成）、`icon`、`kind`、`sort_order`、`visible` |
| PUT | `/api/v1/admin/product-lines/:key` | 改。body 字段都可选：`name`、`icon`（`""` = 用默认图标）、`kind`（`""` = 自动识别）、`sort_order`、`visible`。资源类型线的名称、图标、排序直接改在资源类型上；固定线改的是展示配置，不能改种类 |
| DELETE | `/api/v1/admin/product-lines/:key` | 删 = 软删资源类型。还有未删除的商品或实例在用时拒绝（72745）；固定线不能删（72744），可以隐藏 |

图标上传：用现有的后台配图上传 `POST /api/v1/admin/site/upload` 拿到 `/uploads/...` 地址，再作为 `icon` 提交。

### 4.5 固定线接入（后端）

自定义业务模块可在自己的包里 `init()` 往 `pkg/productline` 登记：

```go
productline.Register(productline.Line{
	Key: "example", Title: "示例业务", Sort: 110,
	Status:     func(ctx context.Context) productline.Status { /* Available / Reason / Detail */ },
	Count:      func(ctx context.Context, tenantID int64) int64 { /* 本客户有几个 */ },   // 可选
	AdminCount: func(ctx context.Context) int64 { /* 全平台有几个 */ },                  // 可选
})
```

名称、图标、排序、显示的管理员改动存在 `product_line_settings`（键就是 `Key`），登记里给的是默认值。

### 4.6 错误码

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
| 全局搜索 | `internal/app/console_modules.go` | `biz/service/search_service` |
| 工单附件 | `internal/app/console_modules.go` | `biz/service/ticketattach_service`、`biz/service/ticket_service/attachments.go` |
| 跨实例操作记录 | `internal/app/console_modules.go` | `biz/service/activity_service` |
| 产品线 | `internal/app/console_modules.go` | `biz/service/productline_service`；固定线登记表 `pkg/productline` |
