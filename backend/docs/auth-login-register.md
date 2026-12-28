# 登录 / 注册 / 人机验证

后台「系统管理 → 登录注册设置」（`site_configs` 的 `auth` 分组）控制登录方式、注册要求与验证码策略；
验证码本身是插件类型 `captcha`（插件管理 → 人机验证）。

## 设置项（`auth.*`）

| 键 | 含义 | 默认 |
|---|---|---|
| `login_password` / `login_email_code` / `login_sms_code` | 三种登录方式开关；验证码登录还要求对应的通知插件（email / sms）已启用。关闭密码登录时后台会提示有多少正常账号既没绑手机号也没绑邮箱（`GET /api/v1/admin/auth/contactless-users`，只绑了第三方登录的单列） | true / true / true |
| `login_code_auto_register` | 验证码登录时，未注册的手机号 / 邮箱核过码直接建号。某个渠道实际生效 = 开关 + `register_enabled` + 该渠道的验证码登录开着 + `register_require` 能被这一个渠道满足（短信：none / phone / either；邮件：none / email / either；both 都不行）。**打开后发码前的人机验证强制开启**（等同 `captcha_send_code=true`，后台页面把那个开关锁成开） | false |
| `register_enabled` | 开放注册 | true |
| `register_require` | 注册强制绑定：`none` / `email` / `phone` / `either` / `both` | none |
| `captcha_provider` | 验证码插件名；空 = 第一个已启用的 captcha 插件，都没启用则用内置 `smart_captcha` | 空 |
| `captcha_login` / `captcha_register` / `captcha_send_code` / `captcha_admin_login` | 各场景是否要人机验证（`APP_SECURITY_CAPTCHA_LOGIN_ENABLED=true` 仍会强制登录+注册；`login_code_auto_register` 打开时 `captcha_send_code` 强制为真） | false / false / true / false |
| `code_ttl_minutes` / `code_send_interval` / `code_daily_limit` / `code_length` | 邮件/短信验证码有效期、重发间隔、单目标日上限、位数 | 10 / 60 / 10 / 6 |
| `agreement_required` | 登录/注册必须勾选用户协议（协议 = 「网站公告」分类 `agreement`「协议条款」的已发布文章，有几篇列几篇；没有文章时不显示也不校验） | true |

读取带 10s 缓存（`biz/service/authsetting`），后台保存接口会立即失效缓存。

## 验证码插件（`pkg/plugin/captcha.go`）

- `smart_captcha`（内置，`pkg/captcha`）：题型 digit / alpha / alnum / chinese / math / click（点选相同图形）/ mixed，位数、尺寸、干扰、大小写、有效期可配；答案存平台缓存（redis 时跨实例）。
- `geetest`（极验 v4）：`captcha_id` 下发前端，`captcha_key` 服务端加签核验；`fail_open` 控制极验服务异常时是否放行。
- `turnstile`（Cloudflare）：`site_key` / `secret_key`。

两种渲染模式：`challenge`（服务端出题，随业务请求带 `captcha_id` + `captcha_code`；点选题答案为 `"x,y;x,y"` 题面像素坐标）、
`widget`（厂商小组件，带 `captcha_token`；极验的 token 是 `getValidate()` 的 JSON）。校验一律一次性。
前端组件：`src/components/smart/captcha/CaptchaBox.vue`；商店模板 `login.html` 内置同等逻辑。

## 接口

