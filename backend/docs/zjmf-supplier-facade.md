# 供货侧：魔方上游协议兼容层（`/zjmf`）

让**别人的魔方业务管理系统（ZJMF v10）或魔方财务（3.x，老财务）**把本平台当成供应商，直接从我们这里
进货转售——对方那边**不用装任何模块**，按魔方自己的「供应商」流程填一个地址、一个账号就能用。
同一个 `/zjmf` 前缀下有两套协议面：v10 面（`/api/v1/*`、`/console/v1/*`，RSA 回推）和老财务面
（`/zjmf_api_login`、`/cart/*`、`/host/*`…，md5 签名回推），按对方系统选。

协议本身逐条核自 ZJMF-CBAP 源码，见 [interop-zjmf-protocol.md](interop-zjmf-protocol.md)；
本文只讲本平台这一侧怎么实现、怎么用、哪些还没做。

代码：`biz/handler/zjmfcompat/`（`routes.go` 是总入口），在 `registerInterop` 里挂到 `/zjmf`，
随 `extension.interop` 模块启停（`APP_MODULE_INTEROP_ENABLED`）。

## 1. 对方怎么接

对方魔方后台 → 供应商 → 新增：

| 字段 | 填什么 |
|---|---|
| 类型 | 对方是魔方 v10：**默认（魔方 v10）**；对方是魔方财务 3.x / 想按老财务协议对接：**finance（魔方财务）**。secret 老财务面用不到，随便填非空 |
| 地址 | `https://<本站域名>/zjmf`（魔方允许地址带路径前缀，`/zjmf` 就是前缀）。请用 `https`：下游客户重置的密码、机器密码和控制台网址都走这条连接 |
| 用户名 | 该代理商在本平台的登录名（用户名 / 邮箱 / 手机号都行） |
| 密码 / token | 该代理商在「代理商中心 → API 密钥」里创建的密钥 **secret**（与 HMAC 开放供货 API 共用同一把） |

前提：该客户已是**审核通过的代理商**（`resellers.status = 2`）且密钥启用。
登录成功后对方拿到一个 2 小时的 JWT，之后所有调用带 `Authorization: Bearer`。

代理商在「代理商中心 → API 密钥 → 魔方对接」能看到上面三项，并在那里**生成回推密钥对**
（`POST /v1/reseller/api-keys/:id/zjmf-keypair`）：RSA-4096，公钥存 `api_keys.zjmf_public_key`，
私钥只展示一次，填进对方供应商记录的 **secret**。没生成密钥对也能进货，只是收不到回推（§4）。

对方「导入上游产品」时看到的就是本平台的公开产品目录（`GET /zjmf/api/v1/product`；上架、且所在分类没被删 / 停用 / 上级停用的商品，
2.6.0.0 起分类看不见的不再列出——下单本来就会被拒；按编号取详情照旧，已导入的商品不受影响），
导入后对方按自己的加价比例定价卖给它的客户；它的客户下单付款后，对方魔方的 cron 用上面的
账号到本平台下单——**下单、算价、扣余额全部复用开放供货 API 那套**（代理折扣、单日额度、
调用日志 `api_call_logs` 一样生效），本层只做协议翻译。

## 2. 身份与「主机 id」

- 鉴权中间件 `Auth()` 还原 JWT 后，注入与开放供货 API 完全相同的上下文：
  `JWT_PAYLOAD`（hertz-contrib/jwt 的 `MapClaims`，含 `user_id/username`）、`tenant_id`、
  `open_api_key_id`、`open_api_key_code`，再套 `middleware.ApiCallLog()`。
  每次请求都会重查 `api_keys.status=1` 且 `resellers.status=2`——吊销密钥即刻生效（对方拿到 401 后会重登一次，再失败就报错）。
  同时重查代理商的账号：被禁用 / 锁定 / 注销后登不进来，已发出的 JWT 也马上失效（口径与网站登录一致，见 `middleware.BlockedLoginStatus`）。
  他下游客户的机器不会因此停机，但续不了费。
- **租户被冻结 / 注销**：结算、付款、续费回 `status:400`（「租户已被冻结」/「租户已注销」），不建单、不扣款；
  查询、暂停恢复自己停的机器、放弃未付订单、退订照常；冻结前已付的单重试仍回已付。判断与开放供货 API 共用 `middleware.TenantSpendBlock`。
