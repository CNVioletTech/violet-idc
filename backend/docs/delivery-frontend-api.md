# 交付模块 · 前端对接说明（后台改造批次 B）

「交付」顶栏入口下的四页：**接入点**、**地域与可用区**、**镜像**、**开通任务**，外加选购页要用的一个可用区接口。
前端照这份写页面；与代码不一致时以代码为准（文末列了源码位置）。

这一步的边界，页面文案请照着写，别让运营以为已经生效了：

- 可用区绑定的**接入点和上游位置只录入和展示**，实际开在哪仍按商品的「开通参数」走（第三步才改）。
- 可用区的**前台状态（显示 / 售罄 / 隐藏）和最长购买年限只存储**，在选购页接口里返回，下单接口这一步不按它们拦。
- 合规三项里只有**强制实名**会拦客户自助下单（全站开关打开时不选可用区、购物车结算也拦，见 2.6）；**需要备案、IP 白名单只存储和提示**。

## 0. 通用约定

**鉴权**：`/api/v1/admin/...` 要管理员登录态 + 接口权限点（第 5 节）；`GET /api/v1/zones` 访客可调，带了用户令牌会多回「是否已实名」。

**响应**：与其它接口一样。成功 `{"code":10000,"success":true,"message":"操作成功","data":{…}}`；
失败 `success` 为 false，`code` 见第 6 节，`message` 已是可以直接展示的中文。调用上游失败（72914）时
`message` 后面接着具体原因（「调用上游失败：mofang v1/areas: 上游返回 http 401（认证失败：检查账号、密码或密钥）」），
`data.error` 里是同一段原因。上游的响应体原文不会回给前端（安全检查第 3 条收紧了口径）：测试连接、测试未保存的配置、
上游位置候选、镜像导入、接入点的 `last_error` 都只给「哪个接口、什么状态码 / 出了什么事」，例如
「proxmox /nodes: 响应解析失败」「upstream GET /instances: http 502」；状态码后面、「响应不是 JSON」这类说明后面接的原文，
多行的整段，一律不给。原文只写进服务端日志（日志里也去掉了密钥），排查时看日志。

**分页**：`page`（从 1 起）、`limit`（默认 20，最大 200）。镜像列表是标准分页结构 `data: {list, count}`；
开通任务列表是 `data: {list, count, stats}`。

**时间**：一律 `YYYY-MM-DD HH:mm:ss`（服务器时区），没有值时是空串；测试连接结果里的 `probed_at` 是 RFC3339。

**版本**：交付模块两个版本都有，每个接口归哪个版本集中在 `pkg/edition/delivery.go`。目前：

| 功能 | 接口 | 社区版 | 商业版 |
|---|---|---|---|
| 测试连接 | `POST …/provisioner-endpoints/test`、`/test-all`、`/:id/test` | 有 | 有 |
| 定时探测与通讯状态 | 列表里的 `health` 字段（后台任务） | 有 | 有 |
| 影响面 | `GET …/provisioner-endpoints/:id/impact` | 有 | 有 |
| 地域与可用区、上游位置候选、选购页可用区 | `/regions`、`/zones`、`…/upstream-locations`、`GET /api/v1/zones` | 有 | 有 |
| 镜像 | `/os-images`、`/os-image-categories` | 有 | 有 |
| 开通任务 | `/provision-tasks` | 有 | 有 |
| 下单实名拦截 | （下单接口里的一道检查） | **不生效** | 生效 |

以后哪一项改成只给商业版，`GET /api/v1/site/version` 的 `features` 会多一个对应的键，前端按它隐藏；没出现的键按「有」处理。
魔方云、魔方财务、魔方 V10、通用上游、XinSSL 这几个插件本来就只有商业版带，社区版的插件下拉里不会出现。

## 1. 接入点

### 1.1 列表（原接口，多了字段）`GET /api/v1/admin/provisioner-endpoints?plugin_name=`

原有字段（`id / plugin_name / title / config / enabled / created_at`，`config` 里的密钥仍是 `******`）不变，同一层多了：

| 字段 | 说明 |
|---|---|
| `plugin_title` | 插件名称，「类型」列用（魔方云、Proxmox VE…） |
| `api_url` | 配置里的接口地址（`base_url` 或 `api_url`），「API 地址」列用；插件不在本构建里时为空 |
| `probe_supported` / `location_supported` / `image_import_supported` | 这类接入点支不支持测试连接、上游位置候选、按接入点导入镜像。为 false 的按钮置灰或不出 |
| `health` | 通讯状态，见下表 |
| `zones` | 绑定了它的可用区 `[{id, name, region_id, region_name, storefront_status}]`，「绑定可用区」列用；证书这类不需要可用区的为空数组 |
| `image_count` | 从它导入的镜像数 |
| `last_image_import_at` | 最近一次导入镜像的时间（「上次同步」列），没导入过为空 |

`health`：

| 字段 | 说明 |
|---|---|
| `status` | `unknown` 还没探过 / `ok` 正常 / `error` 失败（凭据错、上游报错）/ `timeout` 超时或连不上 / `unsupported` 不支持探测 |
| `latency_ms` | 最近一次耗时，「正常 · 86ms」 |
| `last_error` | 最近一次失败原因，成功后清空 |
| `consecutive_failures` | 连续失败次数（成功清零）。草稿里「连续 3 次探测超时」的提示条用它 |
| `last_probe_at` / `last_success_at` | 最近一次探测 / 最近一次成功的时间 |
| `last_source` | `manual`（有人点了测试连接）/ `schedule`（定时探测） |

示例（一行）：

```json
{
  "id": 49, "plugin_name": "mofang", "title": "魔方云-香港",
  "config": { "base_url": "https://hk-mf.example.com/AbCd", "username": "admin", "password": "******" },
  "enabled": true, "created_at": "2026-12-02 23:42:31",
  "plugin_title": "魔方云", "api_url": "https://hk-mf.example.com/AbCd",
  "probe_supported": true, "location_supported": true, "image_import_supported": true,
  "health": { "status": "ok", "latency_ms": 86, "last_error": "", "consecutive_failures": 0,
              "last_probe_at": "2026-12-02 23:47:30", "last_success_at": "2026-12-02 23:47:30", "last_source": "schedule" },
  "zones": [ { "id": 47, "name": "香港一区", "region_id": 45, "region_name": "中国香港", "storefront_status": "visible" } ],
  "image_count": 4, "last_image_import_at": "2026-12-02 23:42:31"
}
```

增删改仍用原来的 `POST / PUT /:id / DELETE /:id`，没变。

### 1.2 测试连接

| 接口 | 用途 | 请求体 | 落库 |
|---|---|---|---|
| `POST /api/v1/admin/provisioner-endpoints/:id/test` | 列表行上的「测试连接」 | 无 | 是（更新 `health`） |
| `POST /api/v1/admin/provisioner-endpoints/test-all` | 「全部测试连接」，测全部已启用的接入点 | 无 | 是 |
| `POST /api/v1/admin/provisioner-endpoints/test` | 新增 / 编辑弹窗里还没保存就测 | `{plugin_name, config, endpoint_id?}` | 否 |

编辑弹窗：带上 `endpoint_id`，`config` 里没改的密钥照旧传 `******`，后端用库里的值补上；`plugin_name` 可以不传。
**但只要改了任何一个非密钥的配置项（接口地址、账号、节点…），库里的密钥就一个都不带**：
- 密钥还传 `******` 的，回 72916「接入点的地址等配置改了，请重新填写密钥」，前端把密钥框清空，提示重新填写；
- 没传的密钥按空处理。
这是防止只有「测试连接」权限的人把地址换成别的服务器、借库里的密钥去请求。

**保存（原接口 `PUT /api/v1/admin/provisioner-endpoints/:id`）也是同一条规则**（安全检查第 4 条）：改了任何一个非密钥的配置项，
密钥还传 `******`、或者密钥键干脆没传而库里存着的，回 72916，**什么都不保存**；前端同样把密钥框清空、提示重新填写，
填好再保存。只改标题、启停，或者配置项都没改（库里没存的新配置项回传的是默认值也算没改）时，密钥照旧传 `******`、沿用库里的值。
不这样的话，把地址改成别人的服务器、密钥留掩码保存以后，定时探测就会带着库里的上游密钥去连新地址。

新增弹窗：不带 `endpoint_id`，`plugin_name` 必填。接口地址和保存时一样要过出站地址校验，内网地址会被拒（72900）。

