# 支付产品：后台按签约勾选，前台按设备自动挑（需求表 #4）

支付宝、微信两个渠道各有好几种「支付产品」，要分别签约或开通。站长签了哪几种，就在后台插件配置里勾哪几种。付款时后端根据设备场景，在勾选的产品里挑最合适的一种；挑不到就退回扫码；连扫码也没勾，就说明这台设备上这个渠道用不了。

代码位置：
- 与具体渠道无关的部分：`pkg/plugin/payproduct.go`，负责设备场景、挑选、建单前的「计划」。
- 两个渠道：`plugins/payment/alipay.go`、`plugins/payment/wechat.go`，产品开关的公共部分在 `plugins/payment/products.go`。
- 网关封装：`pkg/alipay`、`pkg/wechatpay`。

## 1. 产品与配置

| 渠道 | 产品键 | 开关配置键（默认） | 接口 | `pay_mode` | 适用场景 |
|---|---|---|---|---|---|
| 支付宝 | `page` | `product_page`（**1**） | `alipay.trade.page.pay`，`FAST_INSTANT_TRADE_PAY` | `redirect` | 电脑；手机也能付 |
| 支付宝 | `wap` | `product_wap`（0） | `alipay.trade.wap.pay`，`QUICK_WAP_WAY`，`quit_url` 取 `page_url` | `redirect` | 手机浏览器、支付宝 App 内 |
| 支付宝 | `precreate` | `product_precreate`（0） | `alipay.trade.precreate`，产品码看 `precreate_product_code`：`FACE_TO_FACE_PAYMENT`（默认，以前签的当面付）或 `QR_CODE_OFFLINE`（订单码支付） | `qrcode` | 任何场景都能用（在页面里出码） |
| 微信 | `native` | `product_native`（**1**） | `POST /v3/pay/transactions/native` | `qrcode` | 任何场景都能用（在页面里出码） |
| 微信 | `h5` | `product_h5`（0） | `POST /v3/pay/transactions/h5`，`payer_client_ip` 填客户真实 IP，`h5_info.type=Wap`，`h5_url` 后拼 `redirect_url` | `redirect` | 只用于手机浏览器 |
| 微信 | `jsapi` | `product_jsapi`（0）+ `mp_app_secret` + `mp_verify_file` | 先公众号网页授权（`snsapi_base`），再 `POST /v3/pay/transactions/jsapi` | `oauth` → `jsapi` | 只用于微信内 |

- 开关存 `"1"` / `"0"`，和控制台插件配置弹窗里的开关一致。读取时还认 `true`、`on`、`yes`，见 `plugin.SwitchOn`。
- 配置里**没有某个键时按默认值算**。老站升级后插件配置里没有这些键，所以支付宝只用 `page`、微信只用 `native`，和升级前一样。
- 一个产品都没勾时直接报错，不会悄悄退回某个产品。站长可能正是因为没签约才把它取消勾选的。
- 支付宝的「JSAPI 支付」（`alipay.trade.create` + `JSAPI_PAY` + `op_app_id`）官方只开放给小程序，网页用不了，所以没做。

## 2. 设备场景与挑选顺序

设备场景 `scene` 的取值：

| 取值 | 含义 |
|---|---|
| `pc` | 电脑浏览器 |
| `mobile` | 手机浏览器 |
| `wechat` | 微信内置浏览器（包括微信电脑版） |
| `alipay` | 支付宝 App 内 |

前端会带上 `scene`，以前端为准：iPadOS 的 Safari 会把自己报成 Mac，只有前端能认出来。前端没带时，后端按 User-Agent 推断（`plugin.SceneFromUA`）：

| User-Agent 特征 | 判定 |
|---|---|
| 含 `AlipayClient` | 支付宝内 |
| 含 `MicroMessenger`，且不含 `wxwork` | 微信内（企业微信按普通浏览器算） |
| 匹配手机型号 | 手机浏览器 |
| 其余 | 电脑 |

挑选时只在已勾选的产品里，按场景的顺序取第一个（`alipayPrefs` / `wechatPrefs`）：

| 场景 | 支付宝 | 微信 |
|---|---|---|
| 电脑 | page → precreate | native |
| 手机浏览器 | wap → page → precreate | h5 → native |
| 支付宝内 | wap → page → precreate | native |
| 微信内 | precreate → wap → page | jsapi → native |

