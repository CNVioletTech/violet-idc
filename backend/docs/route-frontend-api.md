# 线路 · 前端对接说明（后台改造第三步一期）

「交付 › 线路」页、可用区详情里的线路、商品编辑的「可售范围」页签、选购页「地域 → 可用区 → 线路」、
购物车、订单和实例上的线路，以及续费 / 升级被线路开关拦下时的提示。
前端照这份写页面；与代码不一致时以代码为准（文末列了源码位置）。

这一期的边界，页面文案请照着写，别让运营以为已经生效了：

- **开通位置不变**：机器仍按商品「开通参数」里的接入点、节点开。线路这一期只决定「能不能买、买的是哪条」，
  并记在订单和实例上。开通位置跟随可用区和线路是二期。
- 因为开通位置不变，**商品勾线路有一条限制**（见 2.1）：勾了广州的线路、机器却开在香港的组合保存不了。
- 魔方 V10 转售商品是例外：线路的上游线路（`line_id`）会在下单时替客户选进规格、转给上游，所以这类商品
  一期就能真正按线路开通，也可以跨可用区勾。
- 线路**不改定价**：价格还是商品的计价方案（线路价格表是三期）。
- **没勾任何线路的商品和改造前完全一样**：选购页不出现「可用区 / 线路」这一步，下单、购物车、开通都不变。

## 0. 通用约定

**鉴权**：`/api/v1/admin/...` 要管理员登录态 + 接口权限点（第 9 节）；`GET /api/v1/products/:id/placements` 访客可调，
带了用户令牌会按客户身份过滤可见范围。

**响应**：与其它接口一样。成功 `{"code":10000,"success":true,"message":"操作成功","data":{…}}`；失败 `success` 为 false，
`code` 见第 10 节，`message` 是可以直接展示的中文。需要说明原因的错误（勾选限制、上游参数不对……）原因接在文案后面，
`data.error` 里是同一段原因，例如：

```json
{ "code": 73121, "success": false,
  "message": "勾选的线路不满足这一期的开通位置限制：「电信」和其它线路不在同一个可用区（一期开通位置还不跟随线路，只能勾「广州一区」里的线路）",
  "data": { "error": "「电信」和其它线路不在同一个可用区（……）" } }
```

**时间**：`YYYY-MM-DD HH:mm:ss`（服务器时区）。

**命名**：代码和接口里线路一律叫 `route`（`route_id`、`/routes`），界面上叫「线路」。`line` 已经是「业务线」
（`business_line`、`line_key`），两者别混。

**线路的字段**（列表、详情、可售范围里都是这个结构）：

| 字段 | 说明 |
|---|---|
| `id` / `name` / `code` / `subtitle` | 名称（如「CN2 GIA」）、编码（全库唯一）、选购页副标题（如「回国优化」） |
| `zone_id` / `zone_name` / `region_id` / `region_name` | 所属可用区与地域 |
| `business_lines` | 适用业务线的 key 列表（`vm` / `dedicated` / `cl-3`…，取值同业务线接口的 `key`），**空数组 = 全部业务线** |
| `upstream_params` / `upstream_labels` | 这条线路在上游 / 插件里的位置参数（键 → 值）与名称快照。一期只有一个用处：键和商品某个规格同名时下单注入（魔方 V10 的 `line_id`、`data_center_id`）；其它键（PVE `bridge`、PVE Cloud `ip_pool`）只存储，二期开通时用 |
| `show_front` / `allow_new` / `allow_upgrade` / `allow_renew` | 四个开关：前台显示 / 新购 / 升级 / 续费，新建默认全开 |
| `visibility` | 可见范围：`0` 不限 / `1` 仅会员 / `2` 仅代理商（见 1.6） |
| `visibility_effective` | 本构建里这个可见范围是否生效（社区版库里留着的 1 / 2 为 false，谁都看不到） |
| `retain_days` | 到期 / 欠费停机后的保留天数，`null` = 跟随全站（见 6） |
| `sort_order` / `status` | 排序；状态 `1` 启用 / `2` 停用 |
| `zone_status` / `region_status` / `zone_storefront_status` | 所在可用区、地域的状态（资源域 1 可用 2 维护 3 下线）与前台状态（visible / sold_out / hidden），列表上提示「可用区维护中 / 售罄」用 |
| `zone_endpoint_id` / `zone_endpoint_title` | 所在可用区绑的接入点（0 = 没绑） |
| `product_count` / `active_instances` | 勾了它的商品数；归在它上面、没终止的实例数 |
| `created_at` / `updated_at` | |

## 1. 线路（交付 › 线路）

### 1.1 列表 `GET /api/v1/admin/routes?zone_id=&region_id=&business_line=&status=&keyword=&page=&limit=`

```json
{ "list": [ { "id": 12, "name": "CN2 GIA", "code": "gz-cn2", "subtitle": "回国优化",
              "zone_id": 47, "zone_name": "广州一区", "region_id": 45, "region_name": "华南",
              "business_lines": ["vm"], "upstream_params": {}, "upstream_labels": {},
              "show_front": true, "allow_new": true, "allow_upgrade": true, "allow_renew": true,
              "visibility": 0, "visibility_effective": true, "retain_days": null, "sort_order": 0, "status": 1,
              "zone_status": 1, "region_status": 1, "zone_storefront_status": "visible",
              "zone_endpoint_id": 49, "zone_endpoint_title": "PVE-广州",
              "product_count": 2, "active_instances": 5,
              "created_at": "2026-12-04 10:00:00", "updated_at": "2026-12-04 10:00:00" } ],
  "count": 1,
  "global": { "retain_days": 7 },
  "capabilities": { "visibility_member": true, "visibility_agent": true, "migrate_tools": true, "retain_days": true } }
```

