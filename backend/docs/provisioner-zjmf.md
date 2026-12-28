# 从魔方进货：`zjmf`（v10 上游）与 `mofang_finance`（老财务上游）两个 provisioner 插件

> 2026-09-01 起。目标：本平台作为别人魔方系统的代理商，客户在这里下单 → 自动在上游魔方下单、余额支付、开通；
> 续费 / 退订同步上游；上游主机的 IP / 密码 / 状态回到我们的实例控制台。
> 协议依据：`docs/interop-zjmf-protocol.md`（按 ZJMF-CBAP 源码逐条核过）。老财务闭源，走的是
> v10 下游代码里对接老财务上游的 `finance` 分支——那就是老财务之间「无限代理」的协议。

## 0. 为什么是两个插件、一个助手

| | `zjmf` | `mofang_finance` |
|---|---|---|
| 上游 | 魔方业务管理系统 v10（10.4.x / 10.7.x） | 老魔方财务 3.x |
| 登录 | `POST {base}/api/v1/auth` → `data.jwt` | `POST {base}/zjmf_api_login` → 顶层 `jwt` |
| 成功码 | `status: 200` | 支付类接口 `status: 1001` |
| 开通序列 | `DELETE cart` → `POST cart` → `cart/settle` → `pay` | `cart/clear` → `cart/add_to_shop` → `cart/settle` → `apply_credit`（→ `apply_credit_limit`） |
| 主机信息 | `host/{id}` + `host/{id}/ip`（+ `mf_cloud/{id}` 拿密码/电源态） | `host/header?host_id=` |
| 退订 | `POST /console/v1/refund`（退款申请） | `POST /host/cancel` |
| 续费 | `host/{id}/renew` → Unpaid 时 `credit` → `pay` | `host/renew` → `apply_credit` |

共用 `plugins/provisioner/mfapi`：JWT 缓存 2 小时、JSON `status` 401/405 重登一次并重放、
表单编码（PHP 方括号嵌套）、HTTP 必须 200、同一请求体 3 秒内不重放（v10 有防重中间件）。

两个插件都在 `plugins/provisioner` 包里 `init()` 自注册，**不需要改任何注册文件**。

## 1. 接入点配置（渠道级，`provisioner_endpoints`）

### `zjmf`

| 键 | 说明 |
|---|---|
| `base_url` | 上游根地址，如 `https://v10.example.com`。**注意**：路径固定为 `{base}/api/v1/auth` 与 `{base}/console/v1/*`，上游站点前面若有把 `/api/` 转走的 nginx 规则要先去掉 |
| `username` | 我们在上游注册的客户登录名（邮箱 / 手机号） |
| `api_token` | 上游用户端「API」里创建密钥得到的 token（不是登录密码；只展示一次） |
| `downstream_url` | 可选。填 `https://本站域名/zjmf/downstream`：上游开通 / 暂停 / 续费 / 退订后会往 `{downstream_url}/console/v1/upstream/sync` 推一条状态，本站收到后**立刻拉一次主机信息**（不解密报文、只当信号，见 `biz/handler/zjmfcompat/downstream.go`）。留空则只靠平台定时轮询（30 分钟）与「拉取信息」 |
| `suspend_passthrough` | `0`（默认）本地欠费停机不通知上游；`1` 透传 `host/{id}/module/suspend|unsuspend` |
| `upstream_module` | 可选，接入点级默认值；一般在商品参数里配（见下） |

### `mofang_finance`

| 键 | 说明 |
|---|---|
| `base_url` | 上游根地址；登录路径固定 `{base}/zjmf_api_login` |
| `username` | 上游客户登录名 |
| `api_password` | 上游客户的「魔方财务 API 密码」（客户资料里开启 API 后设置） |
| `downstream_url` | 可选。填 `https://本站域名/zjmf/downstream`：上游往 `{url}/api/host/sync` 回推时本站校验 token 后立刻拉一次主机信息 |
| `suspend_passthrough` | 同上；透传走 `POST /provision/default {id, func, reason, is_api:1}` |
| `upstream_timezone` | 可选，「上游时区」，默认 `+08:00`（东八区）。老财务的到期日 `nextduedate` 是 **Unix 秒**（#40 在一个对接站点上实测，带时分秒；官方 V10 对接老财务、本仓库的迁移代码也都按整数用），没有时区问题，**续费同步不受这一项影响，升级后不用逐个核对**。这一项只用来解析监控图的时间（上游给的是不带时区的字符串），以及万一上游返回日期字符串时的到期日（兼容：纯日期按当天 0 点，这时才要和上游服务器的时区一致）。下拉里是固定的 UTC 偏移，不依赖主机的时区库；直接写进配置的值认不出、而到期日又是日期字符串时，续费同步转待人工、不按默认时区续 |

多家上游各建一个接入点；商品的 `provision_params.endpoint_id` 决定用哪家（既有机制）。

通用上游（`upstream`，对接另一个本平台）的接入点同样有可选的 `upstream_timezone`：上游开放 API 的 `expire_at` 是
`2006-01-02 15:04:05`、不带时区，按上游服务器进程的时区格式化；上游跑在 UTC 容器里时选 `+00:00`。魔方 V10 不需要：
它给的到期时间、监控图时间都是 Unix 秒。

## 2. 商品参数（`products.provision_params`）

### `zjmf`

| 键 | 说明 |
|---|---|
| `upstream_product_id` | 上游商品 id。后台下拉从 `GET {base}/api/v1/product`（无鉴权）拉取 |
| `upstream_module` | 上游承接模块：`auto`（默认，按 `GET api/v1/product/{id}/resource` 探测，结果进程内缓存）/ `mf_cloud` / `mf_dcim` / `idcsmart_common`。决定下单周期字段、机器操作路径与变配接口——以前三处各有各的默认值，魔方云主机的变配会打到通用产品的接口上 |
| `config_options` | JSON 对象，随下单提交的固定 `config_options`（客户选的规格按 `spec_map` 并入）。**计费周期不用写**：插件按客户在本站选的周期自动给——魔方云 / 物理机补 `duration_id`（优先「跟随上游」导入时记在计价方案上的上游周期 id，否则调 `product/{pid}/re<模块>/duration` 按时长匹配，匹配不到报错）和 `network_type=normal`（4.2 起必填）；通用产品补 `cycle`（monthly / quarterly / semiannually / annually）。手填了 `duration_id` / `cycle` 则以手填为准（所有周期都买同一个上游周期，一般不要这么配） |
| `spec_map` | JSON：本地规格 code → 上游 `config_options` 键。客户在购买页选的规格按此并入，如 `{"cpu":"cpu","memory_gb":"memory","os":"image_id"}`。未映射的规格不透传 |
| `self_defined_field` | JSON：上游商品自定义字段值，键是上游字段 id |
| `renew_cycle` | 可选。续费时固定提交给上游的周期名（如 `月付`）；留空按客户续费的本地周期与上游价目表的 `duration` 秒数匹配，匹配不到**报错**（以前静默沿用当前周期：客户续一年上游只多一个月） |