**拨号阶段再拦一次内网地址**（2.6.0.0）：上面的校验只在保存 / 测试未保存配置的那一刻解析一次地址。之后所有开通插件
（测试连接、定时探测、开通、暂停、续费同步……）发请求时，传输层在真正建立连接的那一刻再检查目标 IP，内网 / 保留地址
（127/8、10/8、172.16/12、192.168/16、100.64/10、169.254/16、IPv6 环回 / 链路本地 / ULA 等）一律拒绝，
域名事后改解析到内网（DNS rebinding）也绕不过去。被拦时测试连接返回 `ok=false`、`status=error`，`error` 里是
「开通插件不允许连接内网 / 保留地址 x.x.x.x:端口（自建内网部署可设 APP_PLUGIN_ALLOW_PRIVATE_URL=true 放行）」，前端原样显示即可。
自建内网的 PVE 等照旧设 `APP_PLUGIN_ALLOW_PRIVATE_URL=true`（保存时的校验和这一道用同一个开关）。
配了出网代理（`HTTP_PROXY` / `HTTPS_PROXY`）的部署，插件请求照旧经代理发出：连代理本身放行，目标是字面内网 IP 的在交给代理前拦下，
目标主机名由代理去解析，这一段要在代理侧做目标白名单。

返回（`/test-all` 是 `{list: [同样的结构…]}`）：

```json
{
  "endpoint_id": 50, "title": "魔方云-错密码", "plugin_name": "mofang",
  "supported": true, "ok": false, "status": "error", "latency_ms": 12,
  "error": "mofang login failed: http 401（认证失败：检查账号、密码或密钥）",
  "probed_at": "2026-12-02T23:42:31+08:00"
}
```

- 测试连接本身总是返回成功（code 10000），连没连上看 `ok` / `status`；
- `supported=false` 时 `status=unsupported`，界面显示「不支持探测」，不要当失败标红；
- 单次探测最多 15 秒，超过记 `timeout`。

各类接入点探的是什么（都是只读调用，不会在上游开机器）：

| 插件 | 探测 |
|---|---|
| Proxmox VE | `GET /api2/json/version` |
| PVE Cloud | `GET /api/v1/regions` 第一页 |
| HTTP 开通驱动 / 外部开通插件 | `GET {base_url}/health`（没实现的老驱动会显示「没有实现 GET /health」） |
| 魔方云 | `GET v1/areas` 第一页，用开通链路的令牌（令牌 12 小时内有效就不重新登录；配了固定 access-token 就不登录） |
| 魔方业务系统 V10 | 用现有会话读主机列表第一页 `GET console/v1/host`（没有令牌、令牌过期或回 401 时才登录） |
| 老魔方财务 | 登录换 JWT（上游没有不用登录的只读接口可探，所以**定时探测默认不跑**，只手动测试，见 1.3） |
| 通用上游（smart） | `GET /api/open/v1/products` 第一页 |
| XinSSL | `GET /api/open/v1/orders` 第一页 |

### 1.3 定时探测

后台每分钟看一次，距上次探测超过间隔的、已启用的接入点（插件本身也要启用）各探一次，结果写进 `health`
（`last_source=schedule`）。间隔在「系统配置」里：`delivery.endpoint_probe_minutes`，默认 5，填 0 关闭，最大 1440。
前端不用为它单独做设置页，设置中心如果要放，读写这个配置键即可（现有的系统配置接口）。

测**已保存的**接入点（定时探测、列表行上的测试连接、全部测试连接）用的是开通链路缓存的那个插件实例：
- 带着登录令牌，探测走现有会话，不会每次新登录，也不会把开通用的令牌顶掉；
- 接入点配置一改就自动换新实例、重新认证。
- 测**还没保存的**配置（编辑弹窗里的测试连接）照旧用新副本。
- 列上游位置候选（1.5）、列上游镜像和从接入点导入镜像（3.2）也一样：已保存且启用的接入点用开通链路缓存的那个实例，
  不再每次新登录一次（魔方云要是「新登录顶掉旧令牌」，以前列一次位置或镜像就可能把开通用的令牌顶掉）；接入点停用时才用新副本。

每次探测都得重新登录上游的插件，定时探测**默认不跑**，只保留手动测试连接，免得每隔几分钟登录一次上游：
- 这类插件的接入点，「上次探测」停在最近一次手动测试；
- 系统配置 `delivery.endpoint_probe_login` 填 1，定时探测也会对它们跑，默认 0。

### 1.4 影响面 `GET /api/v1/admin/provisioner-endpoints/:id/impact`

```json
{
  "endpoint_id": 49, "title": "魔方云-香港", "plugin_name": "mofang",
  "health": { "status": "ok", "latency_ms": 86, "...": "同 1.1" },
  "zones": [ { "id": 47, "name": "香港一区", "region_id": 45, "region_name": "中国香港", "storefront_status": "visible" } ],
  "products": [ { "id": 15, "name": "香港 CN2 GIA", "status": 1 } ],
  "on_sale_products": 1,
  "active_instances": 12,
  "instances_by_status": { "0": 1, "1": 10, "2": 1 },
  "image_count": 4
}
```

- `products`：开通参数里选了这个接入点的商品（`status` 1 上架 / 2 下架 / 3 维护）；
- `active_instances`：路由到这个接入点、还没终止的实例数（`instances_by_status` 按 0 待开通 / 1 运行中 / 2 已暂停 / 3 已过期细分）；
- 第三步一期起多了 `routes`（绑定这个接入点的可用区里的线路）和 `scope_products`（可售范围和这个接入点有关的商品，
  标出是否仍满足一期的开通位置限制），见 `docs/route-frontend-api.md` 第 7 节。

### 1.5 上游位置候选 `GET /api/v1/admin/provisioner-endpoints/:id/upstream-locations?key=&<上级键>=`

可用区编辑页「去哪开通」那一块用。分两步：

1. 不带 `key`：只回这个接入点有哪些**位置参数**（插件在商品开通参数里标了「可用区级」的那些键），按声明顺序；
2. 带 `key`：实时从上游拉这个键的候选。`depends_on` 里的上级键要一起带上（如拉节点时带 `&region=1`）。

```json
// GET …/49/upstream-locations
{ "supported": true,
  "fields": [
    { "key": "region", "label": "区域", "type": "select", "required": false, "remote": true, "depends_on": [], "options": [], "help": "魔方云区域(area)" },
    { "key": "node", "label": "节点", "type": "select", "required": false, "remote": true, "depends_on": ["region"], "options": [], "help": "…" }
  ], "key": "", "list": [] }

// GET …/49/upstream-locations?key=node&region=1
{ "supported": true, "fields": [ …同上… ], "key": "node",
  "list": [ { "value": "10", "label": "HK-01" }, { "value": "11", "label": "HK-02" } ] }
```

- `supported=false`（`fields` 为空）：这类接入点没有可用区级的位置参数，界面上不显示「上游位置」，只选接入点即可；
- `remote=false` 的字段用 `options` 里的静态选项（没有选项就给文本框）；
- 选好后把**值和看到的名字**一起存进可用区（`upstream_params` / `upstream_labels`，见 2.3），之后下单不再去上游查。

目前各插件的位置参数：

| 插件 | 可用区级（候选接口返回的） | 线路级（第三步用，这一步不出现） |
|---|---|---|
| Proxmox VE | `node` 节点 → `storage` 目标存储 | `bridge` 网桥 |
| PVE Cloud | `region` 区域 → `node` 节点 | `ip_pool` 公网 IP 池 |
| HTTP 开通驱动 / 外部插件 | 无 | 无 |
| 魔方云 | `region` 区域 → `node` 节点 | 无 |
| 魔方 V10 / 老魔方财务 / 通用上游 / XinSSL | 无（位置写在商品的「固定配置项」JSON 里，这一步不拆） | 无 |

## 2. 地域与可用区

复用原来的资源域表。**地域 = 没有上级的行，可用区 = 挂在地域下的行**。老数据里挂在地域下面的行
（旧接口建出来的，`type` 也是 `region`）照样按可用区显示和编辑，`type` 字段原样展示即可。
旧接口 `/api/v1/admin/resource-domains` 和客户端 `GET /api/v1/resource-domains` 都没动。

`status`（资源域原有字段）：1 可用 / 2 维护 / 3 下线。这和可用区的「前台状态」是两回事：
`status` 不是 1 的可用区，选购页接口直接不返回。

### 2.1 地域树 `GET /api/v1/admin/regions`

```json
{
  "list": [
    { "id": 45, "name": "中国香港", "code": "region-1f2e3d4c", "type": "region", "country": "中国", "city": "",
      "status": 1, "sort_order": 1, "created_at": "…", "updated_at": "…",
      "zones": [ { …可用区，结构同 2.2… } ] }
  ],
  "global": { "realname_required": false, "icp_required": false, "ip_whitelist": false, "realname_gate_enabled": true }
}
```

`global` 是三个全站开关的当前值，「跟随全局（开 / 关）」的括号里显示它；`realname_gate_enabled` 为 false
时（社区版）强制实名这一项要提示「本版本不拦截下单」。

新建 `POST /api/v1/admin/regions`、修改 `PUT /api/v1/admin/regions/:id`：

```json
{ "name": "中国香港", "code": "hk", "country": "中国", "city": "", "status": 1, "sort_order": 1 }
```

`name` 新建必填；`code` 不填自动生成（全库唯一，重复回 72924）；修改时没传的字段不改。
新建返回 `{"id": 45}`。删除 `DELETE /api/v1/admin/regions/:id`：下面还有可用区回 72926，有资源池或在用实例回 72927。