- `business_line=vm` 筛「适用云服务器」的线路，包括没限定业务线（`[]`）的；页面顶部的「按适用业务线筛选」用它。
- `region_id` 筛地域下所有可用区的线路；可用区详情里「本区的线路」用 `zone_id=`。
- `global.retain_days`：全站的保留天数，线路的保留天数一栏留空时显示「跟随全站（7 天）」。
- `capabilities`：本构建有没有「仅会员」「仅代理商」、迁移小工具（社区版都是 false，对应的选项和按钮不出）。

### 1.2 详情 `GET /api/v1/admin/routes/:id`

`{route, global, capabilities}`，`route` 结构同列表一行。已删除的回 73101。

### 1.3 新建 `POST /api/v1/admin/routes`、修改 `PUT /api/v1/admin/routes/:id`

```json
{ "zone_id": 47, "name": "CN2 GIA", "code": "gz-cn2", "subtitle": "回国优化",
  "business_lines": ["vm"],
  "upstream_params": { "bridge": "vmbr1" }, "upstream_labels": { "bridge": "CN2 网桥" },
  "show_front": true, "allow_new": true, "allow_upgrade": true, "allow_renew": true,
  "visibility": 0, "retain_days": null, "sort_order": 0, "status": 1 }
```

| 字段 | 规则 |
|---|---|
| `zone_id` | 新建必填。必须是可用区（挂在地域下的那一行），选地域回 73104 |
| `name` | 新建必填，最多 64 字 |
| `code` | 不填自动生成；全库唯一（73103）；不能含「~」 |
| `business_lines` | 每个 key 要存在（73106）；`[]` = 全部业务线 |
| `upstream_params` | 键：小写字母开头的小写字母 / 数字 / 下划线，最多 20 个；值最长 255；值为空的键丢掉（73110） |
| `upstream_labels` | 只保留 `upstream_params` 里有的键 |
| `visibility` | 0 / 1 / 2（73107）；本构建没有的取值回 73108 |
| `retain_days` | 1–365（73109）；传 `null` = 跟随全站；**修改时不传 = 不改** |
| `status` | 1 / 2（73112） |

新建返回 `{"id": 12}`；修改时没传的字段不改。

**修改时的连带检查**：换了可用区、适用业务线或上游参数，后端会把勾了这条线路的每个商品重新按 2.1 的限制查一遍，
有商品因此不满足就整单拒绝（73113，原因里写明是哪个商品、为什么）。本来就不满足的商品不因这次修改拦你。

**修改成功后的影响面 `impact`**（只是提示，后端不拦；`notices` 非空时请弹给管理员看）：

```json
{ "impact": { "active_instances": 5,
              "upstream_params_changed": true, "upstream_affected_instances": 5,
              "retain_days_changed": true, "retain_days_effective": 1, "will_terminate": 3,
              "renew_closed": false, "will_expire": 0, "auto_renew_instances": 0,
              "notices": ["这条线路上还有 5 台未终止的实例：它们仍按原来的上游参数运行，不会跟着改；……",
                          "按现在的保留天数（1 天），这条线路上有 3 台已过期或欠费暂停的实例超过了保留期：下一轮出账会把它们终止并删除上游机器，不可恢复。不是本意的话，请马上把保留天数改回去。"] } }
```

- `active_instances`：归在这条线路上、还没终止的实例数。
- `upstream_params_changed` / `upstream_affected_instances`：这次真的改了上游参数（和原值逐键比过，原样提交不算）时为 true / 受影响的实例数。
  已有实例不会跟着改到新的上游参数上：规格里记的还是旧值，变配时这些规格只能保持实例现有的值（见 5.2）。
- `retain_days_changed` / `retain_days_effective` / `will_terminate`：这次真的改了保留天数时为 true；线路现在实际用的天数
  （线路没设 = 全站的）；按这个天数，**下一轮出账就会被终止**的实例数（已过期超过保留期的 + 欠费暂停超过保留期的，
  和出账引擎的终止条件一致）。终止会删上游机器、不可恢复，`will_terminate > 0` 时请用醒目的方式提示。
- `renew_closed` / `will_expire` / `auto_renew_instances`：这次把「续费」从开拨成关时为 true；开着自动续费、已经到期、
  下一轮出账会转成过期并停机（不再扣费续上）的实例数；线路上开着自动续费的未终止实例总数（以后到期时同样处理）。
- 这些数是**保存之后**算的（后端不拦，终止逻辑没变）。到期处理每天 00:05 跑一次、欠费处理每天 06:00 跑一次
  （也可以被管理员在后台手动触发），在那之前把值改回去就不会终止。

### 1.4 快捷开关 `PUT /api/v1/admin/routes/:id/switches`

列表上开关列直接拨用，单独授权（能拨开关 ≠ 能改线路的可用区、上游参数）：

```json
{ "show_front": false, "allow_new": true, "allow_upgrade": true, "allow_renew": false, "status": 1 }
```

没传的不改。成功后同样返回 `{"impact": {...}}`（字段同 1.3）：把「续费」从开拨成关时 `renew_closed=true`，
`will_expire` / `auto_renew_instances` / `notices` 说明有多少台开着自动续费的实例会受影响；拨别的开关时 `notices` 为空数组。

### 1.5 删除 `DELETE /api/v1/admin/routes/:id`

被（没删的）商品勾着、或还有没终止的实例归在它上面时回 73111，原因里写明各有多少；先去商品的可售范围里取消勾选。
删除是软删，编码会腾出来；历史订单和实例上的线路名照样显示。

### 1.6 四个开关、状态、可见范围各管什么