#### 同步上游规格时的磁盘与内存（插件 1.0.7 起）

魔方云的内存、系统盘、数据盘在下单页（`order_page`）里有三种配置形态：`radio` 固定档位（`value`）、
`step` / `total` 区间（`min_value` / `max_value` / `step`，`value` 恒为 0）。三项都按同一套规则同步：
固定档位 → 下拉，区间 → 数字输入（带分段，跟随上游算价按段采样）。1.0.7 以前只有数据盘认区间，
上游按区间配的系统盘同步下来是一排「0GB」。

- **磁盘类型**：磁盘行可配 `other_config.disk_type`（SSD 之类）。上游下单 / 算价时 `system_disk[disk_type]`、
  `data_disk[i][disk_type]` 不传就按空串匹配，配了类型的行一行都对不上（「系统盘配置不存在」）。本地规格只有容量，
  插件下单前多读一次下单页、按容量从上游行里反查类型补上（与上游 `OptionModel::matchOption` 同口径，多种类型都装得下取第一行）；
  跟随上游算价时同样补。客户在本站选不了磁盘类型。
- **磁盘大小购买限制**（`config.disk_range_limit_switch` / `disk_range_limit`）：区间型磁盘容量必须是该值整数倍，
  同步时区间两端收进倍数、步长取倍数。
- 内存单位跟上游 `config.memory_unit`（GB / MB）。

存量商品点一次「同步上游规格」（自定价）或「同步上游」（跟随上游）即切换。

#### 自定价商品再同步时的价格

第一次「从上游同步规格」把上游档位价按成本价写成计价项；以后再同步（单个或批量「更新已导入」，规则一样）：

- 已有档位、已有数量段的价一个不动，运营停用的规格和档位也还是停用；
- 上游新增的档位、放大的数量范围按上游成本价补上，结果里逐条列出（`cost_priced` 和 `warnings`），要到计价页改成自己的售价；
- 上游放宽了下限的，前面多出来的一段也补成本价。最后一段没有上界的（V10 都是这样），上限放大时拿成本价比：
  插件自己写的、上游更贵的，从「原上限 + 1」切一段补成本价；站长自己写的不动，低于成本的点名（`below_cost`）；
- 有启用的方案定不了价（上游没有它的计费周期、缺汇率、这次报价没读到或没拿全）时，新规格、新档位先不加，范围先不放大，
  结果里点名是哪个方案、要填的起止数量（`held`）。给它补上那一档的价，或停用这个方案，再同步一次即放开；
  没读到价的（`retry`）上游恢复后再同步一次就会补上。扣下以后新旧范围不重叠的，整个不保存并说明；
- 同一项在一个方案里写重了的，收成一条，留站长改过的那条；分不出来的只点名、不动（`duplicates`）；
- 例外是旧口径的价（规格从下拉改成数量、老财务插件 1.0.4 以前同步的）：和新规格对不上，只能整项重写，
  只有单个同步会做，结果里写明并列出旧价（`old_price`）；批量碰到就跳过这个商品并说明。

同步写价的事务第一句先锁商品行，再读本地规格和方案，单个、批量、跟随上游几条路同时跑也不会写重。
代码在 `biz/service/product_service/custom_price_fill.go`、`custom_price_check.go`。新购选到没有配置价格的数量
（没命中任何阶梯、兜底单价为 0）会被拒单，不再按 0 元成交；只有一种照旧按 0 元：数量排在第一段价之前、又在规格允许的范围内
（「前几个免费」的写法）。续费、升降配不受影响。

#### 高级规则（`limit_rule`，插件 1.0.8 起）

魔方云 / 物理机的「高级规则」（「CPU 为 4 核时内存只能选 4G / 8G」）在同一个下单页接口的 `data.limit_rule[]` 里，
下游调用照样返回（reserver 只改价格不动它）。插件实现 `plugin.SpecRuleSource`，同步规格时一并读出、
换成本地规格组合规则（`spec_rules` 表，`source=upstream`，结构与语义见 `pkg/specrule`）：

- 上游语义（`LimitRuleModel::checkLimitRule`）：`rule` 里的条件全部满足才命中；`result` 每个键的多项满足任一、
  各键都要满足；多条命中各自都要满足。`min` 空按 0、`max` 空 / 0 按不限，闭区间；`opt` 是 `eq` / `neq`。
  与本地规则同口径，只是把上游键换成本地规格 code：`data_center`→`data_center_id`、`image`→`image_id`（按 id）、
  `system_disk`→`system_disk_size`、`ipv4_num`→`ip_num` 一族、`bw`→`bw` 一族（按线路拆开的 `bw_l<线路id>` 都算）。
- 条件里有本地对应不上的键（目前只有流量 `flow`：流量线路没同步成规格）→ 整条丢弃；限制里对应不上的 → 只丢那一项。
  都会出现在同步结果的提示里。条件引用按线路拆开的带宽时，按每一项各展开一条（同一时刻只有选中线路那项在显示）。
- 读下单页失败时只提示、不动库里已有的上游规则（清空等于放开上游不卖的组合）。
- 购买页按规则隐藏不可选档位、自动切档；下单 / 结算 / 升降配后端再校验（`biz/service/specrules`）。
  上游自己的 `validate_settle` 也会拦，但那时客户已经在本站付了款，所以本地必须先拦。
- 老财务（`mofang_finance`）的 `cart/set_config` 里也有类似的 `links`，格式不同，暂未同步。

### `mofang_finance`

| 键 | 说明 |
|---|---|
| `upstream_pid` | 上游商品 id，下拉从 `GET {base}/api/product/list` 拉取 |
| `billingcycle` | 可选的**兜底**周期：开通与续费都按客户在本站选的周期提交（月付→`monthly`、半年付→`semiannually`、年付→`annually`…），只有本地周期在老财务里没有对应物时才用这里的值。以前它是必填且永远优先，本地卖年付上游只买一个月 |
| `configoption` | JSON：`{"<上游配置项 id>": "<子项 id 或数量>"}` |
| `spec_map` | JSON：本地规格 code → 上游配置项 id |
| `customfield` | JSON：上游自定义字段值 |
| `host_prefix` | 提交给上游的主机名 = 前缀 + 本地实例编号 |

#### 配置项类型与下单取值（插件 1.0.3 起）

老财务 `cart/set_config` 的 `option[]` 带 `option_type`，下单时 `configoption[配置项id]` 要传什么随类型而定。
照 V10 自己的老财务对接页（`reserver/mf_finance*/…/remf_finance.js`、`cart/…/goods.html`）同步成本地规格，
**本地规格的取值就是要发给上游的值**，开通 / 变配时 `applySpecMap` 原样透传：