### 2.2 可用区

| 接口 | 说明 |
|---|---|
| `GET /api/v1/admin/zones?region_id=&endpoint_id=&storefront_status=&keyword=` | 平铺列表 `{list, count, global}`（不分页） |
| `GET /api/v1/admin/zones/:id` | `{zone, global}` |
| `POST /api/v1/admin/zones` | 新建，返回 `{id}` |
| `PUT /api/v1/admin/zones/:id` | 修改（没传的字段不改） |
| `DELETE /api/v1/admin/zones/:id` | 删除；有在用实例、子级或资源池回 72927。镜像的开放关系一起清掉 |

可用区结构：

```json
{
  "id": 47, "region_id": 45, "region_name": "中国香港",
  "name": "香港一区", "code": "zone-ab4f10cf", "type": "zone", "status": 1, "sort_order": 0,
  "endpoint_id": 49, "endpoint_title": "魔方云-香港", "endpoint_plugin": "mofang",
  "endpoint_health": { "status": "ok", "latency_ms": 86, "...": "同 1.1；没绑接入点时为 null" },
  "upstream_params": { "region": "1", "node": "10" },
  "upstream_labels": { "region": "香港", "node": "HK-01" },
  "address": "香港将军澳 ×× 数据中心",
  "storefront_status": "visible",
  "max_purchase_years": 3,
  "compliance": {
    "realname":     { "required": true,  "policy": "on",      "source": "zone" },
    "icp":          { "required": false, "policy": "inherit", "source": "global" },
    "ip_whitelist": { "required": false, "policy": "off",     "source": "zone" }
  },
  "image_count": 4, "created_at": "…", "updated_at": "…"
}
```

### 2.3 新建 / 修改可用区的请求体

```json
{
  "region_id": 45,
  "name": "香港一区",
  "code": "hk-1",
  "status": 1,
  "sort_order": 0,
  "endpoint_id": 49,
  "upstream_params": { "region": "1", "node": "10" },
  "upstream_labels": { "region": "香港", "node": "HK-01" },
  "address": "香港将军澳 ×× 数据中心",
  "storefront_status": "visible",
  "max_purchase_years": 3,
  "realname_policy": "on",
  "icp_policy": "inherit",
  "ip_whitelist_policy": "off"
}
```

| 字段 | 规则 |
|---|---|
| `region_id` | 新建必填，必须是地域（没有上级的行）。修改时传了就是移到别的地域 |
| `name` | 新建必填 |
| `code` | 不填自动生成 |
| `endpoint_id` | 绑定的接入点，0 = 不绑。换了接入点而没传 `upstream_params` 时，旧的上游位置自动清空 |
| `upstream_params` | 上游位置：位置参数键 → 值，键只能是 1.5 里 `fields` 返回的键（否则 72931）；传 `{}` 清空；没绑接入点不能填 |
| `upstream_labels` | 同样的键 → 名称快照（多出来的键丢掉） |
| `storefront_status` | `visible` 显示 / `sold_out` 售罄 / `hidden` 隐藏（否则 72928） |
| `max_purchase_years` | 0–10，0 = 不限（否则 72932） |
| `realname_policy` / `icp_policy` / `ip_whitelist_policy` | `inherit` 跟随全局 / `on` 开 / `off` 关（否则 72929），默认 `inherit` |

### 2.4 全站开关

三个「跟随全局」跟的是站点配置（「站点信息」页 features 分组里的开关，设置中心也读写这三个键），出厂都是关：

| 键 | 含义 |
|---|---|
| `compliance.realname_required` | 强制实名（全站默认） |
| `compliance.icp_required` | 需要备案（全站默认） |
| `compliance.ip_whitelist` | IP 白名单（全站默认） |

注意 `features.realname` 不是它：那个只管「实名认证入口显示不显示」，与下单拦不拦无关。

### 2.5 选购页可用区 `GET /api/v1/zones?region_id=`（访客可调）

2.6.0.0 起可以多带一个 `product_id`：带上时 `requirements.realname` 叠加这个商品的「实名要求」（见 2.6 节与
`docs/realname-frontend-api.md`）；不带与原来一样。

只返回资源域状态可用、地域也可用、前台状态不是「隐藏」的可用区：

```json
{ "list": [
  { "id": 47, "name": "香港一区", "region_id": 45, "region_name": "中国香港",
    "storefront_status": "visible", "sold_out": false, "max_purchase_years": 3,
    "requirements": { "realname": true, "icp": false, "ip_whitelist": false },
    "realname_satisfied": false },
  { "id": 48, "name": "香港二区", "region_id": 45, "region_name": "中国香港",
    "storefront_status": "sold_out", "sold_out": true, "max_purchase_years": 0,
    "requirements": { "realname": false, "icp": true, "ip_whitelist": false },
    "realname_satisfied": false }
] }
```

- `realname_satisfied`：带了用户令牌时是当前客户是否已实名；访客为 `null`；
- `requirements.realname` 为 true 且 `realname_satisfied` 不是 true 时，付款前提示「该可用区要求先完成实名认证」并给「去认证」入口；
- `sold_out` 的置灰不让选（这一步下单接口不按它拦，靠前端挡）；`icp` / `ip_whitelist` 这一步只提示。

### 2.6 下单时的实名检查

客户自助下单（`POST /api/v1/orders`，含开放 API 下单）和购物车结算，客户还没通过实名（`real_name_status` 不是 1）时，按下面的规则拦。

2.6.0.0 起**先看商品的「实名要求」**：商品设成「必须实名」一律拦（72934），设成「不需要」一律不拦，
「跟随全站」（没设置过的商品都是它）才按下表看可用区和全站开关。商品的设置见 `docs/realname-frontend-api.md`。

| 情况 | 结果 |
|---|---|
| 带了 `domain_id`，这个可用区单独设成「开」 | 拦，72920 |
| 带了 `domain_id`，这个可用区单独设成「关」 | 不拦（不管全站开关） |
| 带了 `domain_id`，这个可用区跟随全局，全站「强制实名」打开 | 拦，72920 |
| 没带 `domain_id`，全站「强制实名」打开 | 拦，72933 |
| 购物车结算（不带可用区），车里有商品、全站「强制实名」打开 | 拦，72933（只有域名 / 邮箱这类非商品行不拦） |
| 全站关、可用区跟随全局或没选可用区 | 不拦 |

```json
{ "code": 72920, "success": false, "message": "所选可用区要求先完成实名认证，请先到「实名认证」完成认证后再下单" }
{ "code": 72933, "success": false, "message": "本站要求先完成实名认证才能下单，请先到「实名认证」完成认证后再下单" }
```

前端按 72934 / 72920 / 72933 弹「去实名认证」。

**已知的口子（请写到后台页面上）**：
- 全站「强制实名」**关着**、只把某个可用区单独设成「开」时，拦不严：客户不选这个可用区、或者选别的可用区就能下单。
- 原因是这一步开通还不看可用区，开出来的机器一样；第三步做完之前堵不上。
- 可用区设置页上「强制实名」选「开」的旁边，建议提示：「全站没开强制实名时，只对选了这个可用区的订单生效，
  客户不选它照样能下单；要全站都拦请打开设置里的『强制实名（全站默认）』」。
- 全站开关打开时没有这个口子。

**管理员代客下单**（`POST /api/v1/admin/orders`）不拦。客户未实名、按上面的规则本该被拦时，订单照常创建，
响应的订单字段同一层多一个 `notice`（`code` 是 72934、72920 或 72933），前端用它提醒管理员：

```json
{ "id": 102, "order_no": "2026120223423200097800", "...": "订单其它字段不变",
  "notice": { "code": 72920, "message": "该客户还没有完成实名认证，而所选可用区要求实名。代客下单不受限制，订单已创建；客户自己在这个可用区下单会被拦下。" } }
```

没有提示时不出现 `notice` 字段。

## 3. 镜像

镜像目录（「镜像版本」「系统类别」两个页签）是这一步新建的，和商品「开通参数」里的「同步该节点镜像」**互不相干**：
那个按钮照旧把镜像同步给商品，客户下单选系统这一步也还是读那边。这里导入的镜像是给第三步「选购页按可用区选镜像」准备的。

### 3.1 镜像版本列表 `GET /api/v1/admin/os-images?endpoint_id=&category_id=&zone_id=&visible=1|0&os_type=linux|windows&keyword=&page=&limit=`

```json
{ "list": [
  { "id": 13, "endpoint_id": 49, "plugin_name": "mofang",
    "upstream_id": "101", "upstream_name": "Debian 12 x64", "upstream_group": "Debian",
    "name": "Debian 12 x64", "category_id": 3, "category_name": "Debian", "os_type": "linux",
    "default_username": "root", "default_port": 22, "system_disk_gb": 20,
    "sort": 0, "visible": true, "imported_at": "2026-12-02 23:42:31",
    "endpoint_title": "魔方云-香港",
    "zones": [ { "id": 47, "name": "香港一区", "region_id": 45, "region_name": "中国香港", "storefront_status": "" } ],
    "created_at": "…", "updated_at": "…" }
], "count": 4 }
```