| 设置 | 管什么 | 不管什么 |
|---|---|---|
| 前台显示 关 | 选购页不列出这条线路 | **不拦下单**（和可用区「隐藏」一样，接口直接带 `route_id` 还能买）；要拦请关「新购」 |
| 新购 关 | 直接购买、购物车（加购与结算）、开放 API 下单、V10 兼容层下单都拒（73133）；选购页列出但标「停售」 | 已买实例的续费、升级 |
| 升级 关 | 客户的升级下单、升级试算拒（73141） | 降级；管理员操作 |
| 续费 关 | 客户手动续费、续费试算拒（73140）；**自动续费也停**：到期不扣费，按没开自动续费处理（置过期并停机）；到期提醒里写明（见 5.3） | **管理员后台续费照常可以** |
| 状态 停用 | 选购页不列出、不能新购（73132） | 已买实例的续费、升级只看各自的开关 |
| 可见范围 | 「仅会员」= 本站直接注册的客户（不是已审核的代理商；开放供货 API、V10 兼容层都要求代理商身份，接口下游自然排除；客户用自己的控制台访问密钥下单算本人）。「仅代理商」= 已审核的代理商。访客只看得到「不限」。看不到的买也买不了：回 73131，和请求一条不属于这个商品的线路一样（可见范围先判，不再分停用、停止新购，也不带线路名） | |

线路所在可用区或地域不是「可用」、或可用区「售罄」时，这条线路的新购也拒（73135）；可用区「隐藏」只是不列出。

「新购」「状态」「可见范围」对**没归线路的老实例**也管一件事：这类实例经变配把由线路决定的规格改到这条线路的值上，等于换到这条线路，按新购的口径判定（见 5.2）。


## 2. 商品的可售范围（商品编辑 › 可售范围）

### 2.1 一期的勾选限制

开通位置这一期还不跟随线路，所以商品勾的线路必须和「机器实际会开在哪」对得上。按商品的开通渠道分三种
（`product.mode`）：

| mode | 什么商品 | 规则 |
|---|---|---|
| `manual` | 没有开通渠道（资源类型的插件是 manual 或空，手工交付） | **不限可用区**。人按订单上的线路去开机，订单、实例和后台待手工开通的地方都显示地域 / 可用区 / 线路 |
| `v10_line` | 魔方 V10 转售，商品有 `line_id` 规格、开通参数的 `spec_map` 映射了 `line_id` | 每条线路的 `upstream_params.line_id`（填了 `data_center_id` 的一并）要在商品对应规格的选项里；**可以跨可用区**；线路所在可用区绑了接入点的，必须就是商品的接入点 |
| `same_zone` | 其余 | 所有线路在**同一个可用区**，且这个可用区绑的接入点和商品开通参数里选的接入点**一致**。两边都没选（商品用插件全局配置、可用区没绑接入点）也算一致；可用区绑了而商品没选的，提示「先给商品选同一个接入点」 |

`v10_line` 商品里对应不到上游线路的线路按 `same_zone` 规则算（它们不注入，机器开在商品固定配置的位置）。
另外每条线路的适用业务线要包含商品的业务线（73122）。

### 2.2 查询 `GET /api/v1/admin/products/:id/routes`

```json
{
  "product": { "id": 15, "name": "广州云服务器", "business_line": "vm", "provisioner": "proxmox",
               "endpoint_id": 49, "endpoint_title": "PVE-广州", "mode": "same_zone",
               "mode_help": "这一期开通位置还不跟随线路：只能勾同一个可用区的线路，……" },
  "selected": [ { "id": 12, "name": "CN2 GIA", "...": "线路字段同 1.1",
                  "ok": true, "reason": "", "rule": "same_zone" } ],
  "candidates": [ { "id": 12, "...": "线路字段", "selected": true, "eligible": true, "reason": "" },
                  { "id": 13, "...": "线路字段", "selected": false, "eligible": false,
                    "reason": "和其它线路不在同一个可用区（一期开通位置还不跟随线路，只能勾「广州一区」里的线路）" } ],
  "scope_ok": true
}
```

- `selected`：已勾的线路（顺序 = 选购页显示顺序），**逐条标出现在是否仍满足限制**（`ok` / `reason`）。
  可用区或商品后来换了接入点，已勾的线路可能就不满足了：页签上标红并显示 `reason`；这几条客户下单会被拒（73137），
  选购页置灰。`scope_ok=false` 时页签顶部给一条提示。
- `candidates`：适用这个商品业务线的、没删的线路。`eligible` 是「在现有勾选的基础上再勾它，能不能保存」，
  不能的置灰并用 `reason` 做提示。
- `mode_help` 可以直接显示在页签顶部。

### 2.3 保存 `PUT /api/v1/admin/products/:id/routes`

```json
{ "route_ids": [12, 14] }
```

整体替换：数组顺序就是选购页的显示顺序；`[]` = 全部取消（商品回到老模式）。不满足 2.1 的限制整单拒绝，
回 73121（只是业务线不适用时回 73122），原因里逐条写明是哪条线路、为什么。成功返回同 2.2 的结构。

## 3. 选购页与下单

### 3.1 选购页 `GET /api/v1/products/:id/placements`（访客可调）

```json
{
  "product_id": 15,
  "enabled": true,
  "hidden_specs": ["line_id"],
  "regions": [
    { "id": 45, "name": "华南",
      "zones": [
        { "id": 47, "name": "广州一区", "storefront_status": "visible", "sold_out": false, "max_purchase_years": 3,
          "requirements": { "realname": true, "icp": false, "ip_whitelist": false },
          "realname_satisfied": false,
          "routes": [
            { "id": 12, "name": "CN2 GIA", "subtitle": "回国优化", "purchasable": true, "reason": "",
              "spec_values": { "line_id": "58" } },
            { "id": 14, "name": "BGP", "subtitle": "", "purchasable": false, "reason": "new_disabled",
              "spec_values": { "line_id": "59" } } ] } ] } ],
  "purchasable": true,
  "purchase_block": ""
}
```

- **`enabled=false`（商品没勾任何线路）：照旧走原来的「地域」选择，什么都不用改。**
- 和商品详情接口同一口径：商品不存在回 73120，下架 / 维护回 60107。
- `enabled=true`：按「地域 → 可用区 → 线路 → 配置」依次选。只列出这个客户看得到的线路（停用、关了前台显示、
  可见范围不包括他的都不在）；可用区 / 地域不可用、可用区隐藏的整个不出。
- `purchasable=false` 的线路置灰不让选：`reason` 是 `new_disabled`（停止新购，显示「停售」）、`sold_out`（可用区售罄）、
  `unavailable`（商品的可售范围和开通位置对不上了，等管理员处理，显示「暂不可售」）。