| `option_type` | 本地规格 | 下单传 |
|----|----|----|
| 4 / 7 / 9 / 11 / 14–19（数量型：IP 数量、数据盘、带宽…） | `number`，`input_type=slider`（滑块 + 数字框），范围 `qty_minimum..qty_maximum`，步长 `max(qty_stage,1)`，默认最小值，单位 `unit`；各子项的数量区间记成 `Segments`。`qty_maximum=0` 的整项不同步（V10 同样不显示） | 数量 |
| 3（是否） | `select`：否=0 / 是=1，默认否 | 0 / 1 |
| 12（区域） | `select`，取值是子项的 `area[0].id` | 区域 id（不是子项 id） |
| 5（操作系统） | `select`，`sub` 是按系统族分组的对象，族名排序后展平 | `child[].id` |
| 20（级联） | 不支持，跳过并在同步结果里提示；必须指定时在 `configoption` 里写死末级子项 id | — |
| 其余（下拉 / 单选 / 点选） | `select` | 子项 id |

1.0.2 及以前一律同步成下拉、取值是子项 id：数量型配置项下单时把子项 id（如 `87529`）当数量发给了上游。
1.0.3 起开通 / 变配前插件会再读一次 `set_config` 核对取值——数量型不是上游范围内的数量、是否不是 0/1、
区域不是上游的区域 id——对不上就**不下单**，报「请在后台对该商品点一次同步上游」（读不到上游配置时不拦，
交给上游自己校验）。

## 2.1 「跟随上游」的价格口径（`zjmf`，插件 1.0.5 起；标准价 1.0.6 起）

魔方 v10 的 `re{mod}/duration` 接口在 `is_downstream=1` 下 `price` 恒为 0，算价结果（`config_option`）里
不带 key 的「时长」行也只是后台的「周期基础价」（通常 0），**都不是**整机价。真正的月价 = Σ默认部件价 + 周期基础价。
插件按下面的口径给 `plugin.UpstreamProduct`，服务端（`upstream_follow.go`）原样落库：

| 项 | 口径 |
|----|------|
| 周期价 `UpstreamCycle.Price` | **默认配置的整机价**：每个 select 规格取第一档（按上游顺序）、每个必填 number 规格取最小值、可选规格（数据盘 Min=0，0=不加）不计；由插件自己把第 0 轮算价结果的各部件价求和，再加「时长」行的基础价。落库为 `pricing_plans.base_price`。`DefaultConfig` 是这份配置的描述（「1核·1GB·30GB·1Mbps」），预览页展示 |
| select 档位价 | **相对默认档的差价**：该档采样价 − 默认档采样价，默认档 0；上游把更便宜的档排在后面时为负数，照实保留 |
| 必填 number 规格（带宽、附加 IP） | 差价阶梯：上游线性的落成 `[min, ∞) unit=u flat=−u·min`；分段配价的每段 flat 减去最小量处的价。差价在最小值处严格为 0（按落库后的 4 位单价、2 位固定费算） |
| 可选 number 规格（数据盘） | 保持绝对价阶梯（0 落不进阶梯 = 0 元）；第 0 轮不发这个键 |
| 条件规格（按线路的带宽 `When{line_id}`） | 默认线路的默认档进整机价；**所有线路**的档位价都减「默认线路默认档」的价（第 0 轮同一上游键的价），切线路时整机价里那份默认带宽才能被正确抵掉。默认配置里没有同名部件的（某线路独有的加购项）基准为 0 |
| 「时长」行识别 | 不带 key，名字随上游账号语言变：不分大小写、包含 时长 / 時長 / duration 即认；其它按名字兜底的行也不分大小写 |

恒等式：**任意配置的订单总价 = 整机价 + Σ差价 = 上游按该配置的绝对价**（单测 `TestZJMF_GetUpstreamProduct_DeltaIdentity`
随机配置对账，含阶梯与条件规格）。计价引擎不用知道这些：`base_price + Σ计价项` 天然就是它。

加价规则也按此分工：**固定加价**只加在整机价上（每单一次，差价不动，否则四个部件各加一遍）；
**比例加价**整机价与差价同比例（负差价同样等比）。

存量商品不会自动变：新导入与「同步上游」（apply）走新口径，重同步时差异列表会看到一批"档位价变小、整机价变大"的变化，属正常。

### 2.1.0 老财务（`mofang_finance`）的价格口径（插件 1.0.3 起）

上游标价 = `product.cycle[].product_price`（**不含任何配置项**的商品基础价）+ Σ各配置项的价：下拉类子项的
`pricing` 是选它要加的钱；数量型子项的 `pricing` 是**每单位**的价。按插件契约换算：

| 项 | 口径 |
|----|------|
| 周期价（整机价） | `product_price` + 必填数量项（`qty_minimum>0`）默认量的价 + 各下拉项默认档（第一项）的价。`DefaultConfig` 列出必填数量项与默认档非零的项（「带宽 5Mbps·IP数量 1个」） |
| 下拉档位价 | 该子项价 − 默认档子项价（默认档多半是 0，但不保证） |
| 数量型，只有一个子项 `[lo,hi]@p` | 阶梯 `[lo, hi+1)` 单价 p、固定费 0（数量 × 单价） |
| 数量型，多个子项 | 分段累加（同 V10 通用模块 `IdcsmartCommonLogic::quantityStagePrice`）：落在第 k 段 = 前面各段整段的价 + 本段 (数量 − 段起 + 1) × 本段单价，数量 0 不计。换成阶梯：unit = p_k，flat = Σ_{j<k} n_j·p_j − (max(lo_k,1) − 1)·p_k，n_j = hi_j − max(lo_j,1) + 1。段间空档并进前一段 |
| 必填数量项 | 阶梯每段固定费减去默认量处的价（同 zjmf `shiftTiers`），默认量的差价严格为 0 |
| 可选数量项（`qty_minimum=0`，数据盘 0=不加） | 保持绝对价；计价项 `min_quantity=0`，0 就按 0 算 |

例（客户商品「香港云服务器CN2精品十一区 2C2G」）：基础 10、IP 每个 10（1–256，最少 1）、数据盘每 GB 1（0–300）
→ 整机价 20，IP 阶梯 `[1,257)` 单价 10 固定 −10，数据盘 `[0,301)` 单价 1；加价 100% 后商品卡片起价 40，
3 个 IP + 20G 数据盘 = (20 + 20 + 20) × 2 = 120。恒等式「整机价 + Σ差价 = 上游绝对价」见单测
`TestMofangFinance_QuantityPricing`（fixture `plugins/provisioner/testdata/mofang_finance_cn2_hk.json`），
落库后经真计价引擎的端到端见 `TestFinanceQuantityFollow_CustomerCase`。

