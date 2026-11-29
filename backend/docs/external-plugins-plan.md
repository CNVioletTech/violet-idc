# 第三方插件独立更新方案（进程外插件）

> 状态：方案稿，待拍板。2026-09-09。
> 对内工程文档，不进客户文档包。

## 1. 要解决的问题

现在所有插件（`plugins/` 下的支付、开通、通知、验证码、实名、AI）都是 Go 代码，
编译时 `plugin.Register` 进主程序二进制。第三方开发者在门户「插件市场」提交一个
版本，审核通过后要合进主仓库、跟下一个主程序版本一起发；审核表单里的
「从主程序哪个版本起包含」（`since_version`）就是这么来的。

后果：

- 开发者改一行，客户要等主程序发版、再在线更新才拿得到。
- 主程序每次发版都可能带着别人的代码，审核和责任边界不清。
- 客户没买的付费插件代码也在二进制里，只靠授权闸门挡着。

目标：**第三方插件独立开发、独立部署、独立更新，主程序不重新打包**；
官方内置插件维持现状不动。

## 2. 选型

| 路线 | 做法 | 结论 |
|---|---|---|
| Go 动态库 `.so` | 主程序 `plugin.Open` 加载 | 否决。插件必须与主程序**完全相同**的 Go 版本、相同依赖版本编译，差一点就加载失败；只支持 Linux；第三方对不齐 |
| **进程外插件** | 插件是独立 HTTP 服务，主程序按契约调它 | **采用**。仓库已有先例：开通渠道的「HTTP 开通驱动」（`plugins/provisioner/httpdriver.go`，契约见 `provisioner-http-driver.md`）就是这个模式，第三方任何语言都能写 |
| WASM 插件 | 插件编译成 WebAssembly，主程序内嵌运行时 | 理想形态（沙箱、跨语言、热更新），但要逐项开放宿主能力、工具链不成熟，本期不做，留作 P2 探索 |

## 3. 总体架构

```
                    ┌──────────────── 主程序 smart ────────────────┐
后台「插件管理」 ──▶ │ external_plugins 表（slug/type/地址/密钥/清单缓存）│
                    │        ↓ 启动/变更时注册                          │
                    │ pkg/plugin 注册表 ◀── ExternalPlugin 适配器        │
                    │   （实现 PaymentPlugin / NotificationPlugin /     │
                    │     CaptchaPlugin / RealNamePlugin / Provisioner）│
                    └───────────────┬──────────────────────────────┘
                                    │ HTTPS + HMAC 签名（沿用 httpdriver v2）
                                    ▼
                    ┌──── 第三方插件服务（任意语言，开发者自己部署/更新）────┐
                    │ GET /manifest   自述：name/type/version/config_schema  │
                    │ POST /<动词>    按插件类型的契约响应                   │
                    └──────────────────────────────────────────────────┘
                                    ▲
                    门户插件市场：登记 delivery=external 的插件，分发
                    清单地址 / Docker 镜像 / 文档；版本与更新日志走现有提交审核
```

要点：

1. **主程序侧只有一份通用适配器**（每种插件类型一个），不再为每个第三方插件写 Go 代码。
2. **插件是无状态服务**：后台填的配置（商户号、密钥…）存在主程序，每次请求随
   body 下发；插件不必自己存库，开发门槛最低。
3. **清单自述**：插件服务 `GET /manifest` 返回与 `plugin.Manifest` 同形状的 JSON
   （name、type、title、version、config_schema、product_param_schema…），后台插件
   配置页照现有方式动态渲染表单，一行前端不用改。
4. **版本 = 清单里的 version**：主程序定期拉一次清单，和市场登记的最新版本比对，
   提示"插件有新版本，请在插件服务侧升级"。客户端永远不需要重新打包。

## 4. 契约设计

### 4.1 通用部分（所有类型共用）

- 传输：`POST {base_url}{path}`，`Content-Type: application/json`，不跟随重定向，
  响应体上限 4MB，超时默认 30s（清单可声明每个动词的超时上限）。
- 签名：**原样沿用 HTTP 开通驱动 v2**——`X-Smart-Timestamp` / `X-Smart-Nonce` /
  `X-Smart-Signature = hex(HMAC-SHA256(secret, ts.method.path.nonce.rawBody))`，
  接收方校验 ±300s 时间窗 + nonce 去重。已经对接过开通驱动的开发者零学习成本。
- 信封：`{"code":0,"message":"","data":{...}}`，`code != 0` 为失败，`message`
  原话回给运营（走 `utils.ErrorDetail`）。
- 契约版本：请求头 `X-Smart-Contract: 1`；清单里 `contract` 字段声明支持的版本，
  不匹配时后台登记阶段就报错。