- `requirements` / `realname_satisfied` 与 `GET /api/v1/zones` 同一口径：要求实名而客户还没实名的，付款前提示并给「去认证」入口。
- 顶层 `purchasable` / `purchase_block`（2.6）：**这个商品新购能不能下**，和线路无关、`enabled=false` 时也有。商品所在分类
  被删、停用或上级分类停用（控制台目录、官网、公开商品列表 `/api/v1/products` 都不列出，见 `site-cms.md`「分类看不见的商品不上目录」）时 `purchasable=false`、`purchase_block="category_hidden"`，
  选购页像商品下架一样提示「暂不可购买」、不让下单；下单、加购、结算接口也会拒（60723「商品不可购买」，和下架同一个码），
  管理员代客下单不拦。接口本身照常返回线路树——升降配弹窗也调它，已有实例不受影响，不用看这两个字段。
- `hidden_specs`：由线路决定、选购页**不要再让客户选**的规格 code（魔方 V10 的 `line_id`、`data_center_id`），配置那一步把它们隐藏。
- 每条线路的 `spec_values`：**由这条线路决定的规格的值**（规格 code → 值），下单时后端会把它们注入规格。客户选了线路以后，
  前端算规格的显示条件（`when`）和组合规则时把它们当成已选的值（V10 按线路拆开的带宽档就靠它显示对）；提交时照旧不用带。
  只有本来就会注入规格的键（键和商品某个规格同名），线路上别的上游参数不带出来；不是 V10 商品时一般是 `{}`。

### 3.2 试算 `POST /api/v1/pricing/calculate`

多一个可选的 `route_id`：线路的上游参数注入同名规格后再算（V10 按线路拆开的带宽档才算得对）。
**不改定价**：非 V10 商品带不带 `route_id` 价格一样。

带了 `route_id` 时按调用方身份走和下单（3.3）同一个线路判定，不通过就回错误码、不给价（开放接口的 `/api/open/v1/pricing/calculate` 一样）：

- 线路不在商品的可售范围、或者调用方看不到它，都回 73131，分不出是哪一种。访客只看得到「不限」的线路；带用户令牌按客户身份算。
- 看得到的线路停用 73132、停止新购 73133、所在可用区暂不能买 73135、可售范围和开通位置对不上 73137。
- 不带 `route_id` 的试算不受影响。

**代客下单弹窗的试算**：这个接口不认管理端令牌，按访客算。所以「仅会员 / 仅代理商」的线路、停用或停止新购的线路，带 `route_id` 试算会被拒，
拿不到参考价。弹窗试算请不要带 `route_id`，改成把所选线路的 `spec_values`（3.4 代客下单取线路接口返回）并进 `specs` 再算：
效果和带 `route_id` 注入一样，不受线路的这些限制。

### 3.3 下单 `POST /api/v1/orders`（含开放 API 的 `POST /orders`）

多一个 `route_id`：

```json
{ "product_id": 15, "route_id": 12, "specs": { "cpu": 2, "memory": 4, "os": "101" },
  "billing_type": 1, "billing_cycle": 1, "quantity": 1 }
```

- 商品勾了可售线路时 `route_id` 必选；**可用区由线路推出来，`domain_id` 不用传**，传了而和线路所在可用区不一致回 73136。
- 没带 `route_id` 时，后端按规格里线路决定的那几个键（V10 的 `line_id` 等）唯一匹配一条可售线路，匹配到就当选了它
  （照样过全部检查）；匹配不到回 73130「请选择线路」。这是给 V10 兼容层下游和还没升级的页面留的。
- 检查顺序：线路在可售范围里（73131）→ 可见范围（看不到的也回 73131）→ 启用（73132）→ 开着新购（73133）→ 可用区在售（73135）→
  可售范围仍满足开通位置限制（73137）→ 可用区一致（73136）→ 可用区实名要求（72920，商业版）。
  客户看不到的线路不管停没停用、关没关新购都只回 73131，和不属于这个商品的线路分不出来：不让人借错误码看出这个商品勾了哪些看不到的线路、它们停没停用。
- 订单、开通出来的实例都记下线路（见第 4 节）。
- 没勾线路的商品带了 `route_id` 回 73131；不带就和改造前一样。

### 3.4 代客下单 `POST /api/v1/admin/orders`（两版都有）

同样多一个 `route_id`（勾了线路的商品必选，或按规格推断）。**不受线路的新购开关、停用、可见范围、可用区售罄限制**，
订单照常创建，响应在订单字段同一层多一个 `route_notice`，并在订单的管理员备注里留一行「代客下单越过线路限制：……」
（管理员备注 `admin_notes` 只在管理端返回；客户端和开放接口的订单详情、列表里它是空串，实例的 `remark` 同样）：

```json
{ "id": 102, "order_no": "…", "route_id": 12, "route_name": "CN2 GIA", "...": "订单其它字段",
  "route_notice": { "code": 73133, "message": "线路「CN2 GIA」已停止新购。代客下单不受这些限制，订单已创建；客户自己下单会被拦下。" } }
```

`route_notice.code` 固定是 73133，`message` 列出越过了哪几条。前端下单前最好二次确认。
线路不在可售范围、可用区不一致、可售范围和开通位置对不上这几条代客下单同样拒。
原来的实名提示 `notice`（商业版）不变；两个都没有时这两个字段都不出现。

**代客下单弹窗取线路** `GET /api/v1/admin/orders/route-options?product_id=&tenant_id=`（只读）：
有「订单-代客下单」（`admin:orders:post`）权限就能调，**不需要「商品-可售范围查看」**——它的权限点
`admin:orders:route-options:get` 登记了替代点，角色勾了代客下单或可售范围查看任意一个就放行，不用再单独勾。
弹窗请改用它，不要再调 `GET /admin/products/:id/routes`（那个要可售范围的查看权限）。

