# 商品管理 · 前端对接说明（2.6.0.0）

商品的删除拦截、批量删除 / 批量上下架、已删除商品列表与恢复、商品列表的「在用」列和上游来源筛选，
以及升降配弹窗按实例取商品（下架、已删除商品的老客户照常升降配）。两版都有（见第 9 节）。
前端照这份写页面；与代码不一致时以代码为准（文末列了源码位置）。

## 0. 通用约定

**鉴权**：`/api/v1/admin/...` 要管理员登录态 + 接口权限点（第 7 节）；`GET /api/v1/service-instances/:id/product`
要用户登录态（与实例详情相同），不需要权限点。

**响应**：与其它接口一样。商品模块成功码 `60100`，用户端实例接口成功码 `10000`，前端看 `success`。
失败 `success` 为 false，`message` 可以直接展示。

**「在用」的口径**（下面所有 `in_use_count` 都是它）：这个商品下**没有终止、也没有被删除**的实例，
即状态为 待开通(0) / 运行中(1) / 已暂停(2) / 已过期还没释放(3) 的实例。终止(4)和已删除的不算。
后端只有一处定义：`repo.InstanceInUseCond`。

## 1. 商品列表（原接口，只加参数和字段）

`GET /api/v1/admin/products`

原有 `page`、`limit`、`name`、`category_id`、`resource_type_id`、`status` 不变，新增筛选：

| 参数 | 类型 | 说明 |
|---|---|---|
| `provisioner` | string | 对接平台 = 商品所属资源类型的对接模块（`zjmf`、`mofang_finance`、`mofang_cloud`、`manual`…），取值见第 2 节 |
| `endpoint_id` | int | 接入点 id（商品开通参数里的 `endpoint_id`）。`0` = 没填接入点 / 插件全局配置，**只在同时给了 `provisioner` 时按 0 筛**；不传 = 不筛 |
| `import_batch` | string | 批量导入批次号（商业版批量导入写在商品扩展信息 `upstream_import.batch`），取值见第 2 节 |

每行在原 `ProductInfo` 字段基础上加：

| 字段 | 说明 |
|---|---|
| `in_use_count` | 在用台数。点数字跳实例列表并按商品筛选：实例列表路由加 `?product_id=<id>` |
| `provisioner` | 对接平台（资源类型的对接模块；资源类型被删了照样给原来的值） |
| `endpoint_id` | 开通参数里的接入点 id，没填或不是数字为 0 |
| `import_batch` | 批量导入批次号，不是批量导入建的为空串 |

```json
{ "list": [ { "id": 12, "name": "香港 2C4G", "status": 1, "category_name": "香港云", "...": "原字段",
              "in_use_count": 7, "provisioner": "zjmf", "endpoint_id": 2, "import_batch": "bj1733650000123" } ],
  "count": 1 }
```

## 2. 上游来源筛选项

`GET /api/v1/admin/products/upstream-sources`，无参数。按**未删除商品**统计，只列有商品的来源，
按对接平台、接入点 id 排序。

```json
{ "list": [
  { "provisioner": "manual", "provisioner_title": "手动开通", "endpoint_id": 0, "endpoint_title": "",
    "product_count": 4, "batches": [] },
  { "provisioner": "zjmf", "provisioner_title": "智简魔方财务", "endpoint_id": 2, "endpoint_title": "上游 A",
    "product_count": 35,
    "batches": [ { "batch": "bj1733650000123", "at": "2026-12-06T15:04:05+08:00", "product_count": 30 } ] }
] }
```

- `endpoint_id = 0` 时 `endpoint_title` 为空串（可显示「全局配置 / 未填接入点」）；接入点被删了为 `接入点 #<id>（已删除）`。
- `provisioner_title`：插件名称；`manual` 为「手动开通」；插件没装时就是模块名本身。
- `batches` 按导入时间倒序。
- 选中某项后调第 1 节：`provisioner=<provisioner>&endpoint_id=<endpoint_id>`；选了批次再加 `import_batch=<batch>`。

## 3. 删除商品（原接口，加拦截）

`DELETE /api/v1/admin/products/:id`