`upstream_*` 是导入时上游的原样信息（只读）；`name` 等是本地可改的。`zones` 里的 `storefront_status` 这里不填。

### 3.2 从接入点导入

先看一眼：`GET /api/v1/admin/os-images/upstream?endpoint_id=49`

```json
{ "list": [ { "id": "101", "name": "Debian 12 x64", "group": "Debian", "os_type": "", "imported": true, "image_id": 13 },
            { "id": "201", "name": "Windows Server 2022", "group": "Windows", "os_type": "", "imported": false, "image_id": 0 } ] }
```

导入：`POST /api/v1/admin/os-images/import`

```json
// 请求
{ "endpoint_id": 49, "system_disk_gb": 20 }
// 响应
{ "endpoint_id": 49, "listed": 4, "created": 2, "existing": 2, "missing_upstream": 0,
  "created_ids": [15, 16], "zone_ids": [47, 48] }
```

- `system_disk_gb` 必填，1–10240（否则 72946）；
- 上游有、本地还没有的各建一条：Windows 默认 `administrator / 3389`，其它 `root / 22`；系统类别按名称自动归类（没有就新建）；
- 新建的镜像自动开放给**绑定了这个接入点的全部可用区**（`zone_ids`）；已导入过的不动（名称、开放范围都可能被改过）；
- `missing_upstream`：本地有、这次上游没列出来的条数（可能上游下架了），不自动删，可以在页面上提示；
- 魔方云的镜像挂在节点上：按绑定可用区的上游位置去列（有节点按节点，只有区域就列区域下全部节点）。没有可用区绑它时回 72914，
  `message` 里说明「请先给可用区绑定这个接入点的区域或节点」；
- 不支持的接入点回 72915（`image_import_supported=false` 的按钮别出）。

目前支持导入的接入点：

- Proxmox VE：集群里的全部模板（template=1 的虚拟机），不需要可用区位置；
- PVE Cloud：镜像库里的系统模板，不需要可用区位置；
- 魔方云：按节点列（见上）。

### 3.3 修改与显示隐藏

`PUT /api/v1/admin/os-images/:id`（没传的不改），返回修改后的整条（结构同 3.1）：

```json
{ "name": "Debian 12 x64（推荐）", "category_id": 3, "os_type": "linux",
  "default_username": "root", "default_port": 22, "system_disk_gb": 25, "sort": 0, "visible": true,
  "zone_ids": [47] }
```

`zone_ids` 传了就整体替换开放的可用区（`[]` = 全部收回）；里面不是可用区的 ID 回 72944。

`PUT /api/v1/admin/os-images/:id/visibility` `{"visible": false}`：显示 / 隐藏。

### 3.4 系统类别

| 接口 | 说明 |
|---|---|
| `GET /api/v1/admin/os-image-categories` | `{list: [{id, name, os_type, icon, sort, visible, image_count, created_at, updated_at}]}`，按 `sort` 排 |
| `POST /api/v1/admin/os-image-categories` | `{name, os_type?, icon?, sort?, visible?}`，返回 `{id}`；重名回 72942 |
| `PUT /api/v1/admin/os-image-categories/:id` | 同上字段，没传的不改 |
| `PUT /api/v1/admin/os-image-categories/:id/visibility` | `{"visible": false}` |

`icon` 是图标键：`debian / ubuntu / centos / rocky / alma / fedora / arch / alpine / opensuse / freebsd / windows / linux` 等，
与实例详情里系统图标用的是同一套。类别没有删除接口（镜像会引用它），不要的隐藏即可。

## 4. 开通任务

### 4.1 列表 `GET /api/v1/admin/provision-tasks?stage=&verb=&trigger=&service_instance_id=&tenant_id=&order_id=&skipped_with_channel=1&channel_unavailable=1&page=&limit=`

`stage` 筛选项（页签）：

| stage | 页签 | 含义 |
|---|---|---|
| `queued` | 排队中 | 等执行器认领 |
| `running` | 执行中 | 正在执行，或渠道异步开通中等就绪 |
| `retrying` | 重试中 | 失败了，等退避到期自动再试（`next_run_at`） |
| `manual` | 待人工 | 自动重试已用尽，没人处理过 |
| `closed` | 已关闭 | 待人工的任务被人关闭了（带关闭原因） |
| `succeeded` | 已完成 | 成功（待人工的任务手动重试成功后也在这里） |
| `cancelled` | 已取消 | 实例已退订或已不存在，执行器自己放弃的（不单独做页签也行） |

不传或 `all` = 全部。`skipped_with_channel=1` 只看「商品配了开通渠道，开通任务却被当成没有渠道跳过、直接自动激活」的任务——
这是以前的问题（渠道停用时下的单被白白激活），新单已经不会再出现（见 4.4），老的留在这里方便核对。

`channel_unavailable=1` 只看最近一次失败是「开通渠道不可用」的任务（修好渠道后可以一起重试）；
`trigger=` 按触发来源筛（取值见 4.5）。

```json
{
  "count": 1,
  "stats": { "queued": 0, "running": 0, "retrying": 1, "manual": 0, "closed": 0, "succeeded": 0, "cancelled": 0, "skipped_with_channel": 0 },
  "manual_by_verb": { "provision": 0, "sync": 0, "changeplan": 0, "suspend": 2, "unsuspend": 0, "terminate": 1, "renew": 0, "transfer": 0 },
  "list": [ {
    "id": 50, "service_instance_id": 142, "instance_name": "新加坡-2026…", "instance_status": 0,
    "product_id": 19, "product_name": "新加坡", "tenant_id": 9, "tenant_name": "演示租户", "order_id": 104,
    "verb": "provision", "verb_label": "开通",
    "status": "failed", "stage": "retrying", "stage_label": "重试中",
    "attempts": 1, "max_attempts": 5,
    "last_error": "开通渠道不可用：接入点 #50「PVE-广州-02」已停用",
    "next_run_at": "2026-12-02 23:43:34", "started_at": "2026-12-02 23:42:34", "finished_at": "",
    "actor_type": "system", "actor_id": 0,
    "provisioner": "", "endpoint_id": 0,
    "created_at": "…", "updated_at": "…",
    "review": { "note": "", "note_by": 0, "note_at": "", "closed_at": "", "closed_by": 0, "close_reason": "" },
    "retryable": true, "closable": false, "skipped_with_channel": false,
    "trigger": "", "trigger_label": "", "channel_unavailable": true, "upstream_called": false,
    "auto_requeued_at": "",
    "domain_id": 47, "domain_name": "广州一区", "region_id": 45, "region_name": "华南",
    "route_id": 12, "route_name": "CN2 GIA"
  } ]
}
```

- `stats` 不受 `stage` 筛选影响（其它筛选条件照样生效），给页签角标用；
- `verb`：`provision` 开通 / `sync` 同步信息 / `changeplan` 变配 / `suspend` 暂停 / `unsuspend` 解除暂停 / `terminate` 退订释放 / `renew` 续费同步 / `transfer` 过户改归属；
- `instance_status`：0 待开通 / 1 运行中 / 2 已暂停 / 3 已过期 / 4 已终止；
- `provisioner` / `endpoint_id` 取自主机行，还没开出来的任务是空的；
- `retryable` 为 true 才显示「手动重试」，`closable` 为 true 才显示「关闭」；
- `actor_type`：`system` / `admin` / `user` / `openapi`；
- `manual_by_verb`：待人工的任务按动作分的条数（给「待人工」页签里按动作分的角标用）。`verb` 筛选不影响它，其它筛选照样生效；
- `trigger` / `trigger_label`：触发来源（见 4.5），开通任务为空；
- `channel_unavailable`：最近一次失败是「开通渠道不可用」——没发到上游，修好渠道后点重试即可；
- `upstream_called`：暂停、解除暂停、退订、变配、续费同步任务有没有真的发到过上游。为 false 说明上游一直没动过，
  可以在页面上写成「上游未执行」；
- `auto_requeued_at`：开通渠道恢复后系统自动重排这条任务的时间，没重排过为空串。不为空时请在列表上标「系统自动重排过」（见 4.5）；
- `domain_id` / `domain_name`、`region_id` / `region_name`、`route_id` / `route_name`（第三步一期加的）：任务所属实例的可用区、地域、线路，
  待人工的任务里直接显示客户选的线路，不用点进实例详情。实例没选可用区 / 没归线路时为 0 / 空串；老数据里直接选成地域（没有上级）的，
  地域就是它自己。只是展示，执行路径不看它们（开通仍按商品开通参数走）。

### 4.2 详情 `GET /api/v1/admin/provision-tasks/:id`

列表那一条，再加 `request`、`result`（已脱敏的 JSON）。

脱敏的口径：密码类的键（名字里带 pass / secret / token / key / pwd 的，比如变配规格里客户下单时填的 `root_password`，
以及落库时加密成的 `root_password_enc`）一律不返回，map、数组里嵌套的也去掉；其余配置项照常返回。
变配任务落库时就不存明文密码（和原来开通、重装一样加密或不存），这里是回显前的第二道（安全检查第 1 条）。