- **主机 id = 本平台首购订单 id。** 魔方要求「结算」那一步就返回 `host_ids`，而本平台的实例是
  支付后才建出来的，所以以首购订单 id 充当对方眼中的主机 id；`host/{hid}` 系列接口都按订单
  反查 `order_items.service_instance_id`。实例还没建出来时状态回 `Pending`，软删的实例回 `Deleted`。
- 对方报上来的身份（`downstream_url / downstream_token / downstream_host_id / downstream_client_id`）
  连同 `config_options`、`self_defined_field`、备注一起存在 `orders.extra.zjmf`。
  同一台下游主机重复开通时按魔方约定：未付订单 → 直接回 `data.order_id` 让它付款；已付 → 400「订单已开通,请勿重新开通」。

## 3. 接口清单

| 魔方调用 | 本平台处理 |
|---|---|
| `POST /api/v1/auth` | 用户名 + 密钥 secret → HS256 JWT（2h，`Security.JWT.Secret` 签） |
| `GET /api/v1/product`（无鉴权） | 上架产品 + 首个价目表周期的基价；跳过迁移占位产品 `mig-*-unknown` 和没有可下单周期的产品 |
| `GET /api/v1/product/{id}` · `/resource`（无鉴权） | 产品详情；`resource` 固定回 `idcsmart_common 2.1.0`（对方自带的「通用产品」模块，版本不高于它就不会来要 zip） |
| `GET .../reidcsmart_common/product/{id}/configoption`、`GET /console/v1/product/{id}/config_option` | `spec_templates` → `configoptions`（有选项的是 dropdown，数值型是 quantity）；`pricing_plans` → `custom_cycles`（id 就用本平台周期名 `monthly/quarterly/...`） |
| `POST .../configoption/calculate`、`POST /console/v1/product/{id}/config_option` | `pricing_service.CalculatePrice`（自动套代理折扣）；回 `price/price_total/renew_price/base_price/billing_cycle/duration/preview[]`。算不出价（配置没配价、取值不对）回 400，`msg` 写明是哪一项，不拿基础价顶上；算不出的周期不列 |
| `DELETE /console/v1/cart` | 重复开通判定 + 占位（换上空购物车、记下下游身份）；前面有别的主机在开就等，最多 15 秒 |
| `POST /console/v1/cart` → `POST /console/v1/cart/settle` | 加进占着位的购物车（已有别的商品就拒绝，不覆盖）；结算先核对下游主机是不是占位的那台，再 `order_service.CreateOrder`，回 `order_id/amount/host_ids[订单 id]` |
| `POST /console/v1/pay {id,gateway=credit}` | `order_service.PayOrder(balance)`；成功回 `code:"Paid"`；已付订单幂等 |
| `POST /console/v1/credit {id,use=1}` | 同上（魔方续费/升级流程先 credit 再 pay，两步都接） |
| `GET /console/v1/credit` | 余额（魔方下游代码不调，给人看的） |
| `GET /console/v1/order/{id}` | 订单 + `items[].host_id`（探针发现未付订单时找回主机用） |
| `GET /console/v1/host[?client_notes=]` · `host/{hid}` · `host/{hid}/ip` · `PUT host/{hid}/notes` | 主机列表 / 详情（`data.host` 字段名照魔方）/ IP（`dedicate_ip` + 逗号分隔 `assign_ip`）/ 备注写 `orders.extra.zjmf.notes` |
| `POST host/{hid}/module/suspend` · `/module/unsuspend`（不带 `module/` 也接） | `SuspendForDownstream` / `UnsuspendForDownstream`（先校验订单属于该租户）；已是目标状态 → 200。恢复只解下游自己停的、账单正常的；平台停的（管理员封停、欠费、流量超额、没记原因的老暂停）和已过期的 → 400 `cannot_unsuspend_from_upstream`，要在平台这边处理 |
| `POST /console/v1/refund {host_id}` | `DeleteServiceInstance`（本平台正常删除流程）；已删 → 400「主机已退订」（魔方下游按「已」字判成功） |
| `GET /console/v1/refund?host_id=` | 退订页配置项，回空数组 |
| `GET host/{hid}/renew` | 各周期续费价目（`data.host[]`，按实例当前规格算价） |
| `POST host/{hid}/renew {billing_cycle=月付}` | `RenewServiceInstance` → 续费订单，回 `code:"Unpaid"` + `data.id`，对方接着 credit/pay |
| `GET .../reidcsmart_common/host/{hid}/configoption` | 下游客户的机器页面：IP、账号密码、配置、可用按钮、可重装的系统（§3.2） |
| `POST .../reidcsmart_common/host/{hid}/provision/{func}` | 机器操作（§3.2） |

