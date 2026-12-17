# 实名认证（2.6.0.0）前端对接说明

需求表 #12。前端照这份写页面；与代码不一致时以代码为准（文末列了源码位置）。
下单时按可用区 / 全站开关拦实名的老规则见 `docs/delivery-frontend-api.md` 第 2.6 节，这里只写 2.6.0.0 新加的部分。

| 功能 | 接口 | 商业版 | 社区版 |
|---|---|---|---|
| 后台手工设置实名状态 | `POST /api/v1/admin/tenants/:id/real-name-status` | 有 | 有 |
| 实名状态变更记录 | `GET /api/v1/admin/tenants/:id/real-name-status/logs` | 有 | 有 |
| 通用更新接口收口 | `PUT /api/v1/admin/tenants/:id` 的 `real_name_status` | 收口 | 收口 |
| 商品「实名要求」 | `GET/PUT /api/v1/admin/products/:id/realname-policy` | 有 | 路由不存在 |
| 下单按商品拦 | 下单、购物车结算、选购页 | 生效 | 不生效 |
| 实名认证「全部记录」 | `GET /api/v1/admin/real-name/records` | 有 | 路由不存在 |

商业版功能按 `GET /api/v1/site/version` 的 `features.realname` 显示（社区版为 false）。

**实名状态**（`tenants.real_name_status`）：`0` 未实名 / `1` 已实名 / `2` 审核中 / `3` 认证失败
（`tenant.proto` 注释把 1、2 写反了，以这里为准）。

## 1. 后台手工设置实名状态（两版都有）

```
POST /api/v1/admin/tenants/:id/real-name-status
{"status": 1, "reason": "线下核对过营业执照原件"}
```

| 字段 | 说明 |
|---|---|
| `status` | 必填，只能是 `1`（已实名）或 `0`（未实名） |
| `reason` | 必填，去掉首尾空白后不能为空，最多 200 字 |

成功（`code=60010`）：

```json
{ "tenant_id": 12, "from_status": 2, "to_status": 1, "log_id": 34 }
```

| code | 提示 | 什么时候 |
|---|---|---|
| 60014 | 租户不存在 | |
| 60053 | 实名状态只能设为「已实名」或「未实名」 | `status` 不是 0 / 1（或没传） |
| 60054 | 请填写设置原因 | |
| 60058 | 原因不能超过 200 个字 | |
| 60055 | 实名状态没有变化 | 当前就是目标状态 |
| 60057 | 设置实名状态失败，请稍后重试 | |

- 权限点 `admin:tenants::real-name-status:post`「租户-设置实名状态」，**升级时不自动授给已有角色**。
- 改状态、写变更记录（`tenant_real_name_logs`）、写操作日志（`operation_records`，`module=realname`，
  `tenant_id` 为该租户）在同一个事务里：租户详情「客户日志」和「系统管理 › 操作日志」里都看得到，
  描述形如「设置实名状态：审核中 → 已实名；原因：……」。
- 设置成功后**给客户发一条通知**（2.6.0.0 跟进 #10，事件 `realname.status_set`「实名状态变更（后台设置）」，分类「账户」）：
  站内信一定发（按客户语言）；邮件 / 短信走后台「通知模板」（出厂模板可改，变量 `{status}` = 已实名 / 未实名）和「发送设置」（可关）。
  **通知里不带原因**：原因是写进变更记录和操作日志的内部备注，客户只看到新状态和「如有疑问，请联系客服」。
  状态没变（60055）、校验不过的不发。前端弹窗里「不会通知客户」那句要改成「会通知客户新状态（不含原因）」。
- 不写实名核验流水。当前是「审核中」也能设：设成已实名等于手工通过，设成未实名就从待审列表里拿掉。
- 客户正在走在线核验渠道时，渠道之后回来的结果照旧写回状态（会覆盖这次手工设置）。

## 2. 实名状态变更记录（两版都有）

```
GET /api/v1/admin/tenants/:id/real-name-status/logs?page=1&limit=20
```

`data = {list, count}`，按 `id` 倒序，`limit` 最大 100：

```json
{ "id": 34, "tenant_id": 12, "from_status": 2, "to_status": 1, "reason": "线下核对过营业执照原件",
  "admin_id": 1, "admin_name": "admin", "source": "admin_set", "ip": "127.0.0.1", "created_at": "2026-12-09 01:02:03" }
```

`source` 目前只有 `admin_set`。权限沿用「租户-详情」`admin:tenants::get`。租户不存在回 60014。

## 3. 通用更新接口收口：`PUT /api/v1/admin/tenants/:id`

`real_name_status` 字段仍然接受：值和当前一样就忽略、其余字段照存；不一样整个请求拒绝、什么都不存，回
60056「实名状态不能在这里修改，请在客户详情用「设置实名状态」修改（需要填写原因）」。

## 4. 商品「实名要求」（商业版）

商品编辑弹窗里的三选一，不改商品保存接口：打开弹窗时 GET，保存商品成功后再 PUT（新建商品拿到 id 后再 PUT）。

| `realname_policy` | 界面文字 | 含义 |
|---|---|---|
| `inherit` | 跟随全站 | 不按商品设置：看所选可用区，可用区也跟随就看全站开关（没设置过的商品都是它） |
| `on` | 必须实名 | 不管可用区、全站怎么设，客户没实名就不能买 |
| `off` | 不需要 | 不管可用区、全站怎么设，买这个商品都不要求实名 |

```
GET /api/v1/admin/products/:id/realname-policy
PUT /api/v1/admin/products/:id/realname-policy   {"realname_policy": "on"}
```