### 4.3 动作

| 接口 | 请求体 | 说明 |
|---|---|---|
| `POST /api/v1/admin/provision-tasks/:id/retry` | 无 | 只对失败的任务（重试中 / 待人工 / 已关闭）：次数清零、立即执行一次，之后照原来的退避策略走。已关闭的会重新打开（关闭记录清掉，备注保留）。同一实例已有开通任务在排队或执行时回 72961 |
| `PUT /api/v1/admin/provision-tasks/:id/note` | `{"note": "…"}` | 写备注（覆盖上一条），任何阶段都能写，最多 2000 字 |
| `POST /api/v1/admin/provision-tasks/:id/close` | `{"reason": "…"}` | 只对待人工的任务；原因必填（72963），最多 500 字。关闭只表示「有人处理过了」，不改任务和实例。例外：关闭**退订释放**任务，等于管理员确认已在上游手工处理了，会清掉实例的「终止失败」标记（实例列表 `provision_status=terminate_failed` 的筛选里不再出现） |

三个接口都返回操作后的任务详情（结构同 4.2）。手动重试是后台异步执行的，返回时通常还是「排队中」或「执行中」，过几秒刷新。

### 4.4 渠道不可用的开通任务

商品配了开通渠道，但渠道现在用不了时，开通任务按**失败**处理（不再直接激活实例），`last_error` 以「开通渠道不可用：」开头，后面是具体哪一种：

- `开通插件「proxmox」未启用`
- `接入点 #50「PVE-广州-02」已停用`
- `接入点 #50「…」属于插件「proxmox」，与商品的开通插件「mofang」不一致`
- `接入点 #50 不存在（可能已被删除）`
- `开通插件「…」不存在（这个版本没有带这个插件）`

照现有策略重试（1 分钟 / 5 分钟 / 15 分钟 / 1 小时，共 5 次），用尽进「待人工」。把渠道恢复后点「手动重试」即可开通。
商品本来就没有渠道（资源类型的开通渠道为空或「手工」）的，行为不变。

### 4.5 暂停、解除暂停、退订释放、变配、续费同步任务

机器开出来以后，系统替客户对上游做的这五件事，以前在开通渠道用不了时会悄悄跳过（本地显示已暂停 / 已终止 / 已升级 / 已续费，
上游什么都没动），上游报错时也大多只记日志。现在：

- **本地状态照旧先变**（欠费照常标暂停、退订照常终止、付了钱照常升配和延期），只有去上游那一步会变成任务；
- 当场先试一次。
  - 暂停、解除暂停、变配、续费同步在当场调上游之前会先落一条「执行中」的任务占位，成功后它显示为「已完成」（`result.inline=true`；
    续费同步另带 `result.renew`，见下面「续费同步」）。这样同一台机器同时来的另一个同类动作会排在它后面：
    暂停 / 解除暂停 / 变配不会乱序；两个续费同步不会各自读到同一个上游到期日、各自补期数而多续。
  - 渠道本来就不需要续费同步（自建虚拟化）时不落占位，任务页上没有这条。
  - 当场这一次调上游最多 10 分钟（和执行器跑一条任务的上限一样），超时按失败处理、转成重试任务。执行器会把「执行中」超过
    12 分钟的任务当成进程死掉、放回队列重做；当场这次一定在那之前结束，不会出现当场还在续、执行器又续一遍的情况（2.6.0.0）。
  - 退订当场成功就不留任务。
- 失败（渠道用不了、上游报错、当场调上游超时都算）就建一条任务（或者把占位改成失败），**当场那次算第 1 次失败**，
  照开通的退避（1 分钟 / 5 分钟 / 15 分钟 / 1 小时）自动重试：
  - **退订释放**最多 28 次（前 3 次之后每小时一次，约 24 小时）；
  - 其余四种 5 次（约 1.5 小时）；
  - 用尽进「待人工」，并告警；
- 渠道本来就不用做的不建任务，例如 PVE 这类自建渠道不需要续费同步。
- 同理，转售渠道没开「暂停透传」时暂停本来就不发，SSL 证书没法暂停，这两种也不建任务。

`trigger` 取值（`trigger_label` 是中文名）：

| trigger | 中文 | 来源 |
|---|---|---|
| `admin` | 管理员操作 | 后台暂停 / 恢复 / 终止 / 手工续费（手工续费会同步上游续费） |
| `customer` | 客户退订 | 客户自助退订 |
| `renew` | 客户续费 | 客户续费单付款 |
| `upgrade` | 客户升配 | 客户升配单付款 |
| `downgrade` | 降配生效 | 降配在新周期生效 |
| `admin_specs` | 管理员改配置 | 实例详情改配置并勾「同步上游」 |
| `overdue` | 欠费 | 宽限期满暂停、保留期满终止 |
| `expired` | 到期未续费 | 到期停机、保留期满终止 |
| `auto_renew` | 自动续费 | 自动续费成功：上游续一期；从欠费 / 过期停机拉回的还要解除暂停 |
| `overdue_paid` | 结清欠费 | 客户付清欠费（手工付、自动扣款、按量实时扣费）后，从欠费暂停恢复 |
| `traffic_over` | 流量超额 | 流量超额暂停 |
| `traffic_reset` | 流量月初恢复 | 月初恢复、解除限速 |
| `refund` | 退款 | 新购单全额退款后终止（退续费单、升降配单不终止） |
| `provision_term` | 新购补足期数 | 新购一次买了几期：上游开通只买一期，开通后把上游续到本地到期日 |
| `transfer` | 实例过户 | 过户以后到上游改归属（`verb=transfer`，机器开在客户自己的上游用户名下的渠道才有）。上游在改的时候状态是执行中（`polling`），同一台机器的其他动作排在后面 |
| `legacy_terminate_flag` | 历史退订失败 | 升级前留下的「退订后上游释放失败」标记，升级后由系统转成任务。打标在 7 天内的照常执行；**更老的不自动执行**，直接是「待人工」（`result.stale_legacy_flag=true`，`last_error` 写明原因），请到上游核对后点重试或关闭 |

**同一台机器上的几条任务不会互相打架**，被系统作废的任务状态是「已取消」（`stage=cancelled`），`last_error` 写明原因，前端原样显示即可：

| `last_error` 开头 | 什么情况 |
|---|---|
| `本地已不是暂停 / 过期状态…，不再下发暂停` | 暂停排着队时客户付清了，本地已恢复运行 |
| `本地已不是运行中…，不再下发解除暂停` | 解除暂停排着队时实例又被停了 |
| `与之后的「解除暂停」抵消…` | 暂停一直没发到上游，客户又付清了：两条都不用做（反过来同理） |
| `被之后的「…」取代` | 暂停发到过上游（报错了），之后来了解除暂停：以新的为准 |
| `已并入变配任务 #N` | 一台机器有多次变配没做完：合并成最新那一条（同一项以新的为准），`result.merged_into` 是并入的任务 |
| `被之后的变配任务 #N 取代…` | 这条变配当时正在执行（没法合并），之后又来了新变配；它失败重试时发现有更新的变配，作废自己（新的那条排队时已带上它的规格），`result.superseded_by` 是新任务 |

另外：
- 同一台机器同一时刻只执行一条任务；
- 在办的同一动作再来一次时不会新建，而是让原来那条马上再试（暂停、解除暂停、退订）；变配是合并成一条（见上表）；
  续费同步是在后面再排一条，执行时重读本地和上游的到期日，前一条已经续够的就不再续；
- 退订任务已有一条没做完的，不会再建第二条。

**管理员怎么处理待人工的这几种任务**：
- 修好渠道（启用插件 / 接入点，或者在实例详情把主机行改到新的接入点）后点「手动重试」；
- 或者去上游手工做完以后点「关闭」，原因写明，例如「已在上游手工删除」。
  - 续费同步在上游手工续费后请关闭（不关也不会重复续：重试时先读上游到期日，够了就不续；关掉免得一直挂在待人工里）；
  - 退订任务关闭会清掉实例的「终止失败」标记（见 4.3）。

告警文案里会带任务号。续费同步的告警另带「本地续费前的到期日」：上游多半同一天到期，这就是最后期限。

**续费同步：先看上游到期日，不够才续**（会花上游余额）：
- 转售渠道（魔方 V10、魔方老财务、通用上游）的实例，在以下三种情况下都会去上游同步续费：
  - 客户续费单付款；
  - 自动续费成功；
  - 管理员手工续费。
