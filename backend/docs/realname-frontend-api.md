# 实名认证（2.6.0.0）前端对接说明

需求表 #12。前端照这份写页面；与代码不一致时以代码为准（文末列了源码位置）。
下单时按可用区 / 全站开关拦实名的老规则见 `docs/delivery-frontend-api.md` 第 2.6 节，这里只写 2.6.0.0 新加的部分。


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


## 源码位置

| 内容 | 位置 |
|---|---|
| 设置实名状态、变更记录 | `biz/service/tenant_service/real_name_status.go`、`biz/handler/crm/real_name_status.go`；通用接口收口 `admin_update_tenant.go` |
| 表 | `biz/model/entity/realname_settings.entity.go`（`tenant_real_name_logs`、`product_compliance`） |
| 权限点 | `tools/seed/seedmenu/zzz_realname.go`；别名 `biz/middleware/admin_authority.go`（`adminAuthorityAliases`），商业版的在 `admin_authority_pro.go` |