- 没有在用实例：照旧软删，`code 60100`。
- 有在用实例：**不删**，回

```json
{ "code": 60111, "success": false,
  "message": "商品还有在用的实例，不能删除：还有 3 台在用，不再售卖请改为下架",
  "data": { "in_use_count": 3 } }
```

判断和删除在同一条 SQL 里，不会查完之后正好有人开出一台却照删。前端建议：弹窗写清「还有 N 台在用，不能删除」，
给「改为下架」（`PUT /api/v1/admin/products/:id` `{"status":2}`）和「查看这些实例」（`?product_id=<id>`）。

## 4. 批量删除 / 批量上下架

`POST /api/v1/admin/products/batch-delete`，请求体 `{"ids":[12,13,14]}`（1–500 个，重复的去重，非正数忽略）。
逐个按第 3 节的规则删，有人在用的跳过。有跳过也算成功（`60100`）：

```json
{ "deleted": [ { "id": 12, "name": "香港 2C4G" } ],
  "skipped": [
    { "id": 13, "name": "香港 4C8G", "reason": "in_use", "reason_text": "还有 2 台在用", "in_use_count": 2 },
    { "id": 99, "name": "", "reason": "not_found", "reason_text": "商品不存在或已删除", "in_use_count": 0 } ] }
```

`reason`：`in_use` 有在用实例 / `not_found` 不存在或已删除 / `failed` 写库失败（可重试）。

`POST /api/v1/admin/products/batch-status`，请求体 `{"ids":[12,13],"status":2}`（1 上架 / 2 下架 / 3 草稿）。
已经是目标状态的也算 `updated`（幂等），已删除、不存在的进 `skipped`（`reason` 只会是 `not_found`）：

```json
{ "updated": [ { "id": 12, "name": "香港 2C4G" } ],
  "skipped": [ { "id": 99, "name": "", "reason": "not_found", "reason_text": "商品不存在或已删除", "in_use_count": 0 } ] }
```

下架只影响新购：老客户续费、自动续费、升降配照常（第 6 节）。

## 5. 已删除商品列表与恢复

`GET /api/v1/admin/products/deleted?page=1&limit=20&name=`，按删除时间倒序，`name` 模糊匹配可不传。

```json
{ "list": [ { "id": 8, "name": "老款 1C1G", "code": "prod-old", "category_id": 3, "category_name": "香港云",
              "status": 2, "deleted_at": "2026-12-08 19:30:00", "in_use_count": 1,
              "provisioner": "zjmf", "endpoint_id": 2 } ],
  "count": 1 }
```

`in_use_count` 可能大于 0：2.6.0.0 以前删除时不拦，老数据里有删了还有人在用的商品。分类也被删了时 `category_name` 为空串。

`POST /api/v1/admin/products/:id/restore`，无请求体：

```json
{ "id": 8, "name": "老款 1C1G", "status": 2, "warnings": ["原来的分类已被删除，请编辑商品重新选分类"] }
```

- 清掉删除时间，规格、计价方案、开通参数原样回来。
- **原来是「上架」的恢复成「下架」**，免得一恢复就对外卖（上游可能早下架、价格要再核对）；草稿、下架保持原样。
  `status` 是恢复后的状态，前端提示「已恢复为下架，确认无误后再上架」。
- `warnings`：分类 / 资源类型已被删除时各一句，可能为空数组；不拦恢复。

## 6. 用户端：按实例取商品（升降配弹窗）

`GET /api/v1/service-instances/:id/product`

只给**这台实例的主人**（用户登录态，按租户校验，与 `GET /api/v1/service-instances/:id` 相同）；
商品**下架、已删除也给**。公开的 `GET /api/v1/products/:id` 不变，下架 / 已删除照旧回 60107 / 60104，
不会借这条重新对所有人可见。

响应结构与 `GET /api/v1/products/:id` 相同（`product` + `spec_templates` + `pricing_plans` + `spec_rules`，
`product` 同样不带开通参数），多三个字段：