进货价按上游**标价**算：我们这个下游账号在上游的客户等级折扣（上游页面上的「7 折」）不在 `set_config` 里，
真实成交价要走 `cart/get_total`，暂未接入；毛利按标价算会偏低，属已知口径。

#### 升级到 1.0.3 后：存量商品要再同步一次

升级前同步的老财务商品还是旧规格（数量型配置项是下拉、取值子项 id），价格也是按子项 id 分档的。
**每个老财务商品点一次「同步上游」**（跟随上游）或「同步上游规格」（自定价）即切到新口径；跟随上游的商品
点「同步上游规格」现在也会连价格一起重建（等同「同步上游」），不会出现"规格换成数量、价格还按旧 id 分档、于是白送"。

后台「商品管理」列表顶上会出现提示「有 N 个老财务商品需要重新同步」：

- 判定：商品绑定的渠道在 `resyncRequiredSince`（`biz/service/product_service/upstream_resync_pending.go`）里，
  且上次同步时记下的插件版本低于要求（跟随上游的记在 `products.extra.upstream_follow.plugin_version`，
  自定价的记在 `extra.upstream_specs_sync.plugin_version`；升级前同步的没有这个字段，按旧版本算——不需要迁移）。
  同步成功即清掉。自定价商品只算从上游同步过规格的（开通参数里的 `spec_map` 是同步写的「本地 code = 上游配置项 id」；手写映射、手配规格的不提示）。
- 「一键同步」只对跟随上游的商品逐个走正常的同步上游（直接写入，结果逐个列出）；自定价商品列在详情里，
  要逐个打开点「同步上游规格」——那是覆盖式重建规格，批量替人做不合适。启动时不自动同步。
- 详情里另列**规格快照还是旧取值的实例与待支付订单**（同步后才扫得出：现行是数量型的规格，快照值不是数、
  超出范围、或正是同步前那个下拉的旧选项值——旧值记在 `extra.upstream_legacy_values`）。只列不改：
  续费按实例现价不受影响，但升降配会按旧取值算价、发给上游，需要人工核对上游主机后改实例规格；待支付订单可取消重下。
- 接口：`GET /api/v1/admin/products/upstream-resync`、`POST /api/v1/admin/products/upstream-resync {"ids":[…]}`
  （权限点 `admin:products:upstream-resync:get` / `:post`，非超管角色要在角色里勾上）。

### 2.1.1 成本价与标准价（`price_basis`，插件 1.0.6 起）

同一份配置在上游有两个价：

| 口径 | 怎么拿 | 落在哪 |
|----|----|----|
| **成本价**（进货价） | `is_downstream=1`，上游按我们这个下游账号的**客户等级折扣**算 | `UpstreamCycle.Price` / `UpstreamPrice.Prices` / `.Tiers` |
| **标准价**（官网挂牌价） | 同一份请求再多带 `price_basis=standard` | `UpstreamCycle.StdPrice` / `UpstreamPrice.StdPrices` / `.StdTiers` |

`price_basis` 是 v10 的官方参数（10.6.3 起，取值 `standard` / `agent`，`agent` 是默认）：
`DurationModel` 里 `price_basis != 'agent'` 就把 `clientLevel` 清空，算出来的 preview 各行就是未打等级折扣的价。
标准价与成本价**完全同口径**（整机价 + 相对默认档的差价），`整机标准价 + Σ标准差价 = 上游按标准价的绝对价`
同样成立（单测 `TestZJMF_GetUpstreamProduct_StandardPrice`）。

- **调用次数翻倍**：每个采样点发两次算价（成本价一次、标准价一次）。两次并行发，但与逐周期的并发
  共用同一个闸门（`catalogConcurrency = 3`），在途请求数不变，只是总耗时接近翻倍。
  `fetchUpstream` 的 10 分钟缓存不变，向导里「预览 → 调加价 → 再预览 → 导入」仍然只打一次上游。
- **上游不支持怎么判**：只看接口认不认这个参数。带 `price_basis` 的请求非 2xx / `status != 200` →
  `StdPriceSupported=false`、所有标准价字段留空、加一条告警「上游不支持标准价（price_basis），标准价按成本价显示」，
  成本价照常可用；一旦认定不支持就不再发第二份请求，不白打一倍接口。
  **不能**拿"标准价与成本价数值相同"当判据：上游没装 `IdcsmartClientLevel`（或这个账号没配等级折扣）时两者本来就相同。
  老版本 v10 没有这个参数会直接忽略它、回成本价，这种情况按"支持"处理（数值就是官网价，因为根本没有折扣）。
- **老财务面（`mofang_finance`）没有等级折扣这个概念，不实现标准价**，`StdPriceSupported` 恒为 false。

加价规则因此多了一个**定价基准** `Markup.Basis`：

| 基准 | 含义 | 数值 |
|----|----|----|
| `cost`（默认，缺省即此） | 在进货价上加价 | 只能非负 |
| `standard` | 在官网标准价上算售价 | **允许负数** = 折扣（`percent −10` = 标准价九折，`fixed −5` = 标准价减 5 元） |

`standard` 下售价算出为负会取 0 并告警；差价（档位/阶梯）在 `fixed` 基准下仍然不加价（理由同上，每单只加一次）。
渠道这次没拿到标准价却选了 `standard`，预览/导入/同步/改规则**一律报错**（`checkMarkupBasis`），
不会静默回落到成本价——那会把"官网价九折"卖成"进货价九折"。落库时
`pricing_plans.extra` 多两项 `upstream_std_price`、`markup_basis`，
`pricing_items.metadata` 多 `upstream_std` / `upstream_std_unit_price` / `upstream_std_tiers`（有才写）。

### 2.2 批量导入的上游目录（`plugin.UpstreamCatalogLister`）

后台「从上游批量导入」（`product_service/upstream_batch*.go`，使用说明见使用手册「从上游批量导入」）先列出上游全部商品，
再对勾选的逐个走 2.1 的读全貌（`GetUpstreamProduct`）。两个插件各实现一个列目录（`zjmf_catalog_list.go`、
`mofang_finance_catalog_list.go`，没改插件主文件，插件版本号不变）：