- 配置下发：每个请求 body 顶层带 `config`（后台为该插件填的键值，`Secret`
  字段也在内，所以**只允许 HTTPS**，`http://` 只在 `APP_PROJECT_ENV != production`
  放行）。
- 健康：`GET /health` 返回 200；后台插件列表显示在线/离线，离线的支付渠道自动
  从结账页下线并告警（不能让客户点"去支付"撞 502）。
- 幂等：所有动词都可能重试，以调用方给的单号（`out_trade_no` / `instance_no` /
  `message_id`）判重。

### 4.2 各类型的动词映射

主程序侧的 Go 接口一一映射成动词，入参出参就是现有结构体的 JSON 形态
（字段名 snake_case），不另造一套。

**支付 `type=payment`**（对应 `plugin.PaymentPlugin`）

| 动词 | 入参 | 出参 |
|---|---|---|
| `/payment/create` | `PaymentRequest`（subject、out_trade_no、amount、currency、base_amount、notify_url、return_url） | `PaymentResult`（pay_url、qr_content、charged_amount、charged_currency、instructions、manual） |
| `/payment/verify-callback` | 网关回调原始 `headers` / `query` / `body`（base64） | `PaymentNotify`（paid、out_trade_no、gateway_trade_no、total_amount、raw） |
| `/payment/refund` | `RefundRequest` | `{gateway_refund_no}` |
| `/payment/query` | `{out_trade_no}` | `PaymentQueryResult` |

回调链路：网关 → 主程序现有入口 `/api/v1/payments/<slug>/notify` → 原样转发给
插件 `/payment/verify-callback` 验签 → 主程序照旧核金额、入账、应答网关。插件不
需要公网回调地址，也拿不到账务数据。`amount_verifier`（USDT 那种"到账数量核对"）
作为可选动词 `/payment/verify-amount`。

**通知 `type=notification`**（`NotificationPlugin`）：`/notify/send`，入参
`NotifyMessage`。

**验证码 `type=captcha`**（`CaptchaPlugin`）：`/captcha/client-config`（公开参数，
主程序会原样给访客，插件不得放密钥）、`/captcha/challenge`、`/captcha/verify`
（一次性由插件保证）。

**实名 `type=realname`**（`RealNamePlugin`）：`/realname/init`、
`/realname/certify-url`、`/realname/query`。

**开通 `type=provisioner`**：已有契约（`/provision` … `/status` 与 v1.1/v1.2
进阶动词）不动，只补 `/manifest` 与 `/health`，并把「HTTP 开通驱动」纳入同一套
外部插件登记方式（现在它是单实例插件 + `provisioner_endpoints` 多接入点，保留）。

**功能模块 `type=addon` / 页面模板 `type=template`**：本期不纳入（它们要改前端
或注入页面，不是纯后端动词能表达的）。

### 4.3 清单 `GET /manifest`

```json
{
  "contract": 1,
  "name": "stripe",             // 全局唯一，与市场 slug 一致
  "type": "payment",
  "title": "Stripe",
  "version": "1.2.0",
  "author": "…", "description": "…", "homepage": "…",
  "config_schema": [ {"key":"secret_key","label":"Secret Key","type":"password","required":true,"secret":true} ],
  "product_param_schema": [],
  "capabilities": ["refund","query"],      // 可选动词，缺的主程序不调
  "timeouts": {"payment/create": 20}
}
```

## 5. 主程序改动

| 模块 | 改动 |
|---|---|
| `pkg/plugin` | 新增 `external.go`：`ExternalPlugin` 结构体按清单 `type` 实现对应接口（一个类型一个 Go 文件：`external_payment.go` …）；注册表支持**运行时注册/注销**（现在只有 `init()` 时 `Register`），并发安全 |
| 新表 `external_plugins` | `slug`、`type`、`base_url`、`secret`（加密存）、`manifest`（jsonb 缓存）、`version`、`enabled`、`last_seen_at`、`health`。演示站清理清单归类 |
| `pkg/plugin/manager.go` | `Config/SetConfig/IsEnabled` 对外部插件同样生效（配置仍存现有 plugin 配置表，键 = slug） |
| 后台「插件管理」 | 新按钮「添加外部插件」：填地址 + 密钥 → 主程序拉 `/manifest` 校验签名与契约版本 → 登记；列表多一列"来源：内置 / 外部"、在线状态、清单版本；"检查更新"按钮 |
| 市场 `plugin-market` | 市场条目 `delivery=external` 时，「安装」= 预填清单地址/镜像说明，跳到"添加外部插件"；`describe` 的状态多一个 `offline` |
| 授权 | `NeedsLicense` 逻辑不变（slug 与市场一致）；`FreePlugins` 白名单只对内置插件有意义，外部插件是否付费完全看市场 |
| 回调路由 | `/api/v1/payments/:gateway/notify` 已按插件名分发，外部 slug 自动落到适配器 |
| 错误码 | 新增一段 `外部插件不可达 / 清单无效 / 契约版本不匹配 / 签名错误` |
| CLI | `smart plugin-check <base_url> <secret>`：开发者本地自检清单、签名、各动词的返回形状——不用先装一套 smart |
| 文档 | `docs/external-plugin-contract.md`（对外，进开发者文档包）；开通驱动文档并入 |

