# 进程外插件契约 v1

> 对外文档，门户「开发者文档 → 进程外插件」同内容。主程序实现见 `pkg/extplugin`，
> 参考实现见 `docs/examples/external-plugin-go`，自检工具 `smart plugin-check`。

进程外插件是**你自己部署的一个 HTTP 服务**。紫薇 IDC 业务管理系统主程序按本契约签名调用它，
不需要把你的代码编进主程序：你发新版、主程序不用重新打包。支持的插件类型：
`payment`（支付）、`notification`（通知）、`captcha`（验证码）、`realname`（实名）。
开通（provisioner）类继续用「HTTP 开通驱动」契约；域名注册商（`registrar`）的动词见 `docs/registrar-plugin.md`。

## 1. 接入步骤

1. 实现 `GET /manifest`、`GET /health` 和你的类型对应的动词（第 4 节）。
2. 本地自检：`smart plugin-check http://127.0.0.1:9000 <密钥> --smoke --config k=v`
   （检查清单、健康、签名、重放拒绝，`--smoke` 会真的调一遍动词）。
3. 客户在后台「插件管理 → 添加外部插件」填地址与密钥，登记后在插件列表启用并填参数。
4. 发新版：改清单里的 `version`，客户在后台点「刷新清单」即可，主程序不动。

## 2. 传输与签名

- 每个动词是 `POST {base_url}{path}`，`Content-Type: application/json`；清单与健康是 `GET`。
- 不跟随重定向；响应体最大 4 MB；超时默认 30 秒，清单 `timeouts` 可按动词声明（≤ 180）。
- 生产环境 `base_url` 必须是 `https://`（配置与密钥随请求下发）；本机回环地址（字面的 127.0.0.0/8、::1 或 localhost，
  与主程序同机 Docker 跑的插件）例外——只认字面 IP，`127.x.example.com` 这类域名不算。
- 主程序发请求前会解析 `base_url` 的主机名并拒绝内网/保留网段（云元数据、10/8 等），连接钉死在解析出的 IP 上。
- 签名密钥至少 16 位；建议用 32 位以上的随机串。
- 主程序每 5 分钟探一次 `/health`；探活失败的**支付**插件会自动从客户结账页的支付方式里隐藏，恢复后自动回来。
- 请求头：

| Header | 值 |
|---|---|
| `X-Smart-Contract` | `1` |
| `X-Smart-Timestamp` | Unix 秒 |
| `X-Smart-Nonce` | 每次请求随机的 32 位十六进制串 |
| `X-Smart-Signature` | `hex(HMAC-SHA256(secret, ts + "." + METHOD + "." + urlPath + "." + nonce + "." + rawBody))` |

`METHOD` 大写；`urlPath` 是你从请求行读到的完整路径（含 `base_url` 里的前缀）；GET 的 `rawBody` 为空。

你**必须**：常量时间比较签名；拒绝 ±300 秒以外的时间戳；在窗口内对 nonce 去重
（同一 nonce 第二次直接拒）。`plugin-check` 会用错误密钥和重放各试一次，不合规不通过。

## 3. 信封

请求体（动词）：

```json
{
  "config": {"merchant_id": "…", "api_key": "…"},   // 后台为本插件填的配置，键集 = 清单 config_schema
  "args":   { …动词入参… },
  "ctx":    {"contract": 1}
}
```

响应固定 HTTP 200：

```json
{"code": 0, "message": "", "data": { … }}
```

`code != 0` 为失败，`message` 会**原话**显示给运营/客户（写人能看懂的话）。
HTTP 非 2xx 也当失败。插件应是无状态的：不要把 `config` 存下来，也不要打进日志。

## 4. 清单 `GET /manifest`

```json
{
  "contract": 1,
  "name": "stripe",                // 全局唯一：小写字母开头，只含小写字母/数字/下划线，与市场 slug 一致
  "type": "payment",               // payment | notification | captcha | realname
  "title": "Stripe",
  "version": "1.2.0",
  "description": "…", "author": "…", "homepage": "…",
  "config_schema": [
    {"key":"secret_key","label":"Secret Key","type":"password","required":true,"secret":true,"help":"…"}
  ],
  "capabilities": ["refund", "query"],   // 可选动词，缺的主程序不调
  "timeouts": {"payment/create": 20},
  "requires_license": false             // 启用是否需要授权证书含本 slug
}
```