- 同步时先读上游这台机器的到期时间，跟本地续费后的到期时间比：
  - 上游已经不早于本地：不续（运营在上游开了自动续费也不会被续两次）；
  - 上游只比本地早一点点：也算够了，不续（上游一期很短时余量不超过半期）。余量按上游到期时间的精度分两档：
    - 魔方 V10、老财务：到期时间是 Unix 秒（老财务 #40 在一个对接站点上实测，带时分秒；上游开通在本地付款之后，一般比本地晚几分钟到半小时），
      余量 **1 小时**。上游比本地早 1 小时以上就当成真的不够，再续一期，不让上游比本地早停；
    - 通用上游：到期时间是字符串，可能只给日期（按当天 0 点算，上游最早可能停机的时刻）、可能不带时区，读出来常常比真实早几个小时，
      余量 **1 天**，不留这么多每台机器第一次同步都会多续一整期。代价是上游最多可能比本地早到期 1 天。
      前提是通用上游接入点的「上游时区」（`upstream_timezone`，默认东八区）和上游服务器一致：上游跑在 UTC（比如 Docker 容器没设时区）
      时要选 UTC，否则东八区 0–8 点到期的机器第一次同步会多续一期。老财务的到期日是 Unix 秒，不受这一项影响，不用核对；
  - 不够才续，只续差的那几期：
    - 魔方 V10、老财务每次只能续一期，就一期一期续，**每续一期重读一次上游到期日，够了就停**。不按「一期多长」推算好
      再一口气续完——V10 价目里的时长按上游当前到期时间的日历计算，只是下一期的长度（过期或暂停后从当前时间起算），
      往后几期长短会变，推算可能多续一整期，续到一半失败后重试也可能白多续；
    - 通用上游一次下单带期数，续完重读一次到期日核对，对不上转待人工（见下）。
  - 上游如果真按固定天数算一期（月 30 天、季 90 天、年 365 天；V10 按日历，不是这种），要盖住本地的自然月 / 季 / 年，总得比本地多续一点：
    20 年里月付多 4 期、季付多 2 期、年付多 1 期（第一次分别在头一年、头一年、第 6 年左右），任何时候上游最多领先不到一期。
    这是固定天数盖不满日历的必要开销。上游按日历续的不会多续。
- 任务重试时也是先读再续：续到一半失败、付款成功但回包丢了，都只补剩下的，不会重复续。
  自动重试、管理员点「手动重试」、进程重启后接着做，走的都是这一条路（执行时重读本地到期日，再读上游到期日）。
- 任务详情的 `result.renew` 记着 `upstream_before`（上游原到期时间）、`periods`（这次续了几期，0 = 不用续）、
  `upstream_after`（续完重读到的上游新到期时间）、`no_expiry`（上游不按到期管）。
- 连着续好几期要好一会儿，每次在上游下单之前重看一眼本地，中途变了的停下不再买。这时 `result.renew` 另带 `stopped_at`（停在第几期，
  前面的 `periods` 期已经续上）和 `stop_reason`（为什么），任务这样算：
  - 机器已经终止：任务作废（`cancelled`），不告警；
  - 本地到期日改早了、上游已经够到新的到期日：算完成；还不够：转「待人工」；
  - 机器换了客户（过户）、换了开通渠道或上游机器：转「待人工」。
  - 转「待人工」的不自动接着买；看过以后点「手动重试」，按本地现在的到期日只补差的期数。
- 下面几种直接转「待人工」并告警，不自动重试、也不盲续：
  - 读到期日的接口通，但没有到期日字段，或格式认不出；
  - 读到的上游到期日比本地新到期还晚 36 个月以上：上游正当领先最多一期上游周期（最长三年），再远多半是单位、格式读错了
    （毫秒当成秒是几万年以后），不能当成「上游已经够了」悄悄不续。运营真在上游一次预付了三年以上的，每次续费都会转一条，关掉即可；
  - 上游到期比本地这次续费前的到期还早 12 个月以上（多半是到期日读错了，或者上游早就停了）。
    上限按时间算：允许在上游续的时长 = 本地这次续的时长 + 12 个月，上游按月、本地年付 / 两年付、一次续几年都照常自动续；
  - 一次要在上游续超过 60 期（上游一期很短，比如按小时、按天，而本地一次续很长；魔方 V10 / 老财务每期要单独下单）；
  - 在上游续了一期，重读到期日却没往后走：先隔一两秒再读几次（上游开了消息队列时续费是后台异步处理的，付完款马上读
    常常还是旧值），一次续费同步里合计最多等 10 秒，仍没变才转待人工（付款没生效，或者上游迟迟不更新到期日，接着续会白续）；
    或者续到「预计期数 + 1」还不够（上游一期比价目短）；通用上游续完重读（同样会等），到期日没变或者还不够。
  - 续完一期后重读到期日失败（网络）：停下，不接着续，按普通失败退避重试（重试时先读再续，不会重复续）。
  请到上游核对后手工处理、关闭任务，或者修好再点重试。
- 读到期日的调用本身失败（网络、鉴权）按普通失败退避重试。
- 自建渠道（PVE、魔方云等）不需要续费同步，不建任务。

**渠道恢复后自动重排**：
- 系统每 10 分钟看一遍待人工任务，满足以下全部条件的，在渠道又能用了（插件已启用、接入点存在且已启用、插件一致）时
  自动重排一次（次数清零、放回队列，由执行器一分钟内按批取走、一条一条执行），`auto_requeued_at` 记下时间：
  - 最近一次失败是「开通渠道不可用」；
  - 7 天内转的待人工；
  - 没被关闭；
  - 一次都没发到过上游（`upstream_called` 为 false）。发到过的（前几次上游报错或超时，动作可能已经生效）
    留在待人工，要人到上游核对后再点「手动重试」或「关闭」；
- 适用于**开通、暂停、解除暂停、退订、变配、过户改归属**。
  - 每条任务最多自动重排一次，再失败就只能手动重试。
  - **续费同步不自动重排**（主人定）：续费会花上游余额，渠道恢复以后要人看过再点「手动重试」。
    手动重试时先读上游到期日：管理员已经在上游手工续够的不会再续，不够的只补差的期数，不会多花一期。
  - 管理员已经在上游手工处理的，请及时点「关闭」，关闭了的不会被自动重排。
- 候选很多时（一个渠道长期坏着攒了几千条）一轮最多看 5000 条，下一轮从停下的地方接着看，看到底再从头，
  别的渠道恢复后的任务不会因为排在后面一直轮不到。
- 后台「计费任务」列表里有这条任务（`provision_task_requeue`「渠道恢复后重排任务」），修好渠道后可以点补跑，不用等 10 分钟。

**上游要处理的事发运营提醒**（通知设置里能看到这三个事件，分类「运营提醒」；邮件发到客服邮箱，钉钉 / 企微 / Webhook 启用了就推，通知记录留底，不发给客户）：

| 事件 | 名称 | 什么时候发 | 什么时候再发 |
|---|---|---|---|
| `upstream.expires_first` | 上游先到期 | 每天 09:30：上游 7 天内到期或已经到期、本地还没到期 | 同一台处理好（续上了、退订了）之前不再发 |
| `upstream.term_failed` | 上游期数没补够 | 「新购补足期数」的任务转了待人工（还在自动重试的不发） | 点了「手动重试」又失败 |
| `upstream.transfer_failed` | 过户后上游归属没改成 | 「过户改归属」的任务转了待人工 | 点了「手动重试」、或者渠道恢复后系统自动重排，又失败 |

- 同一轮的合成一条，最多列 20 台。后两种随上面的重排任务每 10 分钟看一次，同一种一小时最多一条，中间失败的攒到下一条；已经关闭的任务不发。
- 变量：`count`（台数）、`detail`（机器清单，一台一行）。

### 4.6 后台操作的 `notice`（暂停 / 恢复 / 终止 / 手工续费）

下面四个原接口，本地已经生效但上游没当场同步上时，响应 `data` 里在原字段旁边多一个 `notice`，接口仍然回成功：

- `POST /api/v1/admin/service-instances/:id/suspend`
- `POST /api/v1/admin/service-instances/:id/unsuspend`
- `POST /api/v1/admin/service-instances/:id/terminate`
- `POST /api/v1/admin/service-instances/:id/renew`

上游当场同步成功、或者本来不用做时，没有 `notice` 字段，和以前一样。手工续费时，已过期的实例还会解除暂停。

手工续费防重复提交（2.6.0.2）：

- 请求体可以多带一个可选字段 `expected_expire_at`：打开续费弹窗时实例接口给的 `expire_at`，原样传回来
  （`"2006-01-02 15:04:05"`；也认 RFC 3339，带时区）。后端和库里当前的到期日按秒比较，不一致就拒绝，
  错误码 60528「这台机器的到期日已经变了（可能刚刚已经续过），请刷新看清楚再决定要不要续」。不带这个字段照旧续。
  写法认不出（不是字符串、不是上面两种格式）按参数错误拒绝。
- 同一台机器上一次手工续费还没做完（本地已续、正在同步上游）时再提交，错误码 60527。
- 两种拒绝都没有续，前端原样显示 `message` 并刷新这台实例即可，不要按错误码写死文案。

转售渠道的实例手工续费时同时会去上游续费；解除暂停、续费两件事里有没同步上的就带 `notice`（都没同步上时以续费那条为准）。