不动的：内置插件、`plugins/` 目录、现有插件配置页、授权闸门。

## 6. 门户（auth）改动

- `plugins` 表加 `delivery`（`builtin` | `external`，默认 builtin）、
  `manifest_url`、`docker_image`、`install_doc`。
- 提交审核流程复用：`external` 插件审核通过时**不再要求** `since_version`
  （改为要求 `contract` 版本与 `manifest_url` 可访问）；审核员用同一个
  `smart plugin-check` 跑一遍。
- 门户插件详情页：external 的显示"部署方式：自托管服务（Docker 镜像 xxx）"、
  最新版本、更新日志（现有）。
- `/v1/market/plugins` 出参带 `delivery` / `latest_version`，主程序据此提示更新。

## 7. 开发者流程

1. 在门户注册开发者，新建插件条目（选类型、填 slug）。
2. 用参考实现起步（提供 **Go** 和 **PHP** 两个模板仓库：清单、签名校验、每个动词
   的空实现、Dockerfile、`docker-compose.yml`）。
3. 本地 `smart plugin-check http://localhost:9000 <secret>` 全绿。
4. 门户「提交版本」：版本号、更新日志、Docker 镜像地址或源码地址。
5. 审核通过 → 上架。客户在后台「添加外部插件」或从市场点安装，填自己的地址与密钥。
6. 更新：开发者发新镜像、`/manifest` 的 version 变了即可；客户端主程序下次检查
   时提示"插件有新版本"，客户在自己的插件服务上升级（`docker pull` 一下），
   **主程序不动**。

## 8. 安全与可用性

- 密钥只在主程序后台配置，随请求下发，只走 HTTPS；插件服务日志里不得打印 `config`。
- 主程序侧对插件响应做形状校验（金额必须是两位小数字符串、`external_id` 非空…），
  不信任插件返回。
- 插件离线：支付渠道自动从结账页下线并告警；通知渠道失败走现有重试；开通失败
  走现有"尽力而为 + 对账"语义。
- 多一跳网络：支付创建 / 验证码校验在 100ms 量级可接受；开通类本来就是秒级。
- 客户机与插件服务的网络由客户自己保证（可同机 Docker）。

## 9. 分期与工作量

| 阶段 | 内容 | 估时 |
|---|---|---|
| P0 | 契约文档；`ExternalPlugin` 适配器（payment / notification / captcha）；`external_plugins` 表与后台"添加外部插件"；`smart plugin-check`；Go 参考实现（一个假支付渠道）；单测 + 真机联调 | 8–10 个工作日 |
| P1 | realname 类型；门户 `delivery=external` 登记与一键安装；版本更新提示；PHP 参考实现；开通驱动并入同一登记方式 | 4–5 个工作日 |
| P2 | WASM 可行性验证（不承诺） | 另议 |

P0 完成即可让第三方开始开发支付/通知/验证码类插件；P1 完成才有完整的市场闭环。

## 10. 待拍板

1. 配置托管方式：**主程序保存、请求下发**（本方案）还是插件自己存？前者门槛低、
   后者插件能有自己的后台。建议前者，需要自有后台的插件可以把"后台地址"
   放进清单，主程序只做个链接。
2. 外部插件是否允许 `http://`：建议仅非生产环境放行。
3. 参考实现语言：Go + PHP（魔方生态开发者多用 PHP），要不要加 Node。
4. 现有「HTTP 开通驱动」是否在 P1 并入外部插件体系（会改后台入口，老配置要迁移）。


---

## 落地状态（2026-09-09）

- 进程外插件 P0 与 WASM 插件 P0 均已实现（smart 主干），两套共用 `pkg/extplugin` 的清单、动词与四类适配器，
  WASM 通过 `pkg/wasmhost`（wazero）+ `pkg/wasmplugin` 接入；Go SDK 在 `sdk/wasm/go/smartplugin`。
- 对外契约与示例：`docs/external-plugin-contract.md`、`docs/examples/external-plugin-go`、`docs/examples/wasm-plugin-go`。
- 运营给 WASM 插件签名：`go run ./tools/signrelease -key release-key.pem -pkg x.wasm -version <清单 version>`，
  把签名与包地址登记为 auth 发布记录（kind=plugin, slug=插件标识），客户端即可「从市场安装 / 检查更新」。
- 未做（P1）：门户插件条目的 `delivery` 字段与一键安装入口；PHP 参考实现；开通驱动并入同一登记方式。