`config_schema` 的 `type`：`text` / `password` / `textarea` / `select`（带 `options`）/ `switch`；
`secret: true` 的字段后台不回显。也接受用信封包起来的清单（`data` 里是清单）。

`GET /health` 返回 2xx 即在线；主程序每 5 分钟探一次，离线的支付渠道会从结账页隐藏。

## 5. 动词

### 5.1 支付 `payment`

| 动词 | `args` | `data` |
|---|---|---|
| `/payment/create` | `subject, out_trade_no, amount, currency, base_amount, notify_url, return_url` | `pay_url`（浏览器能整页打开的 http(s) 跳转链接，主程序会校验）、`qr_content`（要让手机扫的二维码内容；只给它不给 `pay_url` 时，控制台在页面里画二维码，即 `pay_mode=qrcode`）、`charged_amount`、`charged_currency`（你实际向网关收的金额与币种；换过币才填）、`instructions`（付款指引，线下类填）、`manual`（true = 无自动回调，需人工确认） |
| `/payment/verify-callback` | `form`（表单参数）、`header`、`body_base64`（网关回调原始 body） | `paid, out_trade_no, gateway_trade_no, total_amount, merchant_app_id, merchant_id` |
| `/payment/refund`（能力 `refund`） | `out_trade_no, refund_no, amount, total_amount, reason` | `gateway_refund_no` |
| `/payment/query`（能力 `query`） | `out_trade_no` | `paid, gateway_trade_no, total_amount` |
| `/payment/verify-amount`（能力 `verify_amount`） | `out_trade_no, local_amount, notified_amount` | 空；不通过回非零 code |

`return_url` 是客户端传来的，主程序清洗过再给插件：只会是空串或 http / https 的完整地址，`&` 已经换成 `%26`。

没声明 `refund` 的渠道：退款默认退到客户余额；管理员仍选原路退回时，主程序只登记退款单，并提示管理员自己打款。

回调链路：网关 → 主程序 `/api/v1/payments/<你的 name>/notify` → 原样转给 `/payment/verify-callback`
验签并解析 → 主程序核金额、入账、应答网关。你的服务不需要公网回调地址。
`notify_url` 由主程序按配置文件里的本站域名（`APP_LICENSE_DOMAIN`）拼出来；拼不出来时主程序不会调
`/payment/create`，直接拒绝下单并提示站长去填本站域名（2.6.0.2 起，不再按请求的 Host 推导）。
`amount` 是两位小数字符串，`currency` 是订单结算币种；网关只收某一币种时自己换算并回填 `charged_*`。
`/payment/create` 会重试，以 `out_trade_no` 判重。
`/payment/query` 查到网关那边**没有这笔单**（客户没打开过付款页、没扫过码）时回 `paid: false`，不要回非零 code：
主程序把非零 code 当成「暂时查不清」，客户换付款方式时会被挡住、订单过期后要等 24 小时才取消（2.6.3.1 起）。

### 5.2 通知 `notification`

`/notify/send`：`args = {to, subject, content, html, vars, extra}`，成功回 `code: 0`。

### 5.3 验证码 `captcha`

| 动词 | 说明 |
|---|---|
| `/captcha/client-config` | 回 `{mode: "widget"|"challenge", params: {…}}`，会**原样给到访客**，不要放密钥 |
| `/captcha/challenge`（能力 `challenge`） | 回 `{id, kind, image, prompt, thumb, width, height, expires_in}` |
| `/captcha/verify` | `args = {id, answer, token, client_ip}`；必须一次性：同一 id/token 第二次核验要失败 |

### 5.4 实名 `realname`

| 动词 | `args` | `data` |
|---|---|---|
| `/realname/init` | `outer_order_no, cert_name, cert_no, return_url` | `certify_id` |
| `/realname/certify-url` | `certify_id` | `url` |
| `/realname/query` | `certify_id` | `done, passed, fail_reason, identity_info` |

### 5.5 开通 `provisioner`

动词就是「HTTP 开通驱动」契约（`docs/provisioner-http-driver.md`：`/provision` `/suspend` `/unsuspend`
`/terminate` `/change-plan` `/status` 与可选的快照/备份/防火墙/控制台等），只需再加 `GET /manifest`
（`type: "provisioner"`）与 `GET /health`。作为外部插件登记后，商品的资源类型直接选它的标识，
不必再手工配置 httpdriver 接入点；`timeouts.provision` 即开通超时秒数。