```json
{
  "code": 0, "msg": "",
  "notice": {
    "remote_sync": "retrying",
    "task_id": 123,
    "verb": "suspend", "verb_label": "暂停",
    "reason": "开通渠道不可用：接入点 #2「魔方云-香港」已停用"
  }
}
```

- `remote_sync`：
  - `retrying`：当场试了，失败了，已转后台任务自动重试，`reason` 是失败原因；
  - `queued`：这台机器上还有同类任务没做完，这次排在它后面，`reason` 为空。
- 建议提示：「本地已暂停；上游没同步上（{reason}），已转后台任务 #{task_id} 自动重试」，任务号链到开通任务详情。

实例详情的「改配置并同步上游」（`POST /api/v1/admin/service-instances/:id/change-specs`，勾了 `sync_remote`）本来就返回任务号，不变；只是现在多次改配置会合并成一条（见 4.5）。

### 4.7 客户端实例的 `sync_pending`（「同步中」标记，2.6.0.0 客户控制台接）

`GET /api/v1/service-instances/:id` 的 `data` 在原字段旁边多一个 `sync_pending`；
2.6.0.0 起客户端实例列表 `GET /api/v1/service-instances` 的 `data.list[]` 每一项也带同样的 `sync_pending`（整页一次查）：

- 实例有没做完的**解除暂停**（且本地是运行中）、**变配**或**过户改归属**任务时，是 `{"verb": "unsuspend" | "changeplan" | "transfer", "verb_label": "解除暂停" | "变配" | "过户", "since": "2026-12-03T10:00:00+08:00"}`；
- 没有时是 `null`。
- 暂停、退订、续费同步不给客户看。
- 代理商的开放接口 `GET /api/open/v1/instances[/:id]` 复用这组 handler，同样带。

客户控制台：列表里显示小标签「同步中」，详情在状态旁边显示；提示「正在恢复 / 配置变更同步中，若长时间未完成请联系客服」。

### 4.8 暂停原因 `suspend_reason`（给客户和代理商看）

实例信息（`ServiceInstanceInfo`）多一个 `suspend_reason`：客户端实例详情、列表（`GET /api/v1/service-instances[/:id]`）、
管理端实例详情、列表都带。

代理商用的开放接口 `GET /api/open/v1/instances[/:id]` 复用客户端那组 handler，同样带（开发者文档的 Instance 对象已写）。

- 只有 `status = 2`（已暂停）时有值，其余状态是空串，前端「有值就显示」即可。
- 内容是给客户看的话，可以原样显示；管理员内部备注（`remark`，即 `admin_notes`）照旧只在管理端返回，客户端是空串。
- 取值：

| 暂停是怎么来的 | `suspend_reason` |
|---|---|
| 账单逾期过了宽限期（计费引擎） | 账单逾期未付，实例已暂停。付清欠费账单后会自动恢复 |
| 本月流量超出配额、超额动作是暂停 | 本月流量已超出配额，实例已暂停，下月初自动恢复 |
| 管理员在后台暂停，填了「给客户看的说明」 | 管理员填的那段话 |
| 管理员在后台暂停，没填说明（或用通用编辑把状态改成已暂停） | 管理员已暂停这台实例，请联系客服 |
| 本功能上线前就暂停的实例（没记原因） | 欠费暂停的按上面欠费那句；其余是「实例已暂停，请联系客服了解原因」 |

商业版另有两种：下游对接系统（魔方兼容接口）请求暂停的是「你的对接系统请求暂停了这台实例」（下游带了原因时后面接「：原因」）；
数据迁移时就是暂停状态的是「实例迁移过来时就是暂停状态，请联系客服」（不用老系统里的暂停原因原文，那可能是管理员写的内部说明）。

- 存在实例的 `extra.suspension`（`{"code": "原因分类，如 overdue / traffic_over / admin", "text": "管理员填的说明（可选）", "at": "…"}`），
  不加列。解除暂停（后台恢复、结清欠费自动恢复、自动续费成功恢复、流量月初恢复、通用编辑改回别的状态）时一起清掉；
  暂停中的实例到期变成「已过期」时也清掉（客户看到的是「已过期」）；但管理员暂停（`code=admin`）的留着，
  客户之后自己续费只延长到期、回到「已暂停」，不解封、不去上游解除暂停（后台手工续费照旧回到运行中）。

**后台暂停** `POST /api/v1/admin/service-instances/:id/suspend` 请求体多一个选填字段：

```json
{ "reason": "管理员内部备注（写进 admin_notes，只在后台看到）", "customer_reason": "给客户看的说明（选填，最多 200 字）" }
```

- `customer_reason` 去掉首尾空白后超过 200 字回 `10003`（请求参数错误），不暂停；不传或空串，客户看到「管理员已暂停这台实例，请联系客服」。
- `reason` 去首尾空白后写进管理员备注（会覆盖原来的备注），不给客户看；不传、空串或全是空白都当没传，原来的备注不动。

**暂停以后改「给客户看的说明」** `PUT /api/v1/admin/service-instances/:id/suspend-reason`：

```json
{ "customer_reason": "机房网络割接，暂停到今晚 22 点" }
```

- 只在已暂停（status=2）时可用；只改说明：不碰上游（不会开机再停机）、不改状态、不动管理员内部备注，原因分类和暂停时间照旧。
- `customer_reason` 必须带：去首尾空白后最多 200 字；**空串 = 去掉说明、恢复默认文案**（按暂停的原因分类，管理员暂停的是「管理员已暂停这台实例，请联系客服」，
  欠费暂停的是欠费那句）。本功能上线前就暂停、没记原因的实例，这次会补一份记录（欠费暂停的按欠费归类）。
- 权限和「暂停」同一个权限点 `admin:service-instances::suspend:post`（能暂停就能改说明，角色里不多一项）。
- 记进实例操作日志（动作 `suspend-reason.update`「修改暂停说明」，参数里带新说明）。
- 成功回 `data: {"suspend_reason": "客户现在看到的说明"}`。

| code | 什么时候 |
|---|---|
| `60501` | 实例不存在 |
| `60524` | 实例没在暂停中（含改的同时刚好被解除暂停） |
| `10003` | 没带 `customer_reason`、请求体不是 JSON，或去首尾空白后超过 200 字 |
| `60503` | 写库失败 |

### 4.9 上游到期（2.6.0.0，后台实例列表 / 详情）

转售上游那台机器的到期时间。以前只在实例详情「渠道专属信息」里看得到魔方 V10 的 `host.due_time`，还得先点「拉取信息」；
老魔方财务的 `nextduedate` 只在原始数据里，Smart 对接 Smart 的根本不显示。现在实例上记下「最近一次读到的上游到期 + 读取时间」，
管理端实例列表、详情（`GET /api/v1/admin/service-instances[/:id]`）的 `ServiceInstanceInfo` 多 5 个字段：

| 字段 | 类型 | 说明 |
|---|---|---|
| `upstream_expire_at` | string | 最近一次读到的上游到期时间（`YYYY-MM-DD HH:mm:ss`，服务器时区）。空串 = 没有上游 / 还没读到过 / 上游不按到期管 |
| `upstream_expire_read_at` | string | 最近一次读到的时间（页面写「读取于 …」）；没读到过为空串 |
| `upstream_expire_source` | string | 从哪读到的：`renew_sync` 续费同步前读 / `pull` 拉取信息、打开详情自动刷新、定时主机同步 / `provision` 开通回来带的 / `status` 查远端状态带的 |
| `upstream_no_expiry` | bool | 上游明确不按到期管（一次性 / 免费 / 后付费），这时 `upstream_expire_at` 为空 |
| `upstream_first` | bool | **上游先到期**（标红）：读到过上游到期、实例没终止（`status != 4`）、本地到期比上游晚 1 分钟以上（1 分钟只盖秒级取整） |

- 客户端实例接口、开放接口不填这几个字段（恒为空串 / false），客户看不到上游信息。
- 什么时候更新（前端不用调新接口）：续费同步（手工续费、自动续费、客户续费）先读上游到期日时；「拉取信息」
  `POST /api/v1/admin/service-instances/:id/sync`、打开详情的自动刷新、每 30 分钟的定时主机同步；开通 / 开通进度查询回来带了的；
  查远端状态带了的。「拉取信息」的返回值不变，拿新的上游到期要重新取一次实例详情。
- 这次没读到（字段缺失、格式认不出、上游时区配置认不出、调用失败）不动原来的记录，读取时间也不变——页面上「读取于」很久以前，就说明最近读不到。
- 三种上游：魔方 V10 读主机详情的 `due_time`（Unix 秒）；老魔方财务读 `host_data.nextduedate`（Unix 秒带时分秒，不看「上游时区」；
  万一是日期字符串按接入点的「上游时区」解析，纯日期按当天 0 点）；Smart 对接 Smart 读 `GET /instances/:id` 的 `expire_at`
  （不带时区按接入点的「上游时区」解析）。和续费同步「先看上游到期日」是同一套解析。

**筛「上游先到期」**：`GET /api/v1/admin/service-instances?upstream_first=true`（`true` / `1`；不传或 `false` 不筛），口径同 `upstream_first` 字段，
可以和其它条件叠加。