```json
{ "product": { "id": 8, "name": "老款 1C1G", "status": 2, "...": "同公开详情" },
  "spec_templates": [ { "code": "cpu", "input_type": "select", "options": [] } ],
  "pricing_plans": [ { "billing_cycle": "monthly", "base_price": "30.00" } ],
  "spec_rules": [],
  "product_deleted": true,
  "product_on_sale": false,
  "hidden_specs": ["bandwidth"] }
```

- `product_deleted` 商品已被后台删除；`product_on_sale` 商品现在上架且没删。可以在弹窗里加一句「该商品已停售，现有实例仍可变更配置」。
- `hidden_specs` 由线路决定、弹窗里要锁住的规格 code，算法同 `GET /api/v1/products/:id/placements` 的 `hidden_specs`，
  但下架 / 已删除商品也给；没勾线路为 `[]`。
- 前端改法：升降配弹窗把 `getProduct(instance.product_id)` 换成这个接口，`getPlacements` 那一路可以去掉、改用 `hidden_specs`。
- 错误：60501 实例不存在或不是自己的（匿名同样回它）；60104 商品记录彻底不在库里（极少见）。

后端同时改了（前端不用动）：升降配询价、提交，转售商品同步上游（续费 / 变配 / 重装要的上游商品 id 和规格对照）、
渠道解析、变配时的镜像和客户参数校验、会员分类折扣、线路变配闸门，对已删除商品都照常；
后台 / 用户端实例列表和**详情**的 `product_name` 显示原商品名（详情以前一直是空的）。

## 7. 权限点

| 权限点 | 接口 | 升级时第一次补进库，自动授给 |
|---|---|---|
| `admin:products:deleted:get` | 已删除商品列表 | 有「商品-删除」`admin:products::delete` 的角色 |
| `admin:products::restore:post` | 恢复已删除商品 | 有「商品-删除」的角色 |
| `admin:products:batch-delete:post` | 批量删除 | 有「商品-删除」的角色 |
| `admin:products:batch-status:post` | 批量上架 / 下架 | 有「商品-更新」`admin:products::put` 的角色 |
| `admin:products:upstream-sources:get` | 上游来源筛选项 | 有「商品-查看」`admin:products:get` 的角色 |

只在第一次补进库时授一次，之后管理员取消勾选不会被勾回去。按钮显隐照这张表；没有来源筛选项权限就不显示那个筛选。

## 8. 错误码

| code | 文案 | 何时 |
|---|---|---|
| 60111 | 商品还有在用的实例，不能删除（后面接「：还有 N 台在用，不再售卖请改为下架」） | 删除有在用实例的商品；`data.in_use_count` |
| 60112 | 商品没有被删除，不用恢复 | 恢复一个没删除的商品 |
| 60113 | 请选择要操作的商品（一次最多 500 个） | 批量接口 `ids` 为空或超过 500 |
| 60106 | 商品状态异常（已有） | 批量改状态 `status` 不是 1/2/3 |
| 60104 | 商品不存在（已有） | 恢复不存在的商品 |
| 60501 | 服务实例不存在（已有） | 按实例取商品：不是自己的 / 不存在 |

## 9. 版本归属

全部两版都有（结构和基础管理），接口、字段、权限点两版完全一样，前端不用判断版本。

「批量导入批次」（`import_batch`、`batches`）只有商业版有数据——从上游批量导入只在商业版，社区版里它们恒为空串 / `[]`。

## 10. 源码位置

- 在用口径、含已删除的查商品、列表筛选：`biz/model/repo/product_in_use.go`
- 删除拦截、批量、已删除列表、恢复：`biz/service/product_service/manage_lifecycle.go`
- 列表在用台数、来源筛选项、按实例取商品：`biz/service/product_service/admin_list.go`
- 接口：`biz/handler/product/manage.go`、`biz/handler/product/product_service.go`（ListProduct、DeleteProduct）；
  路由 `internal/app/common_routes.go`
- 权限点：`tools/seed/seedmenu/zzz_product_manage.go`、`biz/service/admin_role_service/authority_points_product_manage.go`
- 线路闸门读已删商品：`biz/service/route_policy/scope.go`（`LoadInstanceProductChannel`、`LockedSpecs`）