```json
{ "product_id": 15, "enabled": true, "hidden_specs": ["line_id"],
  "list": [
    { "id": 12, "name": "CN2 GIA", "subtitle": "回国优化", "zone_id": 47, "zone_name": "广州一区", "region_id": 45, "region_name": "华南",
      "status": 1, "show_front": true, "allow_new": false, "visibility": 0, "spec_values": { "line_id": "58" },
      "admin_allowed": true, "admin_reason": "",
      "customer_blocked": true, "customer_block_code": 73133, "customer_block_reason": "线路已停止新购" } ] }
```

- 列的是商品勾了的、没删的线路，顺序同选购页；停用、关了前台显示、可见范围不含客户的也列（代客下单可以选它们）。
- `admin_allowed=false`：可售范围已经和开通位置对不上（可用区 / 商品换了接入点），代客下单也会被拒（73137），置灰并显示 `admin_reason`。
- `customer_blocked`：客户自己买会不会被拦，`customer_block_code` / `customer_block_reason` 是第一条拦下的原因，顺序同 3.3
  （73134 可见范围不含这个客户 / 73132 停用 / 73133 停止新购 / 73135 可用区暂不能买）。73134 只是给管理员看的原因，
  客户自己下单时看不到的线路收到的是 73131（见 3.3）。代客下单选它照样能下，响应会带 `route_notice`；
  选之前可以先提示管理员。不传 `tenant_id` 时可见范围按访客算（「仅会员 / 仅代理商」的都算拦）。
- `enabled=false`：商品没勾线路，照旧选资源域；`hidden_specs`、`spec_values` 同选购页（3.1）。

### 3.5 购物车

- 加购 `POST /api/v1/cart`、修改 `PUT /api/v1/cart/:id`：多 `route_id`、`domain_id`（都可选）。
  勾了线路的商品加购时就过一遍 3.3 的检查（关了新购当场回 73133，不用等结算）。修改时不传 = 不改；改了 `route_id` 可用区跟着重推。
  没勾线路的商品传了 `domain_id` 才会记（与直接购买同一口径），不传和改造前一样。
- 列表 `GET /api/v1/cart` 每行多 `route_id` / `route_name` / `domain_id` / `domain_name`。线路后来关了新购等，
  这一行 `unavailable=true`、`unavailable_code` 是对应的错误码（73133 等），金额为 0、不计入合计，前端标灰提示删掉或换线路。
  **不能结算的车行照样带 `route_name` / `domain_name`**：线路停用、关了前台显示、可见范围不含这个客户、甚至被删了，名字都还在
  （客户当初是看得到并选了它的），前端不用再去选购页接口补名字。
- 结算 `POST /api/v1/cart/checkout`：逐行重新检查，任何一行不过整单拒、回那一行的错误码；带了可用区的车行按可用区的实名要求查。
- **加购之后线路或商品变了**，车里原有的行：
  - 线路被挪到另一个可用区：车行照常能结算，`domain_id` / `domain_name` 跟着线路变成新的可用区；
  - 商品回到老模式（可售范围全部取消）：车行按没勾线路的商品结算，`route_id` 变成 0、`route_name` 为空，`domain_id` 沿用加购时记下的；
  - 商品还勾着线路、只是不再含车行那条：`unavailable_code=73131`，客户要用修改接口换一条线路（或删掉重加）。
- 加购、修改时，线路注入的规格值（V10 的 `line_id` / `data_center_id`，即选购页 `spec_values` 里那几个键）会一并存进车行，
  所以列表返回的 `specs` 里有它们（前端照 `hidden_specs` 不显示即可，提交时照旧不用带）。换线路时跟着换；结算以线路当时的值为准。
  存下来是为了回滚：换回旧版本后车行里仍带着 `line_id`。
- 没勾线路的商品，车行记下的可用区在列表、结算时会再查一次是否存在：不存在或已删除的，这一行 `unavailable_code=60724`、结算回 60724
  （正常加购进来的不会遇到；防的是旧版本留下的、带着伪造可用区的车行）。
- 车行上的线路 / 可用区存在规格的内部键 `_route_id` / `_domain_id` 里，**列表返回的 `specs` 里不带它们**（用上面的单独字段）；前端也别往 `specs` 里塞下划线开头的键。

## 4. 订单和实例上的线路

| 接口 | 多出来的字段 |
|---|---|
| 订单列表 / 详情（客户端、管理端）`OrderInfo` | `domain_id` / `domain_name`（可用区，原来恒为空，现在按下单时选的填）、`region_id` / `region_name`、`route_id` / `route_name`。取首条明细；续费、变配单取所属实例的线路 |
| 实例列表 / 详情（客户端、管理端）`ServiceInstanceInfo` | `domain_name`（可用区名，原来恒为空）、`region_id` / `region_name`、`route_id` / `route_name`（没归线路为 0 / 空串） |
| 开通结果页 `GET /api/v1/orders/:id/instances` | `route_id` / `route_name` / `region_name` |
| 管理端实例列表 `GET /api/v1/admin/service-instances` | 多一个筛选参数 `route_id` |
| 开通任务列表 / 详情 `GET /api/v1/admin/provision-tasks[/:id]` | `domain_id` / `domain_name`、`region_id` / `region_name`、`route_id` / `route_name`（任务所属实例的，见 `docs/delivery-frontend-api.md` 4.1） |

老数据里可用区直接选成了地域（没有上级的资源域）的，`region_*` 就是它自己。

**规格里的内部键**：订单（`OrderInfo.specs`）、实例（`ServiceInstanceInfo.specs`）、开通结果页、购物车列表返回的规格，
客户端、管理端、开放接口一律去掉 `_route_id`、`_domain_id`（线路、可用区用上面的单独字段）；
**`_addons` 保留**（增值服务明细：买了哪些、单价。它是已发布的开发者文档里的字段，订单和实例接口里没有别的字段能替代）。
所以前端「显示规格时过滤下划线开头的键」的代码**要留着**，否则规格表里会多出一行 `_addons`。
库里的快照不动。发给开通插件 / 上游的开通、变配请求里下划线开头的键全部不带（包括 `_addons`）。手工交付的商品待手工开通时，
管理员按实例详情上的地域 / 可用区 / 线路去开机。