存在新表 `service_instance_upstream_expiry`（1:1 实例：`expires_at`、`no_expiry`、`source`、`read_at`），不给 `service_instances` 加列；
换回旧版本时旧版本不认识这张表，直接忽略。

### 4.10 后台实例列表的筛选（2.6.0.0）

`GET /api/v1/admin/service-instances` 的筛选条件现在**全部 AND 叠加**。以前按「带没带 IP 类筛选 / 带没带线路」分三条路查：
带了 `ip` / `external_id` / `provisioner` / `provision_status` 时 `product_id`、`name`、`instance_no`、`route_id` 被悄悄丢掉，
带了线路时不认 IP 类筛选。

| 参数 | 说明 |
|---|---|
| `product_id` | 按商品筛（商品列表「在用」数字链过来用这个名字）。响应多一个 `filter_product_name`：这个商品的名字（已删除的商品也给），给页面上的筛选标签用；没带或商品不存在为空串 |
| `user_id` | 按用户 ID 筛（反查租户）；负数、没有这个用户、和 `tenant_id` 指向不同租户都返回空列表，不退回全量 |
| `billing_type` | 以前是死参数，现在生效：1 包周期 / 2 按量 / 3 一次性；认不出的值返回空列表 |
| `upstream_first` | 见 4.9 |
| 其余 | `tenant_id`、`status`、`name`、`instance_no`、`route_id`、`ip`、`external_id`、`provisioner`、`provision_status` 含义不变 |

列表每行已有 `user_id`、`username`、`tenant_id`、`tenant_name`：「租户」列名字下面的「ID n」用 `user_id`。
订单列表 `GET /api/v1/admin/orders` 也已经带这几个字段、也能按 `user_id` 筛（口径同上），这次没有改动。

## 5. 权限点

全部已写进权限点种子（启动时自动补进库），在角色管理里勾选。新权限点不会自动授给已有的非超管角色。

| 权限点 | 接口 |
|---|---|
| `admin:provisioner-endpoints:test:post` | 测试未保存的配置 |
| `admin:provisioner-endpoints:test-all:post` | 全部测试连接 |
| `admin:provisioner-endpoints::test:post` | 测试连接 |
| `admin:provisioner-endpoints::impact:get` | 影响面 |
| `admin:provisioner-endpoints::upstream-locations:get` | 上游位置候选 |
| `admin:regions:get` / `admin:regions:post` / `admin:regions::put` / `admin:regions::delete` | 地域 查看 / 新建 / 修改 / 删除 |
| `admin:zones:get` / `admin:zones:post` / `admin:zones::get` / `admin:zones::put` / `admin:zones::delete` | 可用区 列表 / 新建 / 详情 / 修改 / 删除 |
| `admin:os-images:get` | 镜像列表 |
| `admin:os-images:upstream:get` | 查看接入点上游镜像 |
| `admin:os-images:import:post` | 从接入点导入 |
| `admin:os-images::put` / `admin:os-images::visibility:put` | 修改镜像 / 显示隐藏 |
| `admin:os-image-categories:get` / `:post` / `::put` / `::visibility:put` | 系统类别 列表 / 新建 / 修改 / 显示隐藏 |
| `admin:provision-tasks:get` / `admin:provision-tasks::get` | 开通任务 列表 / 详情 |
| `admin:provision-tasks::retry:post` | 手动重试 |
| `admin:provision-tasks::note:put` | 备注 |
| `admin:provision-tasks::close:post` | 关闭 |

接入点列表、增删改沿用原来的 `admin:provisioner-endpoints:get / :post / ::put / ::delete`。

## 6. 错误码（72900–72979）

| code | 文案 | 出现在 |
|---|---|---|
| 72900 | 请求参数不对 | 各处（如测试连接时接口地址被出站校验拒绝，原因接在文案后） |
| 72910 | 接入点不存在 | 接入点相关 |
| 72911 | 该类型的接入点不支持探测 | （保留；测试连接用 `supported=false` 表达，不报错） |
| 72912 | 插件不存在，或不是开通插件 | 测试未保存的配置、候选、导入 |
| 72913 | 该类型的接入点不支持从上游拉取位置，请手工填写 | 候选接口传了不是位置参数的 `key` |
| 72914 | 调用上游失败 | 候选、导入、预览；原因接在文案后 |
| 72915 | 该类型的接入点不支持按接入点导入镜像 | 导入、预览 |
| 72916 | 接入点的地址等配置改了，请重新填写密钥 | 测试未保存的配置：带了 `endpoint_id`、改了非密钥项、密钥还传 `******`；**保存接入点**（`PUT …/provisioner-endpoints/:id`）时同样：改了非密钥项、密钥传 `******` 或没传。前端清空密钥框、提示重新填写 |
| 72920 | 所选可用区要求先完成实名认证… | 客户下单；代客下单的 `notice.code` |
| 72933 | 本站要求先完成实名认证才能下单… | 全站「强制实名」打开时，客户下单没选可用区、购物车结算；代客下单的 `notice.code` |
| 72934 | 该商品要求先完成实名认证才能购买… | 商品「实名要求」设成必须实名（2.6.0.0，商业版）：客户下单、购物车结算；代客下单的 `notice.code` |
| 72935 | 商品实名要求只能是跟随全站、必须实名、不需要 | 保存商品「实名要求」（2.6.0.0，商业版） |
| 72921 | 可用区不存在 | |
| 72922 | 地域不存在 | |
| 72923 | 请填写名称 | 地域、可用区、镜像、类别 |
| 72924 | 编码已被使用，请换一个 | 地域、可用区 |
| 72925 | 保存失败 | |
| 72926 | 地域下还有可用区… | 删地域 |
| 72927 | 可用区还有在用实例、子级或资源池，不能删除 | 删地域 / 可用区 |
| 72928 | 前台状态只能是显示、售罄、隐藏 | |
| 72929 | 实名、备案、IP 白名单只能选跟随全局、开、关 | |
| 72930 | 绑定的接入点不存在 | |
| 72931 | 上游位置不完整… / 「xx」不是这个接入点的可用区位置参数 | |
| 72932 | 最长购买年限要在 0 到 10 年之间 | |
| 72940 | 镜像不存在 | |
| 72941 | 系统类别不存在 | |
| 72942 | 已有同名的系统类别 | |
| 72943 | 保存失败 | 镜像、类别 |
| 72944 | 开放的可用区里有不存在的可用区 | |
| 72945 | （保留） | |
| 72946 | 默认系统盘要在 1 到 10240 GB 之间 | 导入、修改镜像 |
| 72960 | 开通任务不存在 | |
| 72961 | 只有失败的任务可以手动重试 | |
| 72962 | 只有待人工处理的任务可以关闭 | |
| 72963 | 请填写关闭原因 | |
| 72964 | 保存失败 | 开通任务 |

## 7. 给第三步留的口子

- 可用区的上游位置 `upstream_params` 的键就是插件商品开通参数的键（魔方云 `region` / `node`、PVE `node` / `storage`），
  第三步开通时按键合并进开通参数；线路级的键（PVE `bridge`、PVE Cloud `ip_pool`）留给线路。
- 镜像对可用区的开放关系已经在（`zone_id` 筛选），选购页按可用区过滤镜像可以直接用。
- 订单项快照里的 `_domain_id` 就是可用区 ID；第三步一期加了 `_route_id`（线路见 `docs/route-frontend-api.md`）。

## 8. 源码位置

| 内容 | 位置 |
|---|---|
| 路由注册、版本判断 | `internal/app/delivery_module.go`、`pkg/edition/delivery.go` |
| 接口 | `biz/handler/delivery/delivery.go`；接入点列表 `biz/handler/provendpoint/endpoint.go` |
| 业务 | `biz/service/delivery_service/`；合规规则 `biz/service/zone_policy/`；下单检查 `biz/service/order_service/zone_realname.go` |
| 插件能力 | `pkg/plugin/delivery.go`（探测、镜像目录）、`pkg/plugin/plugin.go`（`ConfigField.Placement`）、`plugins/provisioner/*_delivery.go` |
| 表 | `biz/model/entity/delivery.entity.go`；回滚 `docs/delivery_rollback.sql` |
| 权限点 | `tools/seed/seedmenu/zz_delivery.go` |
| 渠道不可用 | `internal/globals/plugin_store.go`（`ProvisionerForEndpoint`）、`biz/service/service_instance_service/provisioner_apply.go` |
| 上游到期、列表筛选（4.9–4.10） | `biz/service/service_instance_service/upstream_expiry.go`（记录、口径、补字段）、`admin_instance_query.go`（列表 SQL）；插件侧 `pkg/plugin/upstream_expiry.go`；表 `biz/model/entity/service_instance_upstream_expiry.entity.go` |
| 生命周期同步（4.5–4.7） | `biz/service/service_instance_service/lifecycle_sync.go`（统一入口、排队规则、notice、sync_pending）、`provision_task.go`（执行器）、`biz/handler/service_instance/sync_notice.go` |