| | `zjmf`（v10） | `mofang_finance`（老财务） |
|---|---|---|
| 全集 | `GET api/v1/product`（不登录；上游自己缓存 30 天，新上的商品可能只在分组接口里，两边取并集） | `GET api/product/list`（不登录），带 `gid`、`type` |
| 分组 | `GET api/v1/group/product`（不登录）：二级分组 + 组内商品 + 承接模块；只列魔方云 / 物理机 / 通用产品等几种模块的商品，其余归「未分组」。老版本没有这个接口时按目录项自带的 `product_group_id`/`gid` + `product_group_name` 归，都没有就「未分组」并提示 | `GET cart/all`（**登录**）：`data.products[{id, name, products[{id, type, name}]}]`；读不到按 `gid` 归组，名字「分组 #gid」并提示 |
| 一级分组 | `GET console/v1/product/group/second`（`parent_id`）+ `group/first`（名字），都不登录，读不到就没有上级 | 无 |
| 类型 → 业务线 | 承接模块：`mf_cloud` → 云服务器，`mf_dcim` → 物理服务器；分组接口没给模块的逐个探 `api/v1/product/{id}/resource`（4 并发，最多 200 个，结果进 `moduleFor` 缓存） | `type` 按关键字：含 cloud / vps（`dcimcloud`）→ 云服务器，含 dcim / dedicated、`server` → 物理服务器，含 ssl → 证书，其余 → 其他 |
| 不支持 | 通用产品 `idcsmart_common` 与其它模块（档位价读不到，2.1 也不支持）；`pay_type` 免费 / 一次性 | `pay_type` 免费 / 一次性 |
| 写进开通参数 | `upstream_product_id`，模块认出来是魔方云 / 物理机时再写 `upstream_module`（以后开通、机器操作不用再探） | `upstream_pid` |

`UpstreamProductRef(params)` 从本地商品开通参数认出上游商品 id（v10 `upstream_product_id`，老财务 `upstream_pid` 或老写法
`upstream_product_id`），批量导入据此判重：同一插件、同一上游站点（接入点 `base_url` 归一化；没填接入点的商品按插件全局配置）、
同一上游商品 id 的未删除商品算「已导入」。

### 2.3 要手填价格的结构化标记

有的规格上游要收钱、但读不出价，导入后它在部分或全部周期里没有计价项，不填就等于白送。以前只在 `warnings` 里写
「……需手填」，前端只能认这两个字；现在有字段：

- 插件：`plugin.UpstreamProduct.ManualPrice`（规格 code → 原因，`MarkManualPrice` 记）。`zjmf` 在这几处记：算价结果里
  没有这一项（档位价 / 单价）、按量价推不出单价或阶梯、上游有付费镜像（记在 `image_id` 上）。`warnings` 里那句话照旧。
- 定价视图（单个导入的 `upstream-preview`、批量预览共用 `BuildFollowPlan`）：`specs[].needs_manual_price`、
  `manual_price_reason`、`manual_price_cycles`（缺价的本地周期编码，空 = 所有周期）。三种来源：渠道标的；
  上游给了价但档位不是数值（`priced=false`）；带价规格有些周期上游没给价（档位规格是「有一档缺价」就算，
  缺价的档位会落进相邻更低档的阶梯）。上游本来就不标价的规格（区域、线路）不标。
- 批量预览 / 导入结果的每个商品：`needs_manual_price`（布尔，总是有）+ `manual_prices[]{spec_code, spec_name, reason,
  cycles, cycle_names}`。

## 3. 幂等与故障恢复

平台的开通任务会按 1m/5m/15m/1h 退避重试 `Provision`，插件必须对同一实例重复调用不重复开机：

- 两个插件都用 **可重算的下游身份**（`downstream_token` = sha256(密钥 | 实例编号)，`downstream_host_id` = fnv32(实例编号)）
  向上游下单，上游据此在探针接口里认出「这台已经下过单」。
- `zjmf`：探针 `DELETE cart` 回 `data.order_id` → 上游还留着未付订单 → 读 `order/{id}` 取主机 id 再付；
  回 400「订单已开通」→ 先查进程内记录，再翻上游主机列表按备注 `smart:<实例编号>` 找回
  （结算成功后插件会把实例编号写进上游主机的用户备注）。都找不到才报错等人工。
- `mofang_finance`：探针 `cart/clear` 直接回 `hostid / invoiceid`（未付就付账单、已开通就认回），协议自带幂等。
- 余额不足：`zjmf` 报上游原话（`client_credit_is_not_enough`），订单留在上游等下次重试付；
  `mofang_finance` 先试信用额 `apply_credit_limit`，再不行释放账单（`apply_credit use_credit=0`）并报上游原话。

## 4. 状态与信息映射

| 上游主机状态 | `QueryStatus` | 轮询 `ProvisionProgress` |
|---|---|---|
| Active | running | 完成，顺带 Describe 补主机信息 |
| Pending / Unpaid | operating | 继续等 |
| Suspended | suspended | — |
| Deleted / Cancelled | terminated | 报错 |
| Failed | failed | 报错 |

`Describe`（管理端「拉取信息」）：

- `zjmf`：`host/{id}` 的 `name` → hostname；`host/{id}/ip` 的 `dedicate_ip / assign_ip` → main_ip / ips；
  承接模块是魔方云 / 物理机时再读 `console/v1/re<模块>/{id}`：`password / power_status / image.name / cpu / memory / system_disk`
  （通用产品没有这一步）。
- `mofang_finance`：`host/header` 的 `host_data`：`domainstatus / dedicatedip / assignedips / domain`，
  若上游还给了 `username / password / os / port` 也认。

密码只进 `Access`（平台加密落库），不进 `Raw`。

## 5. 续费同步（新增 `plugin.Renewer`）

`pkg/plugin/renew.go` 新增可选接口 `Renewer.Renew(ctx, ref, billingCycle, periods)`；
`provisionRenew` 在本地续费落库后调用 `DispatchProvisioner(VerbRenew)`，只有实现了该接口的插件会收到，
其他渠道（PVE / 魔方云 / xinssl …）静默跳过。失败只记日志不回滚本地续费，与其他动词一致。

- 派发时插件若实现 `plugin.RenewerWithParams`，会连商品开通参数一起给（`renew_cycle`、跟随上游的 `upstream_cycle_id`）。
- `zjmf`：商品参数 `renew_cycle` 优先；否则 `GET host/{id}/renew` 取价目，按每项的 `duration` 秒数匹配本地周期
  （周期名是上游运营自定义的，不可靠），再按魔方标准中文名兜底；都对不上**报错**并落任务重试 →
  `POST host/{id}/renew` → 回 `Unpaid` 时 `credit {id,use:1}` → `pay`。`periods` 个周期逐次续。
- `mofang_finance`：`POST host/renew {billingcycles, hostid}` → `apply_credit {invoiceid, use_credit:1}`（成功码 1001）；周期口径与开通一致。
- 续费 / 变配同步上游失败不再只记日志：`syncRemoteOrRetry` 先告警（MONEY-ALERT）再落 `provision_tasks`
  按退避重试（verb `renew` / `changeplan`），耗尽后再告警一次。客户付了钱上游没动，总得有人知道。