**购物车一次只给一台用**（`cart_slot.go`）：开一台要「清 → 加 → 结」三步，加购那步不带下游主机编号，
同一把密钥同时开几台就会串。所以清购物车时占位，结算完让出来：

- 后来的等前一台，最多 15 秒，等不到回 400「同一把密钥正在开通另一台主机，请稍后重试」，由下游的任务重试；
  两步之间断了超过 30 秒就让给别人。同一台主机自己重来不用等（上一次正在结算的除外）。
- 结算的主机不是占位的那台、`pos` 对不上：400「购物车里不是这台主机的商品，请重新开通」。
- 不报 `downstream_host_id` 的照常能单独下单，但彼此分不清是不是同一台，一律按不同的排队。
- 占位和购物车都在缓存里，多副本部署必须用 Redis（`APP_CACHE_DRIVER=redis`），内存缓存只适合单副本。

统一信封 `{status,msg,data}`，业务失败也是 HTTP 200 + `status:400`（魔方把非 200 当网络异常），
鉴权失败 `status:401`。表单按 PHP 方括号嵌套解析（`config_options[cycle]=monthly`），也接 JSON。

### 3.1 老财务面（供应商类型 finance / 魔方财务 3.x）

同一身份、同一 JWT，路径和信封按老财务的样子（`finance.go`）：

| 魔方调用 | 本平台处理 |
|---|---|
| `POST /zjmf_api_login` | 同上，但 `jwt` 在**顶层** |
| `GET /api/product/list` · `/api/product/{id}` · `/api/product/{id}/resource` | 目录 / 详情（`pay_type: recurring`、`customfields: []`）/ `mf_finance_common 2.1.0` |
| `GET /cart/set_config {pid, billingcycle}` | `option[]`（只有带选项的规格，`option_type:1`，`sub[].id` = 选项值）+ `product.cycle[]`（各周期 `product_price/setup_fee/duration`） |
| `POST /cart/get_total {pid, billingcycle, qty, configoption}` | `products.sale_total / sale_signal_price / signal_price / product_sale_setup_fee / product_sale_price / billingcycle_zh / duration / child[]`；算不出价同上，回 400 |
| `POST /cart/clear {downstream_url, downstream_token, downstream_id}` | 探针：未付 → `200 + hostid + invoiceid`；已付 → `400「订单已开通」+ hostid + domainstatus` |
| `POST /cart/add_to_shop {pid, billingcycle, host, password, qty, configoption[], customfield[]}` | 购物车，回 `data.i`（位置，较新的下游结算时用 `pos[]` 带回来核对）（`configoption.host/password` 不当规格，记到自定义字段） |
| `POST /cart/settle` | 建订单：有金额 → `200 + data{hostid:[订单 id], invoiceid:订单 id}`；0 元直接付掉 → **1001** |
| `POST /apply_credit {invoiceid, use_credit}` · `/apply_credit_limit` | `use_credit=1` 余额付（本平台余额账户自带信用额度）→ **1001** + `data.hostid`；`use_credit=0` = 下游放弃 → 取消未付订单 |
| `POST /provision/default {id, func, …}` | `suspend` / `unsuspend` 暂停、恢复（恢复的限制同上）；其余动作是机器操作（§3.2） |
| `POST /host/cancel {id, type, reason}` | 删实例 |
| `POST /host/renew {billingcycles, hostid}` → `GET /host/renewpage?hostid=` | 续费订单 `data.invoiceid`（随后 `apply_credit`）/ 各周期 `cycle[{billingcycle, amount, duration}]` |
| `GET /host/header?host_id=` | `data.host_data{domainstatus, dedicatedip, assignedips[], domain, nextduedate, username, password, port, os}`，加上按钮 `module_button`、配置 `config_options`、可重装的系统 `cloud_os` / `cloud_os_group`（§3.2） |

周期用 WHMCS 风格键（`monthly / quarterly / semiannually / annually / biennially / triennially`），也认中文。
「账单 id」= 订单 id，「主机 id」= 首购订单 id，与 v10 面一致。

### 3.2 下游客户自己管机器

下游站的客户在他自己那边的机器页面上，能看状态、开关机、重启、重置密码、重装系统、开控制台。
两套协议面用同一份实现（`machine.go`），动作名照魔方：