**开通必须按 `instance_no` 判重，否则重试会重复建机。** 平台对开通类外部插件的开通、变配按「能安全重试」处理
（2.6.3.1 起）：请求发出去以后没拿到结果（超时、回包出错、平台中途重启）会自动重试。转售型实现（收到请求再去
自己的上游下单）尤其要先按 `instance_no` 找已有的那台；`/change-plan` 按绝对值设规格。详见
`provisioner-http-driver.md`「幂等要求」。

## 5.6 参考实现

| 类型 | 语言 | 路径 |
|---|---|---|
| 支付 | Go（仅标准库） | `docs/examples/external-plugin-go` |
| 支付 | PHP（无框架，`php -S` 即可） | `docs/examples/external-plugin-php` |
| 支付 | Node.js 18+（无依赖） | `docs/examples/external-plugin-node` |
| 通知 / 验证码 / 实名 / 开通 | Go（一个程序，`PLUGIN_TYPE` 选类型） | `docs/examples/external-plugin-go-kit` |

每个示例都能被 `smart plugin-check … --smoke` 全项通过，可直接当起点。

## 6. 与 HTTP 开通驱动的关系

签名、信封、幂等要求与开通驱动 v2 完全一致；开通类动词见 `provisioner-http-driver.md`。
一个服务可以同时实现两套（用不同的 `base_url` 前缀登记）。

## 7. 版本与更新

- 插件版本 = 清单 `version`。改了就发新版，客户后台「刷新清单」拿到新版本与新配置项。
- 契约版本 `contract` 目前为 1；主程序不匹配时登记阶段直接拒绝。
- 门户插件市场登记为「外部插件」后，客户从市场安装时会预填你的地址说明。

## 8. WASM 插件（客户零部署）

同样的清单、动词、信封，但插件不是 HTTP 服务，而是一个 `.wasm` 文件：客户在后台上传或从
门户市场一键安装，主程序内嵌运行时（wazero）在沙箱里跑它。插件没有网络与文件系统，只能
调宿主开放的几个函数。适合支付网关、短信、验证码、实名这类"对接一个外部 API"的插件。

### 8.1 用 Go SDK 写（推荐）

把仓库 `sdk/wasm/go/smartplugin` 目录复制进你的模块，Go 1.25+：

```go
import "yourmodule/smartplugin"

func init() {
    smartplugin.SetManifest(map[string]any{
        "contract": 1, "name": "stripe", "type": "payment", "title": "Stripe", "version": "1.0.0",
        "config_schema": []map[string]any{{"key": "secret_key", "label": "Secret Key", "type": "password", "required": true, "secret": true}},
        "capabilities": []string{"refund", "query"},
        "host_allow":   []string{"api.stripe.com"},          // 宿主 HTTP 只放行这些域名
    })
    smartplugin.Handle("payment/create", func(env smartplugin.Envelope) (any, error) {
        var a struct{ OutTradeNo, Amount, Currency string }
        _ = env.Bind(&a)                                     // 动词入参（字段名同 HTTP 契约）
        resp, err := smartplugin.HTTP(smartplugin.HTTPRequest{Method: "POST", URL: "https://api.stripe.com/v1/…",
            Headers: map[string]string{"Authorization": "Bearer " + env.Config["secret_key"]}, Body: body})
        …
        return map[string]any{"pay_url": url, "charged_amount": a.Amount, "charged_currency": a.Currency}, nil
    })
}
func main() {}
```

```bash
GOOS=wasip1 GOARCH=wasm go build -buildmode=c-shared -o stripe.wasm .
smart plugin-check stripe.wasm --smoke --config secret_key=sk_test_…
```

完整示例：`docs/examples/wasm-plugin-go`。

### 8.1b 用 Rust SDK 写

把仓库 `sdk/wasm/rust/smartplugin` 复制进你的仓库，`Cargo.toml` 里 `crate-type = ["cdylib"]`、
`smartplugin = { path = "…" }`；`lib.rs`：

```rust
smartplugin::init!(|| {
    smartplugin::set_manifest(serde_json::json!({ "contract": 1, "name": "stripe", "type": "payment",
        "title": "Stripe", "version": "1.0.0", "config_schema": [...], "host_allow": ["api.stripe.com"] }));
    smartplugin::handle("payment/create", |env| { /* env.arg("amount"), env.cfg("secret_key"), smartplugin::http(...) */ Ok(serde_json::json!({"pay_url": "…"})) });
});
```