- **先看上游到期日，不够才续**（`plugin.RenewerUntil`，三种转售插件都实现了，平台优先调它）：
  - 目标是本地实例续费后的到期时间（执行时重读）；
  - 先读上游到期时间，已经够到目标就不续，不够才续差的期数（`plugin.RenewPeriods` 算）；
  - 「够到」留容差（一期很短时不超过半期），按上游到期时间的精度分两档（`plugin.RenewTarget.Tolerance`，插件设）：
    - Unix 秒的来源（`zjmf` 的 `due_time`、`mofang_finance` 的 `nextduedate`）：`plugin.RenewToleranceExact` = **1 小时**。
      没有格式和时区误差，只盖住上游开通、续费比本地晚处理几分钟到几十分钟的差（#40 在一个对接站点上实测，上游比本地晚约 27 分钟）；
      上游比本地早 1 小时以上就当成真的不够、再续一期。
    - 字符串时间（`upstream` 的 `expire_at`，以及老财务万一返回的日期字符串）：`plugin.RenewTolerance` = **1 天**（复查 N1）。
      纯日期、当天 0 点、上游时区不同读出来都会早几个小时，不留容差每台机器第一次同步都多续一整期。这是唯一的放宽：
      解析到期日一律取最早可能停机的时刻（纯日期按当天 0 点），读数只会偏早，所以上游最坏比本地早停不超过 1 天
      （复查第三轮 S-A）。前提是不带时区的时间按上游真实的时区解析：接入点的 `upstream_timezone` 要和上游服务器一致（复查第四轮 N-2）。
    - 容差用在三处：`plugin.RenewPeriods`（先读上游到期日判断要不要续、估期数）、`plugin.RenewOneByOne`（V10、老财务每续一期
      重读后判断够没够）、`plugin.RenewVerify`（通用上游续完核对）。V10、老财务从 1 天收到 1 小时以后：上游比本地新到期早
      1 小时到 1 天的，以前算够、现在多续一期（多花一期上游的钱，不再让上游早停）；一期一期续到「估的期数 + 1」还差 1 小时到
      1 天的，以前算够、现在转「需要人工处理」。后一种只有上游每期实际延长的比估算的短才会出现（V10 的价目时长按日历算、
      老财务按日历月估，正常不会）。
  - 上限按时间算（复查 N3，原来按「本次期数 + 12」比，上游一期和本地一期不一样长时会误伤）：上游到期比本地这次续费前的
    到期（`RenewTarget.LocalFrom`，平台给）还早 12 个月以上（`plugin.RenewLagMonthsMax`），或一次要续超过 60 期
    （`plugin.RenewPeriodsMax`），返回 `plugin.ErrNeedsManual`，转待人工。
  - 各插件怎么读、怎么算一期：
    - `zjmf`：`GET console/v1/host/{id}` 的 `due_time`（Unix 秒；0 = 不按到期管）。一期一期续，每续一期重读 `due_time`，
      够了就停（`plugin.RenewOneByOne`，复查第三轮 S-B）；续费价目里这个周期的 `duration` 秒数按上游当前到期时间的日历计算
      （续一个月 = 到期日加一个自然月，月底规则和本地 `AddDate` 一样），过期或暂停后从当前时间起算（#40 调研，开源 V10 10.4.6），
      只用来定容差、估上限，不决定续几期。
    - `mofang_finance`：`GET host/header` 的 `host_data.nextduedate`，实测是 Unix 秒（带时分秒，按 1 小时容差比）；
      日期字符串（`2006-01-02` / `2006-01-02 15:04:05`，按接入点的 `upstream_timezone`，默认东八区；纯日期按当天 0 点）也认，按 1 天容差比；
      0 / 空 / `0000-00-00` = 不按到期管。同样一期一期续、每期重读 `nextduedate`；按老财务周期名推算的一期
      （月 / 季 / 半年 / 年 / 两年 / 三年 / 小时 / 天）只用来定容差、估上限。
    - `upstream`：`GET /instances/{id}` 的 `expire_at`（`2006-01-02 15:04:05`，按接入点的 `upstream_timezone`，默认东八区；也认 RFC3339、纯日期——按当天 0 点），一期按上游周期月数，一次下单带期数；续完重读 `expire_at` 核对（`plugin.RenewVerify`），没往后走或还不够转待人工。
  - 字段缺失、格式认不出、周期不能按期续：转待人工，不盲续。
  - 一期一期续时：续完一期重读失败 → 停下，普通错误（重试先读再续）；重读到的到期日没往后走、或续到「估的期数 + 1」
    （且不超过 60 期）还不够 → 转待人工，不接着续。
  - 续完重读到期日还没往后走时先等一等再判（`plugin.ReadAdvanced` / `RenewSettleDelays`，复查第四轮 N-1）：隔 1、2、2、2、3 秒
    各再读一次，读到往后走了就算续上。上游是本平台且开了消息队列时（Docker 生产编排默认开），付完款由后台消费者延长到期时间，
    马上读常常还是旧值，不等的话会误判转人工并告警。一次续费同步里所有等待合计最多 10 秒，任务不会因此卡很久。
  - 读到的上游到期日比目标晚 36 个月以上（`plugin.CheckUpstreamDue` / `RenewAheadMonthsMax`，复查 N4）：当成读错，
    转待人工，不按「上游已经够了」悄悄不续。

## 6. 变配与回推

- 变配 `ChangePlanWithParams` 按承接模块走：通用产品 `reidcsmart_common/host/{hid}/upgrade_config {configoption{…}}`；
  魔方云 / 物理机 `re<模块>/{hid}/common_config/order`，参数是**顶层** `cpu / memory / bw / flow`（不是 `configoption[...]`），
  映射出来还改了系统盘 / 数据盘 / 镜像 / IP 数这些常规配置接口不管的项时**明确报错**，不会只改 CPU 当成功。
  老财务走 `upgrade/upgrade_config_post → checkout_config_upgrade → apply_credit`。
- 回推接收：`POST /zjmf/downstream/console/v1/upstream/sync`（v10）与 `POST /zjmf/downstream/api/host/sync`（老财务）。
  报文按 `host_id` / `id`（= 我们报上去的 `downstream_host_id`，开通时记在主机行 `raw.downstream_host_id`）找实例，
  10 秒去重后异步 `SyncHost`；老财务报文带的 `token` 会与 sha256(接入点密钥|实例编号) 核对。不解密、不信任报文内容。
- 仍未做：v10 通用产品的机器操作透传（`reidcsmart_common/host/{id}/provision/*`）。

## 7. 测试

```bash
go test ./plugins/provisioner/... ./pkg/plugin/
```