各渠道的说明：
- 微信会拦截支付宝的页面，所以支付宝在微信里优先出付款码。没勾当面付、在微信里只挑到跳转类产品（`page` / `wap`）时，**不建支付单**，返回 `pay_mode=open_in_browser`，并在 `instructions` 里写好提示，让客户换到浏览器里重新点付款。这样就不会每被微信拦一次就留下一张待支付单。只有请求带了 `page_url` 的新前端才会收到这个结果；老前端不认识这个 `pay_mode`，`pay_url` 又是空的，会被当成「已付清」，所以老前端照旧拿到跳转地址。支付方式列表里，这种情况的支付宝仍标为可用（`product` 是 `page` / `wap`）。
- 微信的 H5 在微信里会报「请在微信外打开订单」，在电脑上拉不起微信，所以 H5 只放手机浏览器。
- JSAPI 只能在微信里用。如果前端没带 `page_url`（老前端），就做不了网页授权，这时跳过 JSAPI 往下挑。

## 3. 接口

### 请求

充值 `POST /api/v1/asset-accounts/recharge` 和订单支付 `POST /api/v1/orders/:id/pay` 都新增三个字段，全部可选：

| 字段 | 说明 |
|---|---|
| `scene` | 设备场景，见上一节 |
| `page_url` | 发起付款的页面地址。**只收本站地址**（host 必须和本次请求的 Host 相同），外站地址直接丢弃。后端会去掉 `code`、`auth_code`、`state`、`scope`、`app_id`、`source` 这几个授权回跳参数 |
| `oauth_code` | 网页授权跳回来时地址栏里的 `code` |

### 应答

| 字段 | 说明 |
|---|---|
| `pay_mode` | 原有取值：`redirect` / `qrcode` / `manual` / `paid`。新增 `jsapi`、`oauth`、`open_in_browser` |
| `instructions` | 原来是线下渠道的付款指引；`pay_mode=open_in_browser` 时放给客户看的提示 |
| `pay_product` | 实际用的产品键；不分产品的渠道为空 |
| `jsapi_params` | 只在 `pay_mode=jsapi` 时有值。微信返回 `appId`、`timeStamp`、`nonceStr`、`package`、`signType`、`paySign`，原样交给 `getBrandWCPayRequest` |

`pay_mode=oauth` 时：`pay_url` 是授权地址，`payment_no` 为空。这一步**不建支付单**，也不冻结组合支付的余额。

`pay_mode=open_in_browser` 时：`pay_url`、`payment_no` 都为空，`instructions` 是提示（比如「微信里打不开支付宝付款页面。请点右上角「···」，选择「在浏览器打开」，在浏览器里重新点付款。」）。这一步同样**不建支付单**、不冻结余额，也不关闭这张订单已有的待支付单。

### 支付方式列表

`GET /api/v1/payment-methods?scene=…` 每一项新增三个字段：`product`、`available`、`hint`。

## 4. 微信 JSAPI 的流程

1. 前端发起付款，带 `scene=wechat` 和 `page_url`。后端返回 `pay_mode=oauth`，`pay_url` 为：
   ```
   https://open.weixin.qq.com/connect/oauth2/authorize?appid=<AppID>&redirect_uri=<page_url>&response_type=code&scope=snsapi_base&state=smartpay#wechat_redirect
   ```
2. 前端整页跳过去。授权是静默的，微信随后跳回 `page_url?code=…&state=smartpay`。
3. 前端看到 `state=smartpay`，把 `code` 作为 `oauth_code` 再调一次付款接口。`code` 5 分钟内有效，只能用一次。
4. 后端调 `GET https://api.weixin.qq.com/sns/oauth2/access_token` 换出 openid，再走 JSAPI 下单，用商户私钥计算 `paySign`（签名原文是 `appId\ntimeStamp\nnonceStr\npackage\n`），返回 `pay_mode=jsapi`。
5. 前端调 `WeixinJSBridge.invoke('getBrandWCPayRequest', jsapi_params, cb)`，然后轮询支付单 / 订单状态。到账以回调 `/api/v1/payments/wechat/notify` 为准。

换 openid 失败时，接口按原因回不同的业务码：