| `func` | 做什么 | 参数 |
|---|---|---|
| `status` | 查电源状态，回 `data.status`：`on` / `off` / `operating` / `suspend` / `fault`，`data.des` 是中文 | — |
| `on` `off` `reboot` `hard_off` `hard_reboot` | 开机、关机、重启、强制关机、强制重启 | — |
| `crack_pass` | 重置成客户填的密码，并存进本站的机器资料 | `password` |
| `reinstall` | 重装系统。校验通过就回成功，在后台做，做完前状态是 `operating` | `os`（系统编号，也认 `os_id`） |
| `vnc` | 开控制台，网址同时放在最外层 `url` 和 `data.url` | — |

- **按钮按机器的真实能力给。** 渠道不支持、或上游没给权限的操作不出按钮；机器不在运行中（开通中、暂停、到期、重装失败）时一个按钮都没有，
  直接调接口会被拒并说明原因。重装中按钮照给、点了回「正在重装系统」：魔方页面提交重装后会马上重读详情，
  没有按钮它就把整个「管理」页签收走。V10 的页面提交重装后不会自己刷新，客户要手动刷新才看到新系统和新密码。手工开通和没有自助操作的渠道只显示资料。
- **密码规则**：8～32 位，字母和数字都要有，以字母或数字开头，符号只收 `!@#*_-+=.`。魔方云渠道另外要求大小写字母都有。
  上游是老财务且不收指定密码的，会换成上游自己生成的密码，提示客户刷新页面查看。
- **重装**最多等 14 分钟；没成功的机器停在「重装失败」，要管理员在后台处理，和本站客户自己重装时一样。
  上游是另一套 Smart 时，到点还没结果的继续显示「正在重装系统」，定时任务每两分钟问一次上级，问到了自动收尾，满一小时还没结果才算失败；
  上级没动手的（太忙、连不上），机器放回运行中，提示客户稍后再试。
- **老财务面没有「操作中」**：它的页面只认开机、关机、暂停，别的都显示成故障，所以开通和重装期间给它 `off`，做完变回 `on`。
- **机器过户给别人之后**，对原代理商当作不存在：详情、IP、续费、停机、机器操作一律回 `host_not_found`，主机列表里不列，
  也不再回推（新主人的 IP、到期时间、停机续费都不告诉它）。过户回来就恢复。只有购物车的幂等探针仍回「订单已开通」，免得又开一台。
- 每次操作都记进本站的实例操作记录，操作人是这把密钥。失败时把渠道的原因带给下游，不带渠道名和上游地址。
- 上游是另一套 Smart（`upstream` 进货插件 1.1.0 起）时，操作会一级一级传到最上面那套。上级要给「管理资源」范围的密钥（代理商供货密钥本来就有），
  版本太旧的上级只是没有按钮，买、续、退照常。

**控制台域名。** 控制台页面是在本站打开的，下游客户在地址栏里会看到本站域名。不想露出来，可以准备一个看不出品牌的域名：
解析到本站，反向代理照本站配（要转发 WebSocket，路径 `/api/v1/console/ws/` 和 `/console/novnc/`），配好 https 证书，
再填到后台「客户 › 访问密钥 › 密钥与控制台设置」的「下游控制台域名」（配置键 `supply.console_base_url`，「系统配置」里也能改）。
不填就用下游连过来时用的域名。只影响从 `/zjmf` 来的客户，本站自己的控制台不变。渠道自己给了完整网页地址的，原样给出，不换域名。

## 4. 回推（上游 → 下游）

对方魔方在结算成功那一刻就把主机标成 Active，之后的真相靠我们主动推
`POST {downstream_url}/console/v1/upstream/sync`，表单 `host_id=<对方主机 id>&data=<base64(RSA 加密 json)>`，
json = `{"action","host":{魔方 host 字段},"host_ip":{dedicate_ip,assign_ip,ip_num}}`；加密照魔方
`HostModel::upstreamSyncHost`：117 字节一块 PKCS#1 v1.5，用代理商密钥上的公钥；对方按 512 字节块用
供应商 secret（私钥）解，所以密钥必须 4096 位（`push.go`）。

不挂事件总线，`StartPusher()` 每 20s 扫一遍经 /zjmf 下的单（`orders.extra.zjmf.downstream` 非空且
上次推送状态不是「已删 / 已取消」），把实例现状与上次快照 `extra.zjmf.pushed` 比对，有变化就推——MQ 关闭也能用，
重启不丢，管理员在后台手动暂停/删除/续费也会推出去：