`zjmf_test.go` / `mofang_finance_test.go` 各带一套按协议文档写的假上游（httptest），覆盖：
conformance 套件、开通序列与调用顺序、支付失败后重试复用未付订单、跨进程按备注找回主机、
轮询 Pending→Active、Describe 映射、周期映射（魔方云按时长匹配 duration_id / 有 upstream_cycle_id 直接用 /
匹配不到报错；通用产品补 cycle；老财务本地周期优先）、续费（按 duration 秒数匹配、renew_cycle、匹配不到报错）、
魔方云与通用产品两种变配参数形态、退订幂等（只认退款插件原话）、暂停透传开关、商品下拉。

真环境联调：
- v10：本地 Docker 起一套 ZJMF-CBAP，或用一台测试站；上游侧要有
  一个客户账号 + 该客户创建的 API 密钥 + 一个 `agentable=1` 的商品 + 客户余额。
- 老财务：只能对着真实 3.x 站；用一个测试客户 + 免费周期商品走全流程，**绝不对真实供应商下单**。

## 机器自助操作（老财务上游）

用户控制台上的开关机/控制台/改密按钮，平台是按插件有没有实现对应接口来决定灰不灰的。
老财务这些动作都走同一个接口 `POST provision/default {id, func, is_api:1}`（与暂停/恢复同源）：

| 平台能力 | func | 说明 |
|---|---|---|
| `PowerOperator` 开/关/重启 | `on` / `off` / `reboot` | |
| `HardPowerOperator` 硬关/硬重启 | `hard_off` / `hard_reboot` | 老财务区分软硬动作 |
| 电源状态（详情与状态查询） | `status` | → `data.status = on/off/not_support` |
| `PasswordResetter` 重置密码 | `crack_pass` | 密码由插件生成后下发，只回给用户一次 |
| `WebConsoleProvider` 控制台 | `vnc` | → `data.url` 是**上游站点的 noVNC 页面**；里面的 `url` 参数是 base64 的 wss 裸流，插件解出来交给平台的控制台代理，客户只看到本站域名（解不出来就报错，不退回外链，避免泄露上游面板地址） |
| `RescueOperator` 进救援（2.6.1） | `rescue_system {system, temp_pass, force}` | `system` 按实例系统名判断（含 win → 1 Windows，其它 → 2 Linux，同上游页面）；`temp_pass` 插件生成（同魔方云救援规则），只回给客户一次；`force=0` |

注意：主机的 `domainstatus` 是**计费状态**（Active/Suspended/Deleted），跟开关机是两回事，
电源状态必须单独调 `func=status`。

### 模块自定义方法（`provision/custom/{hid}`，2.6.1 起）

> **快照 / 备份：已实现但默认关（2.6.1）。** 插件开关 `financeSnapshotsEnabled = false`（`mofang_finance_snap.go`），
> 插件经 `plugin.FeatureGate` 报 snapshot / backup 关，平台按没实现算：`/capabilities` 的 snapshot / backup 为 false，
> 客户控制台不显示「快照与备份」页签，这几个接口回「该渠道不支持此功能」；同步时也不把上游配置项里的快照 / 备份数量
> 写进 `specs.snapshot_limit / backup_limit`。救援、流量不受影响。
>
> 原因：12-12 用对接账号的 API 令牌在一个老财务 3.x 对接站点的真机上试过——`host/header`、`host/dedicatedserver` 的 data 里没有磁盘信息（`data.dcimcloud` 只有 `nat_acl` / `nat_web`）；
> 快照页内容接口 `provision/custom/content?key=snapshot` 在 API 令牌下 GET 500、POST 404，拿不到磁盘下拉；
> 不传磁盘 id 调 `createSnap` 回 `{"status":400,"msg":"参数错误"}`，什么都没建。这条线路用 API 令牌建不了快照 / 备份，列表永远是空的。
> 实现和单测（「开关打开时」的行为）都留着，上游能给磁盘 id 以后把开关改成 true 即可。下面的表照打开后的行为写。

快照 / 备份、退出救援、救援状态走另一个客户端接口 `POST provision/custom/{hid} {func, is_api:1, …}`
（主机 id 在路径里）。依据：2026-12-11 对一个老财务 3.x 对接站点的只读探测，并用对接账号的 API 令牌只读核实过：

| 平台能力 | func | 说明 |
|---|---|---|
| `SnapshotOperator` / `BackupOperator` 列表 | `listSnapBackup` | 快照和备份一次给全，按项的 `type`（snap / backup）分；`data` 在浏览器里是 JSON 字符串、API 令牌下是数组，插件都认（还认 `{list:[…]}`）。项：`id / name / remarks / disk_name / status(0 创建中) / create_time / size`——`type / disk_name / remarks / status` 是探测到的，其余照魔方云快照列表推断 |
| 建快照 / 建备份 | `createSnap` / `createBackup {id, name}` | `id` = **磁盘 id**，`name` = 名称 / 备注（快照发客户填的备注，没填退回名字；备份带 `BackupNoteCreator` 的备注） |
| 回滚快照 / 删快照 / 恢复备份 / 删备份 | `restoreSnap` / `deleteSnap` / `restoreBackup` / `deleteBackup {id}` | **参数名是推断**（探测里只看到按钮，没看到表单）：传列表项的 `id`。动手前插件先拉一遍本机列表核对 id 属于这台机器，不属于就拒绝（同一个对接账号下其他客户的 id 不能拿来用） |
| `RescueOperator` 出救援 | `exitRescue` | |
| 救援状态 | `remoteInfo` | → `data.rescue`（1 = 在救援系统里）。开机时才问，救援中 `Describe` 报 `power_status=rescue`、`QueryStatus` 的 `metrics.power_status=rescue`（`Status` 不变） |

**磁盘 id**：探测到的 `host/header` `host_data` 里没有磁盘字段，磁盘下拉只在
`GET provision/custom/content?id=&key=snapshot` 返回的 HTML 片段里（建快照弹窗的 `select[name=id]`，如「19105 = kvm12469-system」）。
插件先在 `host/header` 的 `data.disk(s)` / `data.dcimcloud.disk(s)` 里宽松找一遍（推断，万一别的上游版本给了），
没有再解析这段 HTML（系统盘优先）。都拿不到时：建快照 / 备份报「上游没给磁盘信息，暂不能创建快照 / 备份」，
快照 / 备份列表接口的 `can_create=false`（前端隐藏创建按钮），列表 / 回滚 / 删除照常。
（12-12 实测：那个对接站点的 `host/header` 里没有磁盘，`provision/custom/content` 在 API 令牌下 500 / 404——所以这版整个关掉，见上。）

**快照 / 备份额度**（开关打开后才写）：`host/header` 的 `config_options` 里的「快照数量 / 备份数量」（`name_k = snap_num / backup_num`，
或显示名含「快照 / 备份」的数量项；「无」= 0 = 不开放）在写主机信息（开通完成、拉取信息、定时同步）时写进实例规格
`specs.snapshot_limit / backup_limit`，平台按它卡数量；上游没有这两个配置项时不写，按平台默认 3 个。