两个都回（`code=60100`）：

```json
{ "product_id": 5, "realname_policy": "on", "global_required": false }
```

`global_required` 是全站「下单必须实名」开没开（「跟随全站」旁边写提示用）。错误：60104 商品不存在、
72935 取值不对、60102 保存失败。权限沿用「商品-详情」`admin:products::get` / 「商品-更新」`admin:products::put`。
复制商品会把实名要求带到副本。

## 5. 下单时按商品拦（商业版）

生效顺序：**商品设了（必须 / 不需要）听商品 → 商品跟随时看可用区 → 可用区也跟随（或没选可用区）看全站开关**。
只拦新购：续费、升降配、已经买了的实例都不追溯，没实名也不停机。

| 场景 | 被拦时 |
|---|---|
| 客户下单 `POST /api/v1/orders`（含开放 API 下单）、购物车结算，因为商品要求 | **72934**「该商品要求先完成实名认证才能购买，请先到「实名认证」完成认证后再下单」 |
| 同上，因为可用区 / 全站 | 72920 / 72933（老规则不变） |

- 商品设了「不需要」时，可用区、全站再要求也不拦、不提示。
- 代客下单 `POST /api/v1/admin/orders` 照旧不拦，`notice.code=72934` 时提示「该客户还没有完成实名认证，而这个商品要求实名……」。
- 选购页：`GET /api/v1/products/:id/placements` 的 `zones[].requirements.realname` 已经按商品算好；
  `GET /api/v1/zones?region_id=&product_id=` 新增可选参数 `product_id`，带上时同样按商品算，不带与原来一样。

## 6. 「实名认证」菜单（商业版）

原「实名审批」改名「实名认证」，两个页签。**待审批**照旧用 `GET /api/v1/admin/real-name/pending` 与
`POST /api/v1/admin/real-name/:id/approve|reject`。**全部记录**：

```
GET /api/v1/admin/real-name/records?status=&keyword=&tenant_type=&page=1&limit=20
```

| 参数 | 说明 |
|---|---|
| `status` | `0`/`1`/`2`/`3`；不传或 `-1` 为全部 |
| `keyword` | 租户名 / 企业名 / 联系电话 / 联系邮箱 / 用户名模糊匹配；纯数字另按租户 ID 精确匹配 |
| `tenant_type` | `1` 个人 / `2` 企业；不传为全部 |
| `page` / `limit` | 默认 1 / 20，`limit` 最大 200 |

`data = {list, count, status_counts}`：

```json
{ "list": [ {
    "tenant_id": 12, "tenant_name": "示例科技", "tenant_type": 2, "user_id": 30, "username": "demo_user",
    "contact_phone": "13800000000", "contact_email": "user@example.com", "company_name": "示例科技有限公司",
    "real_name_status": 1,
    "real_name_info": "{\"id_card\":\"110***********1234\",\"name\":\"张三\"}", "extra": "",
    "updated_at": "2026-12-09 01:02:03",
    "latest": { "id": 7, "source": 2, "provider": "manual", "status": 2, "cert_no_mask": "", "has_full_cert": false, "created_at": "2026-12-08 20:00:00" },
    "last_change": { "id": 34, "from_status": 2, "to_status": 1, "reason": "线下核对过营业执照原件", "admin_name": "admin", "created_at": "2026-12-09 01:02:03" }
  } ],
  "count": 1,
  "status_counts": { "0": 120, "1": 35, "2": 3, "3": 1 } }
```

- `real_name_info` / `extra` 是 JSON 原文字符串，证件号已打码（与待审列表同一套）；`latest` 最近一条核验流水、
  `last_change` 最近一次后台手工设置，没有为 `null`。`status_counts` 不受 `status` 影响、受 `keyword` / `tenant_type` 影响。
- 权限点 `admin:real-name:records:get`「实名记录-查看」，**升级时自动授给有「实名待审-查看」的角色**。
- 「设置状态」用第 1 节的接口。看信息用现有接口：核验流水 `GET /api/v1/admin/real-name/tenants/:id/verifications`；
  完整证件号照旧单独授权、每次写审计日志——渠道核验的 `GET /api/v1/admin/real-name/verifications/:id/full-cert`，
  人工提交材料的 `GET /api/v1/admin/real-name/pending/:tenant_id/full`（任何状态的租户都能用，不只是待审）。

## 源码位置

| 内容 | 位置 |
|---|---|
| 设置实名状态、变更记录 | `biz/service/tenant_service/real_name_status.go`、`biz/handler/crm/real_name_status.go`；通用接口收口 `admin_update_tenant.go` |
| 表 | `biz/model/entity/realname_settings.entity.go`（`tenant_real_name_logs`、`product_compliance`） |
| 权限点 | `tools/seed/seedmenu/zzz_realname.go`；别名 `biz/middleware/admin_authority.go`（`adminAuthorityAliases`），商业版的在 `admin_authority_pro.go` |
| 商品实名要求 | `biz/service/product_service/realname_policy_pro.go`、`biz/handler/product/realname_policy_pro.go` |
| 下单生效顺序 | `biz/service/zone_policy/product.go`（`RealNameBlockFor`）、`product_pro.go`；下单 `order_service/zone_realname.go`、购物车 `cart_service` |
| 全部记录 | `biz/service/realname_service/records.go`、`biz/handler/realname/records.go`；权限点 `zzz_realname_pro.go`，升级授予 `admin_role_service/authority_points_realname.go` |