| 变化 | action |
|---|---|
| 首次进入 Active / Failed（`service_instance_hosts.provision_status=failed`）；推过 Failed、后来重试开好了 | `module_create` |
| Active → Suspended / Suspended → Active | `module_suspend` / `module_unsuspend` |
| → Deleted（含软删） | `module_terminate` |
| 到期日变化 | `host_renew`（对方按 `host.due_time` 更新；续费、停机、恢复这几种对方都不看 IP，IP 一起变了的下一轮再推 `update_host`） |
| IP 变化 / 其他 | `update_host` |

对方回 `status:200` 记为已推；回非 200（比如它那边主机已删）记下错误不再重试；网络失败按次数退避
（20s × 次数，12 次后歇 6h）。代理商没生成密钥对 → 跳过（v10 面）。

**老财务面**（`extra.zjmf.downstream.type = finance`）不用 RSA：表单 `POST {downstream_url}/api/host/sync`，
字段照 v10 `HostModel::syncDownStreamHost`（`id, domain, dedicatedip, assignedips, nextduedate, domainstatus, …`，
首次开通结果带 `type=create`），签名 = `md5(json_encode(ksort({id, rand_str, token})))` 大写，`token` 是下游
探针时报的 `downstream_token`。`id` 先按字符串写法签（v10 接收端按请求参数重算，参数一律是字符串，实测通过）；
被回「签名错误」再按整型写法补签一次（照顾按库里 int 算的实现）。

## 5. 还没做 / 已知限制

- 自定义字段（`self_defined_field`）存进 `orders.extra.custom_fields`，开通和重装时交给渠道；渠道认不认由渠道插件决定。
- `changePackage / changeProduct`（升降配）走不通——那是 reserver 模块专属接口，本平台没有对应实现。
- 快照、备份、监控图不给下游，机器页面上没有这些入口。
- 产品目录是全部上架产品，暂不按 `api_keys.product_scope` 过滤。
- 老财务（3.x）的上游协议是另一套（§8.2），不在本层。

## 6. 联调

### 6.1 用进货插件当假下游（快）

`plugins/provisioner/zjmf.go` 是按同一份协议写的**下游侧**实现，可以直接拿它当假魔方来打本层：

```bash
ZJMF_BASE_URL=http://127.0.0.1:3002/zjmf ZJMF_USERNAME=<代理商登录名> ZJMF_TOKEN=<API secret> \
ZJMF_PRODUCT=<产品 id> ZJMF_CONFIG_OPTIONS='{"cpu":"1","memory_gb":"1"}' \
ZJMF_SUSPEND_PASSTHROUGH=1 ZJMF_RENEW=1 ZJMF_TERMINATE=1 \
go test -tags zjmflive -count=1 -run TestZJMFLive -v ./plugins/provisioner/
```

走完 目录 → 开通 → 幂等重开 → 轮询 Active → 详情/IP → 续费 → 暂停/恢复 → 退订 → 退订幂等 全链路
（2026-08-31 本地实测通过）。

`-tags financelive`（`FINANCE_BASE_URL=http://127.0.0.1:3002/zjmf FINANCE_USERNAME=… FINANCE_API_PASSWORD=<secret>
FINANCE_PID=1 FINANCE_CYCLE=monthly FINANCE_TERMINATE=1`）同样能拿 `mofang_finance` 插件当假老财务下游打老财务面。

### 6.2 用真魔方（docker 10.4.6）当下游（全真，含回推）

`docs/examples/zjmf-downstream-e2e.sh`（`TYPE=finance` 跑老财务面，供应商类型 finance；两种都实测通过）：在本地 docker 魔方里用后台 API 新增供应商（地址填
`http://<宿主机在容器网络的地址>:3002/zjmf`）→ 导入我们的商品 → 客户下单余额支付 → 等它的 cron
经 /zjmf 开通 → 观察 `orders.extra.zjmf.pushed` 与它库里 `idcsmart_host.status`；再在我们这边改实例
状态/到期日，看它那边跟着变（2026-09-01 实测：module_create / suspend / unsuspend / host_renew /
terminate 全部到位）。魔方后台 API 要点：`POST admin/v1/login {name,password}`；
`POST admin/v1/supplier {type=default,name,url,username,token,secret,auto_update_rate,rate}`；
`POST admin/v1/upstream/product {supplier_id,upstream_product_id,name,profit_type,profit_percent,auto_setup,
certification,product_group_id,renew_profit_*,upgrade_profit_*}`；客户端登录密码要 AES-128-CBC
（key `idcsmart.finance`，iv `9311019310287172`）后 base64；它的 cron 要在容器里跑 `php cron/task.php` 循环。