| 业务码 | 什么情况 | 前端怎么做 |
|---|---|---|
| **60815**（`code.PaymentAuthExpired`） | 授权失效：`code` 无效（40029）、已经用过（40163）、过期（42003）、微信繁忙（-1）、换取时网络或应答异常 | 提示「微信授权已失效，请重新点击支付」。客户再点一次，会重新走一遍静默授权 |
| 60632 / 60710（充值失败 / 支付订单失败） | 站长配置错了，比如 AppSecret 不对（40125）、AppID 不对（40013）。这种情况重新授权也换不到，客户点多少次都一样 | 按普通失败显示原话，不要引导客户重试 |

两种情况的应答格式相同：`message` 是文案加上原因，`data.error` 是带 `errcode=…` 的微信原话。这一步都不建支付单。插件那边的判断依据是：错误包了 `plugin.ErrPayAuthExpired`，就算授权失效；具体分类在 `classifyOAuthError` 里。

商户这边要准备的：
- AppID 必须是已认证服务号，并且已经关联到商户号；
- 填写这个服务号的 AppSecret（配置项 `mp_app_secret`）；
- 公众号后台配置网页授权域名；
- 商户平台配置 JSAPI 支付授权目录 `https://本站域名/`（只配到域名时，微信只校验协议和域名）。

网页授权域名的校验文件 `MP_verify_xxx.txt` 不用上传：把文件名填进 `mp_verify_file`，本程序会在根目录直接返回它，内容是文件名中间那一串（`internal/app/mp_verify.go`）。

## 5. 支付单：记录产品、何时复用

- 每张支付单在 `payments.extra` 里记录 `pay_product`，以及付款人摘要 `pay_payer`（sha256 的前 16 位十六进制，不存 openid / IP 原文）。**不加列**。
- 订单的待支付单只有在「渠道 + 产品 + 付款人摘要」都相同时才复用：
  - 同一个商户单号换产品、换付款人再下单，网关会拒（微信 `OUT_TRADE_NO_USED`，支付宝 `ACQ.CONTEXT_INCONSISTENT`）。所以换了就新建一张，旧的由 `closeOtherPendingPayments` 关掉。
  - 升级前没有记录产品的老单，按 `Legacy` 产品（`page` / `native`）算，升级后照样复用。
- 计划带 `Fresh` 的产品每次都新建支付单。目前是支付宝 `precreate`，官方原话是「同样的订单号不能重复多次申请二维码」。
- 复用的单在网关那边下不了单时（码过期、交易已关闭），换一张新单重下一次。
- 回调、查单、退款不分产品：
  - 支付宝统一用 `alipay.trade.query` / `alipay.trade.refund`；
  - 微信统一用 `/v3/pay/transactions/out-trade-no/{no}` / `/v3/refund/domestic/refunds`；
  - 两边的回调地址、验签都和原来一样。

## 6. 给插件开发者：让自己的渠道也分产品

实现两个可选接口：
- `plugin.PaymentPlanner`：`PlanPayment(ctx, req) (*PaymentPlan, error)`，建单前出计划；
- `plugin.ProductLister`：`ProductFor(scene) (product, hint)`，给结账页列支付方式用。

`CreatePayment` 照 `req.Plan` 下单；`req.Plan` 为 nil 时自己现挑一次（plugincheck 之类的直接调用会走这条路）。要指定展示方式时填 `PaymentResult.Mode`，不填就按结果的形状推断（`Presentation()`）。外部插件（HTTP / WASM）的契约这次没有变。

## 7. 测试怎么做的

测试不连真实网关。

支付宝的模拟网关在 `plugins/payment/alipay_gateway_test.go`：
- 按开放平台规则，用应用公钥验请求签名；
- 用「支付宝私钥」签应答和回调。

微信的模拟网关在 `plugins/payment/wechat_gateway_test.go`：
- 按 APIv3 规则，用商户公钥验 `Authorization` 签名；
- 回调用 APIv3 密钥做 AES-256-GCM 加密，再用平台私钥签名；
- 也模拟了公众号换 openid 的接口。

注入方式：
- 支付宝：替换 `pkg/alipay.HTTPClient`；
- 微信：调 `pkg/wechatpay.UseTestGateway`。