写操作（建快照、进救援）**没在对接站点的真机上试过**，单测全部对模拟上游。

真站实测（2026-09-01，主机 1657）：状态 on → 关机 12s 生效 → 开机 12s 生效 → VNC 拿到 wss 目标与口令。

## 老财务实例详情能拿到什么

`GET host/header?host_id=` 一次就带回详情页要的大部分东西：

| 详情页 | 来源 | 说明 |
|---|---|---|
| 登录信息 | `host_data.username / password / port` | 密码上游是回的（`port=0` 表示默认端口） |
| 系统信息 | `host_data.os` + `config_options.os` | |
| 实例规格 | `data.config_options[]` | `{name, name_k, sub_name}`：CPU「8核」内存「8G」数据盘「50G」带宽「30Mbps」区域/节点/IP分组…；能解出数字的填进 CPU/MemoryMB/DiskGB，整份表放进 `Raw["specs"]` |
| 电源状态 | `provision/default func=status` | 主机的 Active 是计费状态，不是开关机 |
| 监控（CPU/内存/硬盘IO/网卡） | `GET provision/chart/{hid}?type=cpu\|memory\|disk\|flow&start=&end=`（毫秒时间戳） | 每类一张图：cpu 1 条序列、memory 总量/已用(GB)、disk 读/写(MB/s)、flow 进/出(Kbps)；插件四类都拉再按时间戳合并成平台的 MetricPoint |
| 可重装镜像 | `host/header` 的 `cloud_os[]` + `cloud_os_group[]` | 重装传**小写**的 `os`(镜像 id) + `os_group`(分组 id) |
| 重装 | `provision/default func=reinstall {os, os_group}` | 异步，上游 200 即受理；不回新密码，要新密码用「重置密码」 |
| 流量已用 / 额度（2.6.1） | `host/header` 的 `host_data.bwusage / bwlimit`（GB） | 12-12 用 API 令牌实测，`host/header` 里就有，不用另调 `host/dedicatedserver`；`bwlimit` 缺 / 0 = 不限 |
| 每日流量（2.6.1） | `GET host/trafficusage?id=&start=YYYY-MM-DD&end=` | → `[{time, in, out}]`（GB）；平台 `GET /:id/traffic`（`plugin.TrafficUsageSource`）默认查本月 1 号到今天，最多 92 天 |
| 快照 / 备份 / 救援（2.6.1） | `provision/custom/{hid}` 的模块方法 | 见上一节「模块自定义方法」；快照 / 备份已实现但默认关（API 令牌拿不到磁盘 id） |

真站实测（主机 1657）：登录 root + 19 位密码；规格 CPU=8 内存=8192MB 磁盘=50GB 节点「十堰电信 EPYC 7601」，
配置项 14 项全出；监控一小时 35 个点（CPU 33 / 内存 33 / 网络 32 个点有值，样例 CPU 0.65% 内存 327/7956MB 网络 1.44/0.12Kbps）；
可重装镜像 31 个。

**还没接的**（2.6.1 定的范围）：

- 安全组：动作其实是结构化接口（`provision/custom` 的 `showSecurityRules` / `createSecurityGroup` / `createSecurityRule` /
  `linkSecurityGroup` / `unlinkSecurityGroup` / `delSecurityGroup` / `delSecurityRule`），但**组列表**只在
  `provision/custom/content?key=security_groups` 的 HTML 里，要解析页面；和平台「每台实例一套规则」的模型也对不上，这版不接。
  （以前这里写「接不了」，只对组列表成立。）
- ISO（`mountIso` / `unmountIso`，ISO 列表在 `content?key=setting` 的 HTML 里）、启动项（`setBootOrder`）：能接，这版不做。
- 订购流量包（`servicedetail?action=flowpacket` 是 HTML，购买 `dcim/buy_flow_packet` 涉及付钱）：这版不做，流量快用完时前端提示提工单。

## v10 上游的机器操作与安全组

v10 的接口按**模块前缀 + 主机级/商品级**分层，猜错层级会命中上游后台的页面路由、返回 HTML
（实测踩过两次：登录信息、重装镜像）。承接模块从商品参数 `upstream_module` 取（mf_cloud / mf_dcim）。

| 能力 | 接口 | 层级 |
|---|---|---|
| 机器详情（登录信息/规格/电源） | `GET console/v1/re<模块>/{hid}` | 主机级 |
| 电源 | `POST console/v1/re<模块>/{hid}/on\|off\|reboot\|hard_off\|hard_reboot` | 主机级 |
| 电源状态 | `GET .../{hid}/status` | 主机级 |
| 控制台 | `POST .../{hid}/vnc?more=1` → `data.vnc_url`(wss) + `vnc_pass` | 主机级 |
| 重置密码 | `POST .../{hid}/reset_password` | 主机级 |
| 重装 | `POST .../{hid}/reinstall {image_id,password}` | 主机级 |
| 监控（仅网络） | `GET .../{hid}/flow_data?start_time=&end_time=`（毫秒） | 主机级 |
| **可重装镜像** | `GET console/v1/product/{pid}/re<模块>/image?data_center_id=&line_id=` | **商品级**（主机级没有这个路径） |
| 下单配置项 | `GET console/v1/product/{pid}/re<模块>/order_page \| duration \| line/{lid}` | 商品级 |
| 变配（常规配置） | `POST .../{hid}/common_config/order {cpu,memory,bw,flow}` → credit → pay | 主机级 |

### 安全组

v10 没有实例级防火墙，只有**安全组**（实例关联一个组，规则挂在组上），接口是安全组插件的一套 REST：

```
GET    console/v1/security_group                 组列表
POST   console/v1/security_group {name}          建组 → data.id（自带一批默认规则）
GET    console/v1/security_group/{id}/rule       规则 → list[{id,direction,protocol,port,ip,description}]
POST   console/v1/security_group/{id}/rule       加规则（字段同上）
DELETE console/v1/security_group/rule/{ruleId}   删规则（注意不带组 id）
POST   console/v1/security_group/{id}/host       关联，参数是数组 host_id[0]=<主机id>
DELETE console/v1/security_group/{id}/host/{hid} 解绑
DELETE console/v1/security_group/{id}            删组（有关联实例时拒绝）
```

主机详情的 `security_group.id = 0` 表示没关联。插件在**第一次加规则时自动建组并关联**
（组名 `smart-<实例编号>`），否则用户在控制台加一条规则会先被要求去建组。
平台的 `FirewallRule.Pos` 用上游的规则 id（上游按 id 删，没有位置概念）。

真机实测（2026-09-01，主机 18706）：列规则 0 条 → 加一条 tcp/2222 → 自动建组并关联、列出 9 条
（8 条默认 + 新增）→ 按 id 删掉 → 8 条；测试建的组已清理。