```bash
rustup target add wasm32-wasip1 && cargo build --release --target wasm32-wasip1
smart plugin-check target/wasm32-wasip1/release/<crate>.wasm --smoke
```

产物一两百 KB。完整示例：`docs/examples/wasm-plugin-rust`。

### 8.2 宿主能力（SDK 封装）

| 函数 | 作用 | 约束 |
|---|---|---|
| `HTTP(req)` | 发 HTTP 请求 | 域名必须在清单 `host_allow`（精确，或 `.example.com` 匹配子域）；不跟随重定向；响应 ≤ 4MB；超时 ≤ 60s；生产环境不能访问内网地址 |
| `Log(level, msg)` | 写主程序日志（带插件名前缀） | 单条 ≤ 2000 字 |
| `KVGet / KVSet(key, value, ttl)` | 插件自己的小型持久化（一次性 token、汇率快照、幂等记录） | 按插件隔离；键 ≤ 256 字节，值 ≤ 64KB |
| `NowMillis()` / `Random(n)` | 时间与随机数 | — |

没有的：文件、socket、环境变量、数据库、调用其它插件。每次调用一个新实例，内存不跨请求；
默认内存上限 64MB、超时 30 秒（清单 `timeouts` 可按动词调整，≤ 180）。

### 8.3 底层 ABI（不用 Go SDK 时）

导出 `smart_alloc(size u32) -> ptr u32` 与 `smart_call(name_ptr, name_len, in_ptr, in_len) -> u64`
（返回 `ptr<<32 | len`，指向结果 JSON `{"ok":true,"data":…}` / `{"ok":false,"message":"…"}`）。
`smart_call("manifest", "")` 返回清单；其它动词名同 HTTP 契约去掉前导斜杠（如 `payment/create`），
入参是信封 `{config, args, ctx}`。导入模块 `smart`：`host_http(ptr,len)->u64`、`host_log(level,ptr,len)`、
`host_kv_get(ptr,len)->u64`、`host_kv_set(ptr,len)->i32`、`host_now()->i64`（毫秒）、`host_random(ptr,len)`；
指针返回值同样是 `ptr<<32|len`，内存由插件的 `smart_alloc` 分配。模块须是 wasip1 reactor（有 `_initialize`）。

### 8.4 签名、发布与安装

- 客户端安装前校验 **Ed25519 发布签名**（与主程序在线更新同一把公钥、同一签名格式：
  对 `smart-update-v1\n<版本>\n<sha256>` 签名）。生产环境未签名或签名无效的包**装不上**；
  只有 `APP_PROJECT_ENV=local` 的开发机例外。
- 发布流程：开发者在门户「插件市场」提交版本并上传 `.wasm` → 审核通过后由运营用
  `scripts/publish-plugin.sh x.wasm` 一条命令签名、上传、登记为该插件的发布版本（`kind=plugin`）
  → 市场条目的交付方式设为 WASM 后，客户在后台「插件市场」看到「可一键安装」并直接点「安装」，
  或在「安装 WASM 插件 → 从市场安装」填插件标识，之后用「检查更新 / 升级」拿新版本。
  开发者也可以把 `.wasm` 与签名直接交给客户，客户上传安装。
- 门户市场条目的「交付方式」：随主程序 / 外部服务（HTTP 插件，客户端提示去「添加外部插件」并显示
  你填的安装说明）/ WASM（可一键安装）。HTTP 插件登记了发布版本后，客户端「检查更新」会提示有新版本。
- 同一标识再次安装即升级：文件与版本替换，启用状态与后台配置保留；旧文件删除。

### 8.5 两种方式怎么选

| | HTTP 服务插件 | WASM 插件 |
|---|---|---|
| 客户部署 | 自己跑一个服务 | 零部署，后台上传/市场安装 |
| 语言 | 任意（PHP 也行） | Go 1.25（SDK 现成）、Rust/TinyGo（按 8.3 ABI） |
| 能做的事 | 什么都能做（存库、后台、定时任务） | 只能调宿主开放的能力 |
| 更新 | 你自己发新版，客户点「刷新清单」 | 门户发版，客户点「升级」 |