## 5. 续费、升级

### 5.1 客户续费 / 续费试算

`POST /api/v1/service-instances/:id/renew`、`POST /api/v1/pricing/renewal-preview`（以及 V10 兼容层的续费）：
实例所在线路关了续费回 73140，文案后面接「线路「CN2 GIA」」。续费按钮可以据此置灰并提示「该线路已停止续费」。

### 5.2 客户升级 / 升级试算、降级

- 关了升级：升级下单、升级试算回 73141；降级不受影响。
- 已归线路的实例，变配（升级、降级）请求里不能改由线路决定的规格（V10 的 `line_id`、`data_center_id`），回 73142
  （值和**实例现有的值**一致的照常放行，前端把整份规格带回来没问题；实例规格里没有这个键的老数据才和线路的上游参数比）。换线路这一期不做。
  管理员事后改了线路的上游参数，已有实例不跟着变：客户不能把实例改到线路的新值上，也不会因此什么都升不了。
- **没归线路的老实例**（商品勾线路之前买的，还没跑「归线路」小工具、或者被小工具跳过的）：
  - 请求没有改「这个商品勾的某条线路会注入的规格」（V10 的 `line_id`、`data_center_id`）：照旧放行；
  - 改了：等于经变配换到另一条线路上。后端按新值推出目标线路，再按**新购的口径**判定，不通过就拒，错误码与下单相同：
    目标线路客户看不到时先判、回 73131，文案后面不接线路名（不管它停没停用，客户本来就看不到它）；看得到的依次是
    73132（目标线路已停用）、73133（已停止新购）、73135（所在可用区暂不能购买）、73137（可售范围和开通位置对不上），
    升级和升级试算另查目标线路的「升级」开关（73141）。这几个文案后面接「线路「xx」」。
  - 新值对应不到线路、或对应到不止一条：回 73142。
  - 判定通过的照常变配；实例仍然不归任何线路（归线路还是用小工具）。
- 升级试算（`POST /api/v1/pricing/upgrade-preview`）与升级下单是同一个判定，73142 和上面这几个码试算时就会回。

### 5.3 自动续费、到期提醒

- 线路关了续费，开着自动续费的实例到期时**不扣费**，按没开自动续费处理（置过期并停机，之后按保留天数回收）。
- 到期提醒（`service.expiring`）多一个模板变量 `{renew_notice}`：只有所在线路关了续费才有内容
  （「注意：该服务所在的线路「CN2 GIA」已停止续费，到期后无法续费……」），平时是空串。
  站内信直接接在正文后面；邮件模板里没写 `{renew_notice}` 的，自动在正文末尾补一段，写了的按模板放；
  平时不会多出空段落。短信按云端模板码发，补不进去。通知模板编辑页的变量列表里已经有它。
- **管理员后台续费不受影响**（`POST /api/v1/admin/service-instances/:id/renew`）。

## 6. 到期保留天数

线路上的 `retain_days` 覆盖全站的保留天数（系统配置 `billing.retain_days`，没配用环境变量，默认 7）：
欠费暂停后多少天终止、到期未续费多少天终止，两条都按实例所在线路的天数算；没设、或实例没归线路的照旧按全站。
终止原因里写实际用了几天（「过期终止 (到期超过 1 天未续费)」）。

**把保留天数改短是不可逆的操作**：线路上已经过期 / 欠费暂停超过新天数的实例，下一轮出账就会被终止并删除上游机器。
修改接口的返回里有影响面（1.3 的 `impact.will_terminate` 和 `notices`）；「归线路」小工具的预览同样会标出写入后会被终止的实例（8.2）。

## 7. 接入点影响面（`GET /api/v1/admin/provisioner-endpoints/:id/impact`，交付模块原接口）多两个字段

```json
{ "...": "原有字段不变",
  "routes": [ { "id": 12, "name": "CN2 GIA", "zone_id": 47, "zone_name": "广州一区", "status": 1, "allow_new": true,
                "product_count": 2, "active_instances": 5 } ],
  "scope_products": [ { "id": 15, "name": "广州云服务器", "status": 1, "scope_ok": false,
                        "problems": ["「CN2 GIA」所在可用区绑的接入点「PVE-广州-新」和商品用的接入点「PVE-广州」不一致"] } ] }
```

- `routes`：绑定这个接入点的可用区里的线路（停了接入点，这些线路上的新单开不出来）。
- `scope_products`：可售范围和这个接入点有关的商品（商品开通参数选了它，或勾的线路所在可用区绑了它），
  `scope_ok=false` 的标红并列出 `problems`——这些商品的那几条线路客户下单会被拒。

## 8. 两个迁移小工具（商业版）

给已经在用魔方 V10 线路的站点用。**都是先预览（只读）、确认后才写入**：预览回一个 `token`，写入时原样带上；
预览之后有人改了数据（多了实例、线路变了），写入回 73151，重新预览即可。

### 8.1 从规格生成线路（商品编辑 › 可售范围里的按钮）

只对魔方 V10 转售、带「线路（`line_id`）」规格、`spec_map` 映射了 `line_id` 的商品可用（否则 73150，原因里说明）。

预览 `POST /api/v1/admin/products/:id/routes/from-specs/preview`：

```json
{ "zone_id": 47, "values": ["58", "59"], "data_center_id": "3" }
```

- `zone_id` 必填：生成的线路挂在哪个可用区；`values` 只生成这几个 `line_id` 选项，空 = 全部；
- `data_center_id` 可选：一并写进每条线路（要在商品「区域」规格的选项里，且 `spec_map` 映射了它）。

