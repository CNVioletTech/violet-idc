# 开放供货 API 对接文档

> **完整的字段级接口文档见 [`developer/index.html`](developer/index.html)**（静态文档站：鉴权、安全边界、逐接口参数表与示例、代理商自助接口、Webhook、主题可用公开接口、插件接入面、错误码）。本文保留为速览；两者不一致时以 HTML 版为准，它按代码实际行为逐条核过。
> 发布到门户文档中心：`make publish-docs VERSION=<版本> AUTH_URL=… AUTH_ADMIN_TOKEN=…`，上线后在 `<门户>/docs/smart/` 访问。
>
> 2026-09-03 起的三条行为变更：密钥调用 `POST /orders/:id/pay` 只接受 `pay_method=balance`；密钥自助 `rate_limit` 只能在平台上限（默认 300/分钟）以内收紧；租户被冻结后密钥的下单/支付/续费/升配会被拒绝（查询与退订仍可用）。另请注意 `POST /instances/:id/renew` 的 `billing_cycle` 只做校验，续费周期始终沿用实例自身周期。

面向**已通过审核的代理商**：下游系统（你自己的销售平台/财务系统）通过本 API 以代理折扣价采购与开通资源，实现分销供货。

> **2026-12 起（商业版）普通客户也能用**：在控制台「账号中心 › 访问密钥」自助创建密钥，按权限范围调本 API 管理自己的资源。
> 签名算法与代理商完全相同（第 2 节）；客户能用的接口、权限范围、来源 IP 限制见 [第 10 节](#10-客户访问密钥商业版)。

## 1. 准备

1. 在用户端「代理商中心」提交申请，等待平台审批并获得代理等级；
2. 审批通过后，在「代理商中心 → API 密钥」创建密钥，获得 `key_id` 与 `secret`（**secret 仅创建时展示一次**，请妥善保存；最多 5 个启用中的密钥）。

## 2. 鉴权（HMAC-SHA256）

每个请求携带四个头：

| Header | 说明 |
|---|---|
| `X-Api-Key` | key_id |
| `X-Timestamp` | Unix 秒时间戳（与服务器相差 ±300 秒内有效） |
| `X-Nonce` | 调用方生成的随机串，**16-64 字节**，10 分钟内不得重复 |
| `X-Api-Sign` | 签名，见下 |

签名算法：

```
sign = hex( HMAC-SHA256( secret, timestamp + nonce + METHOD + path + query + body ) )
```

- `timestamp`：与 `X-Timestamp` 一致的字符串
- `nonce`：与 `X-Nonce` 一致的字符串
- `METHOD`：大写 HTTP 方法，如 `GET` / `POST`
- `path`：不含查询串的路径，如 `/api/open/v1/products`
- `query`：**原始查询串，不含 `?`**（无查询参数时为空字符串），如 `page=1&limit=20`。
  必须与实际发出的 URL 逐字节一致（顺序、编码都算数），服务端不做任何归一化
- `body`：请求体原文（GET 为空字符串）

Python 示例：

```python
import time, uuid, hmac, hashlib, requests, json

KEY_ID = "ak_xxx"; SECRET = b"your_secret"
BASE = "https://your-host"

def call(method, path, query="", body=None):
    ts = str(int(time.time()))
    nonce = uuid.uuid4().hex          # 32 字节，落在 16-64 的要求内
    raw = body and json.dumps(body, separators=(',', ':')) or ""
    msg = (ts + nonce + method + path + query).encode() + raw.encode()
    sign = hmac.new(SECRET, msg, hashlib.sha256).hexdigest()
    url = BASE + path + ("?" + query if query else "")
    return requests.request(method, url, data=raw or None, headers={
        "Content-Type": "application/json",
        "X-Api-Key": KEY_ID, "X-Timestamp": ts,
        "X-Nonce": nonce, "X-Api-Sign": sign,
    }).json()

print(call("GET", "/api/open/v1/products", "page=1&limit=20"))
```

> **⚠️ 2026-08 变更（不向后兼容）**：签名串新增 `nonce` 与 `query` 两段，并强制要求 `X-Nonce` 头。
> 旧版客户端会收到 `401 missing auth headers` 或 `401 signature mismatch`，必须同步升级。
>
> 为什么改：
> - 不签 `query` 时，截获任意一条合法 GET 请求就能随意改分页、改 id、改筛选条件后重放，
>   签名只证明了"这个人调过这个路径"；
> - 时间戳窗口有 ±300 秒，窗口内原样重放同一条下单/续费/退订请求签名照样合法。
>   `nonce` 由服务端一次性认领（TTL 600 秒），重复即返回 `401 duplicate nonce`。
>
> 其余要求不变：请求体必须与参与签名的字节完全一致。

## 3. 接口一览（前缀 `/api/open/v1`）

身份即密钥所属租户；计价自动应用你的**代理折扣**；余额支付从你的租户余额扣款。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/products?page=&limit=` | 商品目录 |
| GET | `/products/:id` | 商品详情（含规格模板/计价方案） |
| GET | `/products/:id/images` | 可选镜像（云主机类商品） |
| POST | `/pricing/calculate` | 试算（body: `product_id, specs, billing_type, billing_cycle, quantity`）返回含代理折扣的 `final_price` |
| POST | `/orders` | 下单（body 同上 + 可选 `coupon_code`；云主机在 `specs.os` 传镜像ID）。**返回 `order_id` / `order_no` / `payable_amount` / `currency` / `exchange_rate` / `foreign_amount` / `expires_at`** |
| GET | `/orders?page=&limit=` | 订单列表（每单带 `fulfillment`：付款后的开通结果，`processing` 开通中 / `done` 已完成 / `partial` 部分完成 / `failed` 开通失败 / `suspended` 待人工处理，没有时为空串；每单还带 `offline_payment_rejected`：最近一张支付单是被驳回的线下付款单时为 `{payment_id, payment_no, payment_method, reason, rejected_at}`，否则 `null`，2.6.0.0 起） |
| GET | `/orders/:id` | 订单详情（同样带 `fulfillment`、`offline_payment_rejected`） |
| POST | `/orders/:id/pay` | 支付（body: `{"pay_method":"balance"}` 余额支付） |
| GET | `/instances?page=&limit=` | 服务实例列表（含状态/到期时间） |
| GET | `/instances/:id` | 实例详情（含接入信息） |
| GET / POST | `/instances/:id/…` | 机器操作：能力、状态、IP 和登录信息、开关机、重装、重置密码、控制台（见 3.4） |
| POST | `/instances/:id/renew` | 续费（见 3.1） |
| POST | `/instances/:id/upgrade` | 升配（见 3.2） |
| DELETE | `/instances/:id` | 退订（见 3.3） |

响应统一为 `{code, success, message, data}`；`success=true` 即业务成功。

### 3.1 `POST /instances/:id/renew` 续费

上下游同构转售时，下游客户续费后你需要把上游那一份也续上。

请求体：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `billing_cycle` | int | 是 | 续费周期：`1`=月付 `2`=季付 `3`=半年付 `4`=年付 |
| `periods` | int | 否 | 续费期数，默认 `1`。例如 `billing_cycle=1, periods=3` = 续 3 个月 |
| `coupon_code` | string | 否 | 优惠券码 |

响应 `data`：`{order_id, order_no, payable_amount}` —— **续费不会自动扣款**，
拿到订单后再调 `POST /orders/:id/pay` 完成支付。

只有「运行中 / 已过期」的实例能续费；已退订的返回业务错误码。

开单以后实例的规格、价格或约好的降配变了，支付返回 `60713`，取消后重新下单；
同一实例的升配订单刚付完还在处理时返回 `60714`，过一两分钟再付。

### 3.2 `POST /instances/:id/upgrade` 升配

请求体：

| 字段 | 类型 | 必填 | 说明 |
|---|---|---|---|
| `specs` | object | 是 | 要变更的规格，**键必须是商品定义的规格 code** |
| `coupon_code` | string | 否 | 优惠券码 |

**`specs` 只接受规格 code，不接受任意键。** 合法的 code 有两个来源，取并集：

- 商品当前生效计价方案的 `pricing_items[].spec_code`；
- 商品 `spec_templates[].code`（`os` / `image` 这类选择型规格只在这里出现，
  它们在计价条目里没有单价）。

两处都拿不到（运营没给这个商品配规格）时，接口直接拒绝并提示该商品不支持自助变配。
`GET /products/:id` 返回的规格模板与计价方案就是这份白名单，按它取值即可。

另外三条约束：

- 以 `_limit` 结尾的键（`traffic_limit` / `snapshot_limit` 等）是**配额键**，
  只能由平台侧写入，提交即拒绝 —— 否则下游能自己把流量配额改大。
- 以 `_` 开头的是平台内部键，提交会被**静默忽略**（不报错，也不会生效）。
  把 `GET /instances/:id` 拿到的 `specs` 原样回传再改两个值是安全的。
- 未提交的规格键沿用实例现状：`specs` 是**增量**，平台按「现有规格 ∪ 提交规格」
  计价并落库。所以只想加内存就只传内存，不必把整份规格抄一遍。

差价 = （新周期价 − 旧周期价）× 到到期日还剩的周期数，不满一个周期的按比例；多期续费打过折的，
那几期的差价按同样的折扣算（到期日不变，之后按新价续费）。新加的规格有一次性开通费的，开通费只收一次；
一次性、免费的实例只补一个周期的差价：

- 差价 > 0 → 返回 `{order_id, order_no, payable_amount}`，支付后生效；
- 差价 = 0 → 立即生效，`order_id` 为 `0`。

升配必须是「升」：按合并后规格算出的新单周期价低于当前价时会被拒绝
（降配走的是另一条链路，下周期生效、不退差）。

已过到期日的返回 `60529`，先续费再升配。到期日还剩 10 年以上、又要补差价的返回 `60530`，不能自助升配，由平台客服处理。

换了线路之类的选项以后不再生效的规格会从实例上去掉；因此新出现的收费规格没有传的，按商品设的默认值计价和开通。

升配订单付款前同样会核对实例变没变（`60713` / `60714`，见 3.1），到期日变了也算。

### 3.3 `DELETE /instances/:id` 退订

请求体（可选）：`{"reason": "下游客户退订"}`。

退订立即生效且**不可撤销**，远端资源会被销毁。已产生的费用不退。

### 3.4 机器操作

代理商供货密钥和客户自己建的访问密钥都能用；访问密钥的写操作要有「管理资源」范围（见 10.3）。
平台关掉「访问密钥」模块时这一组接口都不存在（404）。机器要在运行中（`status=1`）才能操作。

| 方法 | 路径 | 说明 |
|---|---|---|
| GET | `/instances/:id/capabilities` | 这把密钥现在能对这台机器做什么，值都是布尔：`power`、`power_hard`、`reinstall`、`reset_password`、`set_password`（能指定新密码）、`console` 等。密钥没有「管理资源」范围、机器不在运行中的全是 `false` |
| GET | `/instances/:id/remote-status` | 电源状态 |
| GET | `/instances/:id/host` | IP（`main_ip`、`extra_ips`、`ipv6`）、`hostname`、`username`、`port`、`os_name`、`power_status`（`on` / `off` / `operating` / `unknown`）、`has_password`。`password` 只给有「管理资源」范围、且创建人是所有者或管理员的密钥 |
| GET | `/instances/:id/os-images` | 能重装的系统 |
| POST | `/instances/:id/power` | `{"action":"start"}`，取值 `start` / `stop` / `reboot` / `hard_stop` / `hard_reboot` |
| POST | `/instances/:id/reinstall` | `{"image_id":"…","confirm":"REINSTALL"}`，会清空数据。默认等装完再返回，可能要几分钟；加 `"async":true` 则校验通过就回 `{"accepted":true}`，在后台装 |
| POST | `/instances/:id/reset-password` | `{"confirm":"RESET"}`，可加 `"password"` 指定新密码：8～32 位，字母和数字都要有，以字母或数字开头，符号只能用 `!@#*_-+=.`。返回实际生效的密码，请以返回的为准 |
| POST | `/instances/:id/console` | 返回 `console_url`，用一次就失效，要马上打开。以 `/` 开头的是本站路径，前面拼上你调用的域名 |

`async` 重装的结果这样看：轮询 `GET /instances/:id`，`status` 回到 `1` 就是装好了，再取一次 `/host` 拿新密码；
`extra.reinstall_failed` 为真是没装成，要联系平台处理。建议 5 秒查一次，最多等 15 分钟。

> 2.6.3.3 起新增 `capabilities`、`host`、`console` 三个接口，`reinstall` 的 `async` 和 `reset-password` 的 `password` 两个可选参数。
> 不传这两个参数时，和以前一样。同一版起，没有「管理资源」范围的密钥，`GET /instances/:id` 也不再返回 `extra.access.password`，以前会返回。


## 4. 典型流程

1. `GET /products` 选品 → `GET /products/:id/images` 取镜像
2. `POST /pricing/calculate` 给下游客户展示你的售价（在代理价上自行加价）
3. 下游客户付款后：`POST /orders` → `POST /orders/:id/pay`（余额）
4. 支付成功自动开通（魔方云等 provisioner）。**推荐配置事件回调（见第 5 节）**，开通完成时上游会主动推给你；不想接回调也可以轮询 `GET /instances/:id`，拿到 `identifier/extra` 即为接入信息
5. 存续期内：下游续费 → `POST /instances/:id/renew` + `POST /orders/:id/pay`；
   下游升配 → `POST /instances/:id/upgrade`（差价 > 0 时同样要付款）；
   下游退订 → `DELETE /instances/:id`

> 订单金额 `payable_amount` 恒为人民币（平台记账本位币）。若商品以外币标价，
> `currency` / `exchange_rate` / `foreign_amount` 给出你实际应付的原币金额与下单时锁定的汇率——
> 该汇率随订单存档，后续汇率变动不影响这一单。

## 5. 事件回调（Webhook）

开通是异步的：你 `POST /orders/:id/pay` 拿到 `paid` 之后，实例还要经过 provisioner 才真正可用。与其轮询，不如让上游推给你。

### 5.1 配置

在「代理商中心 → 事件回调」新增地址（最多 5 个），或调用 `POST /v1/reseller/webhooks`：

```json
{ "url": "https://your-host/smart-callback", "events": "*", "remark": "生产环境" }
```

返回的 `secret` **仅此一次下发**，用于验签，与 API Key 的 secret 是两把独立的钥匙。
`events` 填 `*` 订阅全部，或用逗号分隔精确订阅。

回调地址必须是公网可达地址。指向内网、环回、链路本地（含云元数据地址 `169.254.169.254`）的地址会被拒绝——这是防 SSRF，不是限制你。自建部署上下游同处内网时，上游可设 `APP_OEM_WEBHOOK_ALLOW_PRIVATE=true` 放行。

### 5.2 事件

| 事件 | 触发时机 | 关键字段 |
|---|---|---|
| `instance.activated` | 实例开通/变配完成 | `instance_id` `identifier` `change_type` `expires_at` |
| `instance.renewed` | 续费成功 | 同上，`change_type=renew` |
| `instance.suspended` | 因欠费被暂停 | `instance_id` `reason` |
| `instance.expiring` | 即将到期 | `instance_id` `expires_at` `days_left` |

### 5.3 请求与验签

上游以 `POST` 发送 JSON，带四个头：

| Header | 说明 |
|---|---|
| `X-Smart-Event` | 事件名 |
| `X-Smart-Timestamp` | Unix 秒 |
| `X-Smart-Sign` | `hex(HMAC-SHA256(webhook_secret, timestamp + body))` |
| `X-Smart-Delivery` | 投递ID，**重试时不变** |

验签示例：

```python
import hmac, hashlib
def verify(secret: bytes, ts: str, body: str, sign: str) -> bool:
    expect = hmac.new(secret, (ts + body).encode(), hashlib.sha256).hexdigest()
    return hmac.compare_digest(expect, sign)
```

**务必验签**。不验的话任何人都能伪造一条「实例已开通」，骗过你的发货逻辑。

### 5.4 重试与幂等

返回 2xx 视为成功；否则按 1/2/4/8/16/32 分钟退避重试，共 6 次后放弃。

重试发的是**同一个 `X-Smart-Delivery`**，请按它去重——网络抖动会让你收到重复投递，但业务事件只发生了一次。

投递记录可在「代理商中心」或 `GET /v1/reseller/webhooks/:id/deliveries` 自查：什么时候发的、你回了什么状态码、失败原因是什么。「我没收到」的争议先查这里。

## 6. 配额与限制

密钥上可以配四项限制，**留空/0 表示不限制**（既有密钥默认全不限）。你可以在「代理商中心 → API 密钥」自行收紧，平台侧也可能按风控要求设置。

| 限制 | 说明 | 超限返回 |
|---|---|---|
| 请求频率 | 每分钟请求上限，默认 300 | HTTP `429` |
| 可售商品 | 该密钥只能购买白名单内的商品 | `60760` |
| 单笔上限 | 单个订单的应付金额（CNY）上限 | `60761` |
| 单日额度 | 当天经该密钥下单的累计金额上限 | `60762` |

关于单日额度：

- 按**下单**统计，不按支付。下了不付也占额度——否则刷单照样能把上游的开通队列堆满
- 已取消/已退款/已关闭的订单**释放**额度
- 只统计该密钥下的订单，同租户在网页端下的单不计入

超限的错误码都是业务码（HTTP 200 + `code`），只有频率限制是 HTTP `429`。

### 调用记录

每次调用都会留档：接口、HTTP 状态码、业务码、耗时、来源 IP。
`GET /v1/reseller/api-keys/:id/logs` 可自查，被限流拒掉的调用同样在内——排查「为什么被拒」先看这里。

## 7. 结算方式

平台按代理商配置结算模式，你可以在「代理商中心」看到自己是哪一种。

### 预付（prepaid，默认）

先充值后进货。下单支付从你的租户余额扣款，**余额不足直接失败**（`60610 账户余额不足`），不会赊账。

### 月结授信（credit）

先拿货后付钱。余额可以透支到平台给你的信用额度：

- 扣款照常发生，余额变成负数即为欠款
- 欠款达到额度上限后，再下单同样返回 `60610`——额度是硬上限，不是提醒
- 每月 1 号平台为上月出一张对账单：期初余额、本期消费、本期充值、期末余额、应结金额
- 你按账单付款（走正常充值），平台核销后标记结清

账单只是把某段时间的消费汇总出来，金额一律来自资金流水，不另起一套账——所以账单上的数和你自己拉流水算出来的必然一致。对不上就是 bug，请直接反馈。

> 授信额度调整立即生效，不需要等下一个账期。

## 8. 安全建议

- secret 泄露立即在「代理商中心」删除该密钥并重建
- 生产环境务必使用 HTTPS
- 建议下游侧对时（NTP），避免时间戳超窗被拒

## 9. 平台级只读接口（渠道码与渠道统计）

给平台自己的外部系统（获客、BI、日报）读汇总数据用，**和上面的供货接口是两套凭据**。完整口径见 [`developer/index.html#platform`](developer/index.html#platform)。

- **Key**：平台管理员在后台「平台运维 → 平台只读 API」生成（`pk_` 开头，secret 只显示一次），不属于任何租户；按权限范围授权（`channel:read`、`stats:read`），可吊销，有调用日志，默认 60 次/分钟（可按 Key 调）。
- **签名**：与第 2 节完全相同；path 带 `/api` 前缀，如 `/api/open/v1/channel-codes/DOUYIN-PL/stats`，query 原样参与签名。
- 代理商的 `ak_` Key 调这两个接口回 `403 scope_denied`；平台 Key 调供货接口回 401。

| 方法 | 路径 | scope | 说明 |
|---|---|---|---|
| GET | `/api/open/v1/channel-codes` | `channel:read` | `data.list[]`：`code, name, status(1启用/2停用), coupon_template_id, created_at` |
| GET | `/api/open/v1/channel-codes/:code/stats?from=YYYY-MM-DD&to=YYYY-MM-DD` | `stats:read` | `data`：`code, name, from, to, timezone, currency, totals{bound, paid_tenants, orders, amount}, daily[]{date, bound, orders, amount}` |

- 成功：HTTP 200，`{code: 0, success: true, message, data}`。金额是记账本位币、两位小数字符串。日期按北京时间，区间最长 90 天（含首尾），不传默认最近 30 天。
- 失败：HTTP 状态码 + `{code, success: false, error, message}`，`error` ∈ `invalid_api_key`(401) / `scope_denied`(403) / `channel_code_not_found`(404) / `rate_limited`(429) / `invalid_date_range`(400)。
- totals 按人群（区间内绑码的租户，订单算到现在）；daily 按事件日（绑定按绑定日，订单按支付日）。实付扣退款、不含赠送余额；内部/测试账号和代理商不计入。

## 10. 客户访问密钥（商业版）

### 10.1 创建与管理

客户在控制台「账号中心 › 访问密钥」自助创建、停用、删除、重置密钥（接口见 `docs/console-api-2026-12.md` 第 1 节）。

| 属性 | 说明 |
|---|---|
| 备注 | 最多 64 字，标记用途 |
| 权限范围 | `read` 只读（恒有）；`manage` 管理资源；`trade` 交易。`manage` 与 `trade` 各自单独勾选，互不包含 |
| 来源 IP | IP 或 CIDR，最多 20 条；留空不限 |
| 创建人 / 最后使用时间 | 列表里可见 |

- 访问密钥的 Key ID 以 `ck_` 开头（代理商中心建的供货密钥是 `ak_`）。
- **secret 只在创建和重置时返回一次**，丢了只能重置（旧的立即失效）。
- 每个客户默认最多 20 把（含代理商供货密钥），平台可在后台改上限。
- 子账号不能创建超过自己权限的密钥：所有者 / 管理员子账号可授全部范围；财务、只读子账号只能建只读密钥，且只能管自己建的。
- **每次调用时按创建人当前的角色再收窄一次**：创建人后来被降成只读，这把密钥也只剩只读；创建人被移出团队，密钥直接失效（`401`）。
- 平台停用的密钥，客户不能自行启用。
- 密钥的创建、修改、停用、启用、重置、删除都会写操作记录（控制台可查）。

### 10.2 签名

与第 2 节完全相同：`X-Api-Key` / `X-Timestamp` / `X-Nonce` / `X-Api-Sign`，
`sign = hex(HMAC-SHA256(secret, timestamp + nonce + METHOD + path + query + body))`。
身份就是密钥所属客户；计价按客户自己的会员价（不是代理价）。

### 10.3 权限范围与接口

| 范围 | 能调的接口 |
|---|---|
| `read`（恒有） | 全部 `GET`：`/products`、`/products/:id`、`/products/:id/images`、`/orders`、`/orders/:id`、`/instances`、`/instances/:id`（不含密码）、`/instances/:id/remote-status`、`/instances/:id/capabilities`、`/instances/:id/host`（不含密码）、`/instances/:id/os-images`、`/instances/:id/snapshots`；以及试算 `POST /pricing/calculate` |
| `manage` 管理资源 | `POST /instances/:id/power`（body `{"action":"start"}`，取值 `start` / `stop` / `reboot` / `hard_stop` / `hard_reboot`）、`POST /instances/:id/reinstall`（body `{"image_id":"…","confirm":"REINSTALL"}`，可加 `"async":true`）、`POST /instances/:id/reset-password`（body `{"confirm":"RESET"}`，可加 `"password"` 指定新密码）、`POST /instances/:id/console`（开控制台），以及 `GET /instances/:id/host` 里的密码、`POST /instances/:id/snapshots`（body `{"name","description"}`）、`DELETE /instances/:id/snapshots/:name`、`POST /instances/:id/snapshots/:name/rollback` |
| `trade` 交易 | `POST /orders`（下单）、`POST /orders/:id/pay`（支付，只收 `balance`）、`POST /instances/:id/renew`（续费）、`POST /instances/:id/upgrade`（升配）、`DELETE /instances/:id`（退订，不可撤销）、`PUT /instances/:id/auto-renew`（自动续费开关，body `{"auto_renew":1}`） |

以后新增、但还没登记范围的写接口，默认要求同时有 `manage` 和 `trade`。
`manage` 接口的请求体与控制台同名接口一致；它们的调用会记进实例操作记录，操作人显示为「访问密钥 ck_xxx」。
代理商供货密钥（代理商中心建的）不受本节限制，仍是全部权限、不限来源 IP。

### 10.4 拒绝时的返回

与其余鉴权失败同一格式：HTTP 状态码 + `{"code": <同状态码>, "success": false, "message": "..."}`。

| HTTP | message | 原因 |
|---|---|---|
| 401 | `invalid api key or reseller not approved` | 密钥不存在 / 已停用；或代理商供货密钥所属租户已不是审核通过的代理商 |
| 401 | `account disabled` | 密钥所属租户的所有者账号被平台禁用 / 锁定，或已注销 |
| 401 | `signature mismatch` / `timestamp expired` / `duplicate nonce` | 同第 2 节 |
| 401 | `key creator is no longer a member of this account` | 创建这把密钥的子账号已被移出团队 |
| 401 | `account of the key creator is disabled` | 创建这把密钥的子账号被平台禁用 / 锁定，或已注销 |
| 403 | `source ip not allowed` | 来源 IP 不在白名单里 |
| 403 | `scope denied: requires trade` / `requires manage` | 密钥没有该接口要的范围（或创建人当前角色不够） |
| 429 | `rate limit exceeded` | 同第 6 节 |
| 503 | `key policy unavailable` | 服务端查权限失败（按拒绝处理，可重试） |

### 10.5 不能做的事

- 不能用访问密钥调控制台的 `/api/v1/...` 接口（那些要登录态）。
- 带限制（只读、只开一项、限来源 IP）的密钥不能用于魔方 v10 供货对接（`/zjmf`）：那条路用 secret 当口令登录，拿不到逐请求的范围校验。范围齐全且不限 IP 的密钥可以。