| 接口 | 说明 |
|---|---|
| `GET /api/v1/auth/options` | 登录页渲染信息：可用登录方式（`login.password / email_code / sms_code`，以及各渠道自动注册是否生效 `login.auto_register_sms / auto_register_email`）、注册要求、各场景验证码开关与渲染配置 |
| `GET /api/v1/auth/captcha`（旧 `GET /api/v1/captcha`） | 出题；widget 模式只回渲染配置 |
| `POST /api/v1/captcha/verify` `{id, answer \| token}` | 单独判题（一次性） |
| `POST /api/v1/auth/send-code` `{channel?, target, scene: login\|register\|reset}` | 发邮件/短信验证码。登录/找回密码场景目标未绑定时**静默成功**（防枚举）；例外：登录场景且该渠道自动注册生效时，未绑定的目标也真发（同样受单目标间隔 / 日上限 / 单 IP 小时上限约束）。注册场景已占用回 30057/30058 |
| `POST /api/v1/auth/reset-password` `{channel?, target, code, new_password}` | 找回密码：改密并让改密前的全部令牌失效；目标未绑定/码错统一 30053 |
| `POST /api/v1/auth/login/code` `{channel?, target, code, ref?}` | 验证码登录，返回 `{token, expire}` 并写 Cookie；失败统一 30053。目标没有账号且自动注册生效时：核码 → 风控（IP + 该手机号 / 邮箱黑名单、同 IP 注册频控）→ 建号（用户名 `u_` + 8 位随机小写字母数字，昵称为打码手机号或邮箱 @ 前部分，无密码）→ 推广码绑定（`ref`）→ 登录审计 `login_type=5` → 发布 `user.registered`（`via=code_login`）。号码属于已注销账号回 30068（手机号）/ 30069（邮箱） |
| `POST /api/v1/auth/login` | 密码登录，账号可填用户名 / 邮箱 / 手机号 |
| `POST /api/v1/auth/register` | 新增可选 `email` + `email_code`、`phone` + `sms_code`（按 `register_require` 强制） |
| `POST /api/v1/user/contact/send-code` / `bind` | 已登录用户绑定/换绑邮箱、手机号（`GET /api/v1/user/me` 返回脱敏的 `email` / `phone` 与 `has_password`） |
| `POST /api/v1/tenant/contact/send-code` `{channel: email\|sms, target}` | 客户在「基本信息」里改联系邮箱 / 联系电话之前收验证码（场景 `contact`，和绑定登录方式的码不通用）；要过发码人机验证。`data.need_code=false` 表示和现在的、或和主账号绑定的一样，不用验证。保存走 `PUT /api/v1/tenant`，带 `contact_email_code` / `contact_phone_code`；没带回 60059 / 60060，填错回 30053。该渠道没启用时允许不带码保存，标成没核过（`extra.contact_unverified`），不往上面发通知 |
| `POST /api/v1/user/password/init/send-code` `{channel?}` | 无密码账号（验证码自动注册 / 第三方登录建的号）设置密码前发码：只发到账号已绑定的手机号 / 邮箱（留空优先短信），场景 `set_password`；已有密码回 30070，没绑联系方式回 30072 |
| `POST /api/v1/user/password/init` `{channel?, code, new_password}` | 核码后设置登录密码（强度同注册），成功 30073；**不吊销当前会话**。有密码的账号对 `PUT /api/v1/user/password` 照旧要旧密码，无密码账号调它回 30071 |

登录（密码/验证码）与注册请求在 `agreement_required` 生效时必须带 `agree: true`，否则 30065；
前端勾选框组件 `AgreementCheck.vue`，正文用 `GET /api/v1/announcements/:id` 拉取（Markdown 简单渲染）。
租户工作台的公告列表会过滤掉 `agreement` 分类。

三个建号入口（注册、验证码登录自动注册、第三方首次登录）共用 `auth_service.createUser`：
建号前连软删的行一起查手机号 / 邮箱 / 用户名占用（`users` 上的唯一索引不区分软删），
INSERT 失败时再查一遍把唯一键冲突翻成具体错误码。第三方登录仍不走开放注册 / 人机验证 / 风控 / 推广码。
注册的风控检查现在带上归一化后的邮箱 / 手机号（此前传空串，邮箱 / 手机号黑名单从未生效）。

验证码邮件/短信文案走通知模板事件 `account.verify_code`（变量 `code` / `ttl_minutes` / `purpose` / `tenant_name`）。
`tenant_name` 在这里是称呼：已知账号（登录 / 找回密码 / 绑定 / 设置密码）为昵称（没有则用户名，超过 20 字截断），
注册、自动注册与改联系方式时为「用户」。登录审计 `login_type=4` 表示验证码登录，`5` 表示注册即登录（含验证码自动注册）。

### 阿里云短信

- 模板请选**「通知短信」**类型。「验证码」类型的变量值只能是字母或数字，带中文称呼（`tenant_name`、`purpose`）的
  模板会被整条拒掉（`isv.TEMPLATE_PARAMS_ILLEGAL`）。客户在用的写法：
  「尊敬的某某云用户「${tenant_name}」，您好！您的登录验证码为：${code}，如非本人操作，请忽略本短信。」
- 兜底：阿里云回 `isv.TEMPLATE_PARAMS_ILLEGAL` 时，插件只带值为 `^[A-Za-z0-9]+$` 的变量**重试一次**
  （只用 `${code}` 的验证码模板因此也能发出去）。第一次不预先剔除——通知类模板少传一个用到的变量会
  `isv.TEMPLATE_MISSING_PARAMETERS`。
- 常见错误码在 `pkg/sms/errors.go` 翻成中文（模板 / 签名不可用、签名与模板类型不匹配、手机号不合法、频率限制、
  余额不足、缺变量、变量不合规等），原错误码与 RequestId 保留在括号里，进通知日志与后台「测试发送」提示。
- 插件「默认模板码」只在模板没填渠道模板 ID 时使用，**不要填验证码类模板**。后台「测试发送」走到这个回落时
  会提示「本次使用的是插件默认模板码 XXX」（接口返回 `default_template_code`）。