```json
{ "product_id": 15, "product_name": "香港 V10", "zone_id": 47, "zone_name": "香港一区",
  "items": [ { "line_id": "58", "label": "CN2", "action": "create", "route_id": 0, "name": "CN2",
               "code": "v10-p15-z47-l58-d3", "upstream_params": { "line_id": "58", "data_center_id": "3" },
               "already_selected": false },
             { "line_id": "59", "label": "BGP", "action": "reuse", "route_id": 20, "name": "BGP", "...": "…",
               "already_selected": true } ],
  "scope_ok": true, "problems": [], "token": "ae15f358fae838d80e86d263" }
```

`action=reuse`：同一可用区里已经有同样上游参数的线路，直接复用不重复建。`scope_ok=false` 时写入会被拒（73121），`problems` 说明原因。

写入 `POST /api/v1/admin/products/:id/routes/from-specs`：请求体同预览 + `token`。新建线路（适用业务线 = 商品的业务线），
并勾进商品的可售范围（排在已勾的后面），返回 `{created, reused, route_ids, scope}`，`scope` 同 2.2。

### 8.2 把已有实例归到线路（可售范围页签里的按钮）

预览 `POST /api/v1/admin/route-assignments/preview`：

```json
{ "product_id": 15, "route_id": 0 }
```

- `route_id=0`（自动）：按实例规格里的上游线路（`line_id` 等）对应商品勾的线路，实例规格里有的键都要对上；
- `route_id>0`：都归到这一条（要在商品的可售范围里）；实例规格里的上游线路和它对不上的不归。

```json
{ "product_id": 15,
  "items": [ { "instance_id": 301, "instance_no": "INS…", "name": "…", "tenant_id": 9, "status": 1,
               "route_id": 12, "route_name": "CN2", "zone_id": 47, "zone_name": "香港一区",
               "set_domain": true, "match": "line_id=58",
               "will_terminate": true, "retain_days": 1, "terminate_reason": "已过期 3 天，超过线路「CN2」的保留天数 1 天" } ],
  "skipped": [ { "instance_id": 305, "name": "…", "reason": "规格里的上游线路对应不到商品勾的任何线路" } ],
  "will_terminate_count": 1,
  "notices": ["有 1 台已过期或欠费暂停的实例，归到线路后超过了线路的保留天数：写入后下一轮出账会把它们终止并删除上游机器，不可恢复。请先处理这些实例（续费、或调大线路的保留天数）再写入。"],
  "token": "…" }
```

**`will_terminate`**：实例归到线路以后，保留天数按线路的算（`retain_days` 是目标线路实际用的天数，线路没设 = 全站的）。
已经过期 / 欠费暂停的实例如果超过了这个天数，**写入后下一轮出账就会被终止并删除上游机器**。预览里逐台标出并给原因，
`will_terminate_count > 0` 时 `notices` 有一句汇总，请在确认写入前醒目地显示（建议要求管理员二次确认）。后端只提示、不拦；
预览之后有实例跨过了保留期，写入会回 73151 要求重新预览。写入结果里 `will_terminate` 是这次写入的实例里会被终止的台数。

只处理这个商品下还没归线路、没终止的实例（一次最多 5000 台）。实例原来记在别的可用区的跳过（`skipped` 里写明）。

写入 `POST /api/v1/admin/route-assignments`：请求体同预览 + `token`。**只改标签，不碰远端**：写 `service_instance_routes`，
实例原来没有可用区的顺带补上（`set_domain`）。返回 `{assigned, domain_filled}`。打上之后这些实例开始受线路的续费 / 升级开关和保留天数约束。

## 9. 权限点

全部已写进权限点种子（启动时自动补进库），在角色管理里勾选。**新权限点不会自动授给已有的非超管角色。**

| 权限点 | 接口 |
|---|---|
| `admin:routes:get` / `admin:routes:post` | 线路 列表 / 新建 |
| `admin:routes::get` / `admin:routes::put` / `admin:routes::delete` | 线路 详情 / 修改 / 删除 |
| `admin:routes::switches:put` | 线路 快捷开关 |
| `admin:products::routes:get` / `admin:products::routes:put` | 商品可售范围 查看 / 保存 |
| `admin:orders:route-options:get` | 代客下单取线路（替代点：有 `admin:orders:post` 或 `admin:products::routes:get` 任意一个也放行，一般不用单独勾） |

商业版另有两个迁移小工具的权限点：

| 权限点 | 接口 |
|---|---|
| `admin:products::routes:from-specs:preview:post` / `admin:products::routes:from-specs:post` | 从规格生成线路 预览 / 写入 |
| `admin:route-assignments:preview:post` / `admin:route-assignments:post` | 实例归线路 预览 / 写入 |

选购页 `GET /api/v1/products/:id/placements` 不需要权限点。代客下单、实例列表等沿用原来的权限点。
代客下单弹窗除了 `admin:orders:post` 还要「租户-查看」`admin:tenants:get`（搜客户）、「商品-查看」`admin:products:get`（搜商品）、
「商品-详情」`admin:products::get`（规格和在售周期），不放宽；权限点标题已写成「订单-代客下单（需同时勾选：租户-查看、商品-查看、商品-详情）」，
老部署启动时库里还是旧标题「订单-代客下单」的会换成新标题（管理员自己改过的不动）。

## 10. 错误码（73100–73199）

| code | 文案 | 出现在 |
|---|---|---|
| 73100 | 请求参数不对 | 线路接口（原因接在文案后） |
| 73101 | 线路不存在 | |
| 73102 | 请填写线路名称 | |
| 73103 | 线路编码已被使用，请换一个 | |
| 73104 | 所属可用区不存在（要选可用区，不能选地域） | |
| 73105 | 保存失败 | |
| 73106 | 适用业务线里有不存在的业务线 | |
| 73107 | 可见范围只能是不限、仅会员、仅代理商 | |
| 73108 | 本版本的可见范围只有「不限」 | 社区版存 1 / 2 |
| 73109 | 保留天数要在 1 到 365 天之间，不填表示跟随全站 | |
| 73110 | 上游参数不对 | 原因接在文案后 |
| 73111 | 线路还有未终止的实例或被商品勾选，不能删除 | 删线路 |
| 73112 | 状态只能是启用、停用 | |
| 73113 | 换了可用区后，勾选这条线路的商品不再满足开通位置限制 | 修改线路，原因接在文案后 |
| 73120 | 商品不存在 | 可售范围、选购页 |
| 73121 | 勾选的线路不满足这一期的开通位置限制 | 保存可售范围、生成线路，原因接在文案后 |
| 73122 | 线路不适用于这个商品的业务线 | 保存可售范围 |
| 73130 | 请选择线路 | 下单、加购 |
| 73131 | 所选线路不在这个商品的可售范围内 | 下单、加购、结算、试算；客户看不到的线路也回它（不论停没停用、关没关新购）；没归线路的实例经变配换到看不到的线路（5.2） |
| 73132 | 所选线路已停用 | 下单、加购、结算、试算（带 `route_id`）；没归线路的实例经变配换到这条线路（5.2） |
| 73133 | 所选线路已停止新购 | 下单、加购、结算、试算（带 `route_id`）；代客下单 `route_notice.code`；没归线路的实例经变配换到这条线路（5.2） |
| 73134 | 所选线路不对你开放 | 客户的下单、加购、结算、变配不再回它（看不到的线路按 73131 回）；只用作代客下单取线路的 `customer_block_code`（3.4） |
| 73135 | 所选线路所在的可用区暂不能购买 | 下单、加购、结算、试算（带 `route_id`）；没归线路的实例经变配换到这条线路（5.2） |
| 73136 | 所选可用区和线路不一致 | 下单、加购 |
| 73137 | 这个商品暂时不能下单，请联系客服 | 可售范围和开通位置对不上了（服务端日志里有具体原因，后台可售范围页签能看到） |
| 73140 | 该实例所在的线路已停止续费 | 客户续费、续费试算 |
| 73141 | 该实例所在的线路已停止升级 | 客户升级、升级试算（没归线路的实例经升级换线路时，指目标线路） |
| 73142 | 线路决定的配置不能在升级里修改 | 升级、降级、升级试算：已归线路的实例改了由线路决定的规格；没归线路的实例改了以后对应不到唯一一条线路 |

商业版两个迁移小工具的错误码：

| code | 文案 | 出现在 |
|---|---|---|
| 73150 | 这个商品没有能生成线路的上游线路规格 | 从规格生成线路 |
| 73151 | 预览之后数据变了，请重新预览 | 两个迁移小工具的写入 |
| 73152 | 没有要写入的内容 | 两个迁移小工具 |

## 11. 版本归属

集中在 `pkg/edition/route.go` 一张表（路由注册、权限点种子、下单时的可见范围判断都只问它）：

| 功能 | 接口 | 社区版 | 商业版 |
|---|---|---|---|
| 线路增删改查 | `/admin/routes`、`/admin/routes/:id` | 有 | 有 |
| 四个开关（快捷修改与生效） | `PUT /admin/routes/:id/switches`；下单、续费、升级、自动续费里的检查 | 有 | 有 |
| 商品可售范围 | `/admin/products/:id/routes`；下单、购物车、试算带 `route_id` | 有 | 有 |
| 选购页三级选择 | `GET /api/v1/products/:id/placements` | 有 | 有 |
| 代客下单取线路 | `GET /api/v1/admin/orders/route-options` | 有 | 有 |
| 保留天数覆盖 | （出账引擎里的两条终止规则） | 有 | 有 |
| 可见范围「仅会员」 | （线路字段的取值 1） | **没有** | 有 |
| 可见范围「仅代理商」 | （线路字段的取值 2） | **没有** | 有 |
| 两个迁移小工具 | `…/routes/from-specs[/preview]`、`/admin/route-assignments[/preview]` | **没有** | 有 |

前端按线路列表接口的 `capabilities` 隐藏「仅会员 / 仅代理商」选项和迁移小工具按钮（也可以看 `/api/v1/site/version` 的
`features.membership` / `reseller` / `upstream`）。

## 12. 已知限制（请写到页面上或告诉运营）

- **开通位置不变**：非 V10 商品，线路只是记录和销售控制，机器照旧开在商品开通参数选的位置（见 2.1 的限制）。
- 「前台显示」关掉只是不列出，接口直接带 `route_id` 还能买；要拦新购请关「新购」。
- 开放 API 下单能带 `route_id`，但开放 API 还没有列出线路的接口；V10 兼容层（下游魔方 V10 进货）也没有选线路的配置项：
  它们只能买「按规格能唯一推断出线路」的 V10 商品，其余勾了线路的商品会被拒（73130）。这是方案的四期。
- 关「续费」之前已经下好、还没付款的续费单，付款后照常续上（检查在下单时做）。
- 线路价格表（三期）、按线路授权代理商（四期）都还没有。

## 13. 源码位置

| 内容 | 位置 |
|---|---|
| 路由注册、版本判断 | `internal/app/route_module.go`、`internal/app/route_tools_pro.go`、`pkg/edition/route.go` |
| 接口 | `biz/handler/route/` |
| 线路管理、可售范围、选购页、影响面、迁移小工具 | `biz/service/route_service/` |
| 下单 / 购物车 / 续费 / 升级 / 出账里的判定、一期限制 | `biz/service/route_policy/` |
| 下单、代客下单 | `biz/service/order_service/create_order.go`、`admin_create_order.go`、`order_enrich.go` |
| 购物车 | `biz/service/cart_service/route_lines.go` |
| 实例记线路、显示、变配检查 | `biz/service/service_instance_service/provisioning.go`、`route_display.go`、`route_gate.go` |
| 自动续费、保留天数、到期提醒 | `biz/service/billing_engine/billing_cycle_check.go`、`overdue_check.go`、`reminders.go`；`biz/service/notify_service/templates.go` |
| 表 | `biz/model/entity/route.entity.go`；回滚 `docs/route_rollback.sql` |
| 权限点 | `tools/seed/seedmenu/zz_route.go` |
