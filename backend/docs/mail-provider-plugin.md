# 企业邮箱服务商插件（契约 v1）

> 面向写企业邮箱服务商插件的开发者。两种写法：
>
> - **进程内 Go 插件**：编进主程序，实现 `pkg/plugin/mailprovider.go` 的接口（如西部数码 `plugins/westcn/mail.go`）。
> - **外部 HTTP 插件**：你自己部署一个 HTTP 服务，按本文第 3 节实现 `/mail/v1/*`，客户在后台登记即可，主程序不用重新打包。
>
> 参考实现：`plugins/mailprovider/mock.go`（测试服务商，全部能力都实现了）、`plugins/mailprovider/external.go`（HTTP 适配器，看它就知道主程序怎么调你）。
> 企业邮箱业务本身的接口见 `docs/mail-api.md`；整体思路与注册商插件（`docs/registrar-plugin.md`）一致。

## 0. 版本

- 进程内接口与外部 HTTP 协议同号，当前 **v1**（`plugin.MailProviderContractVersion = 1`，HTTP 路径前缀 `/mail/v1/`）。
- 插件类型：`plugin.TypeMailProvider = "mail_provider"`。
- 不兼容的改动出 v2（路径 `/mail/v2/`），**v1 至少再保留两个功能版**。一个插件服务可以同时实现两套路径。
- 兼容的改动（加可选字段、加可选能力）不升版本：插件要忽略不认识的入参字段，主程序会忽略不认识的回包字段。

## 1. 平台怎么用你

### 1.1 产品形态与能力

- 计价单位是**用户 × 年**。你声明有哪些**版本**（标准版、Pro、外贸版……），每个版本给三个成本价（每用户每年）：
  首年、续费、加用户 / 升级折算用的单价。平台在后台按版本加价、手填覆盖、上下架。
- 平台最少卖 5 个用户（后台可改），你可以声明更高的下限、上限，版本也可以有自己的范围。
- 客户可以**先买、之后再绑定域名**：没绑定之前平台不会调你，绑定时才调「开通」，到期时间从你开通那天算。
- 一个邮箱在你那边的标识：开通成功时回 `upstream_id`（你没有单独编号的，按域名管理，留空即可）。之后的调用都带
  `{upstream_id, domain}`（`MailRef`）。

必选：版本声明、成本价、查域名能否开通、开通、续费、改用户数（只增）、查任务、查邮箱信息、重置管理员密码、解析记录。
可选（在能力里声明，没声明的平台不调、客户界面不显示）：

| 能力 | 用途 |
|---|---|
| `upgrade_edition` | 升级版本（只升不降，按版本声明的 `upgrade_to` 走） |
| `change_domain` | 已开通的邮箱换绑域名 |

### 1.2 异步模型

开通、续费、改用户数、升级、换绑都是**提交 → 返回上游任务号 → 平台轮询**：

```
平台建任务（mail_tasks）
  → 调提交动词（带 idempotency_key）
       回 status=pending + task_id  → 平台按退避间隔调「查任务」，直到 success / failed
       回 status=success / failed   → 当场出结果（上游本来就同步的，直接这么回，如西部数码）
```

- 轮询间隔：提交后 5 分钟内约 20 秒一次，1 小时内 2 分钟，24 小时内 10 分钟，之后 30 分钟。
- **72 小时**还没结果：平台把任务挂起、通知管理员（不自动退款，因为上游可能最终办成了）。
- 提交 / 查询抛**临时错误**（网络、上游限流、`Temporary=true`、外部插件 `code≠0`）：退避重试（30 秒起翻倍，封顶 30 分钟），
  最多 8 次；从没提交成功的判失败退款，已经提交过的挂起交人工。

### 1.3 幂等

- 每次提交带 `idempotency_key`，格式 `<任务号>-<第几次提交>`（如 `MT1795790205978f961e2-1`）。
  **同一个 key 重复提交必须返回同一个上游任务**，不能再扣一次上游的钱——平台在超时、进程重启后会重发。
- 管理员对「上游余额不足」挂起的任务点重试、客户换一个域名重新绑定时，key 的后缀会 +1（`…-2`）：这是一次新的提交。
- 上游自己不支持幂等的（如西部数码），插件要在本地记 `key → 结果`（外部插件用自己的存储，Go 插件可以用 `plugin_kv` 表），
  并处理「上次调到一半」：重发时先查一下上游是不是已经办成了。

### 1.4 失败分类

失败时给分类码（Go：`*plugin.MailError.Code`；HTTP：回包 `fail_code`），平台据此处理：

| 分类码 | 平台怎么做 |
|---|---|
| `insufficient_funds` | **上游账户余额不足**：不退款，任务挂起，通知管理员；管理员给上游充值后一键重试 |
| `domain_unavailable` | 这个域名开不了邮箱（已在别处开过、被禁用）。**开通时**：不退款，邮箱退回「待绑定域名」让客户换一个；**换绑时**：只判这次换绑失败 |
| `invalid_request` | 用户数 / 年限 / 版本 / 密码不被接受：判失败退款（重置密码时原话提示客户） |
| `not_renewable` | 当前状态不能续费 / 改配置：判失败退款 |
| `unsupported` | 不支持该操作 |
| `upstream_error`（或空） | 其它上游业务错误：判失败退款 |

`message` 会**原话**显示给客户和运营，写人能看懂的话。

### 1.5 管理员密码

- 开通时平台传一个随机生成的初始密码（16 位，含大小写字母和数字），**平台不保存**。客户之后用「重置管理员密码」改成自己的
  （平台会把客户填的或平台生成的密码传给你一次）。
- 你也不要在日志里打印密码。外部插件尤其不要留存。
- 你的密码规则写在 `password_rule` 里（展示用）；不合规回 `invalid_request` + 原因。

### 1.6 解析记录

`DNSRecords` 回这个邮箱需要的记录（MX、SPF、DKIM、CNAME…）。域名在本平台、注册商支持解析记录时，平台替客户一键添加；
否则把表格展示给客户自己去加。每条记录带 `purpose`（`mx` / `spf` / `dkim` / `dmarc` / `webmail` / `smtp` / `pop3` / `imap` / `verify` /
`autodiscover` / `other`），不加也能收发信的标 `optional`。值不要带结尾的点。

### 1.7 测试插件

`test_only = true`：整个插件只用于测试（如 `mail_mock`），生产环境不计入「企业邮箱产品线可用」。

## 2. 进程内 Go 接口

```go
import "Printf/backend_template/pkg/plugin"

type MailProviderPlugin interface {
    Plugin // Manifest()，Type 必须是 plugin.TypeMailProvider

    MailInfo(ctx) MailProviderInfo                                    // 能力与版本声明，会被频繁调用，不要发网络请求
    Prices(ctx) ([]MailEditionPrice, error)                            // 每个版本的成本价（每用户每年）
    CheckDomain(ctx, domain string) (*MailDomainCheck, error)          // 这个域名能不能开
    Create(ctx, MailCreateRequest) (*MailOpHandle, error)              // 开通（异步）
    Renew(ctx, MailRenewRequest) (*MailOpHandle, error)                // 续费（异步）
    SetUsers(ctx, MailUsersRequest) (*MailOpHandle, error)             // 用户数改成 Users（总数，只增）（异步）
    QueryTask(ctx, MailTaskQuery) (*MailOpHandle, error)               // 轮询
    Describe(ctx, MailRef) (*MailboxInfo, error)                       // 同步邮箱状态
    ResetAdminPassword(ctx, MailPasswordRequest) error                 // 同步
    DNSRecords(ctx, MailRef) ([]MailDNSRecord, error)                  // 同步，可以是静态的
}

// 可选能力：实现接口 + 在 MailInfo().Features 里打开，两者都满足平台才会调
type MailEditionUpgrader interface { UpgradeEdition(ctx, MailUpgradeRequest) (*MailOpHandle, error) }
type MailDomainChanger   interface { ChangeDomain(ctx, MailChangeDomainRequest) (*MailOpHandle, error) }
```

约定：

- 域名一律**小写 ASCII**（中文域名已转 punycode），不带结尾的点。
- 金额是两位小数的字符串，默认人民币；`MailEditionPrice.Currency` 填别的币种时，平台按后台「币种与汇率」折成人民币存成本价。
- 失败返回 `*plugin.MailError`（`plugin.NewMailError(plugin.MailErrDomainUnavailable, "该域名已开通过企业邮箱")`），
  临时错误设 `Temporary: true` 或直接返回普通 error（普通 error 一律当临时错误重试）。
- 提交类方法当场出结果的回 `MailOpHandle{Status: plugin.OpSuccess / plugin.OpFailed}`；要等的回 `OpPending` + `TaskID`（**必填**）。
- 成功时尽量在 `MailOpHandle.Mailbox` 回填上游编号、到期时间、用户数、webmail 地址、管理员账号，平台据此更新本地；
  没给到期时间的平台按「现在 / 原到期时间 + 年限」推算。
- 不支持的可选操作返回 `plugin.ErrMailUnsupported`。

注册与配置：

```go
func init() { plugin.Register(&myMail{}) }

func (p *myMail) Manifest() plugin.Manifest {
    return plugin.Manifest{
        Name: "mail_example", Type: plugin.TypeMailProvider, Title: "示例邮箱", Version: "1.0.0",
        ConfigSchema: []plugin.ConfigField{
            {Key: "api_key", Label: "API Key", Type: plugin.FieldText, Required: true},
            {Key: "api_secret", Label: "API Secret", Type: plugin.FieldPassword, Required: true, Secret: true},
        },
    }
}
```

- 配置从 `globals.PluginManager.Config("<name>")` 读（后台「插件管理」里填）；参考 `mock.go` 的 `cfg()`。
- 包要被导入才会注册：企业邮箱模块的插件在 `internal/app/mail_module.go` 里 blank import，新插件包照着加一行
  （和注册商共用一个包的，像西部数码，单独一个 `internal/app/<名字>_plugin.go`）。

数据结构（字段含义见 `pkg/plugin/mailprovider.go` 注释，HTTP 协议里的 JSON 字段名同下表 json tag）：

| 类型 | 字段 |
|---|---|
| `MailProviderInfo` | `features`（`upgrade_edition`、`change_domain`）、`editions`、`min_users`/`max_users`（0 = 1 / 不限）、`min_years`/`max_years`（0 = 1 / 10）、`password_rule`、`test_only` |
| `MailEdition` | `code`（小写字母数字下划线）、`title`、`description`、`min_users`、`max_users`、`upgrade_to`（能升到的 `code`）、`specs`: `[{label, value}]` |
| `MailEditionPrice` | `edition`、`currency`、`first_year`、`renew`、`per_user`（空 = 同 `renew`），都是每用户每年 |
| `MailDomainCheck` | `domain`、`available`、`reason` |
| `MailRef` | `upstream_id`、`domain` |
| `MailOpHandle` | `task_id`、`status`（`pending`/`success`/`failed`）、`message`、`fail_code`、`mailbox`（`MailboxInfo`） |
| `MailboxInfo` | `upstream_id`、`domain`、`edition`、`users`、`status`（上游原始状态）、`created_at`、`expires_at`、`webmail_url`、`admin_account` |
| `MailDNSRecord` | `host`（`@`/`mail`）、`type`（MX/TXT/CNAME/A/AAAA/SRV）、`value`、`ttl`、`priority`、`purpose`、`optional` |

## 3. 外部 HTTP 插件协议 v1

### 3.1 传输、签名、信封

与「进程外插件契约」完全一致（`docs/external-plugin-contract.md` 第 2、3 节），这里只列要点：

- 每个动词 `POST {base_url}{path}`，`Content-Type: application/json`；`GET /manifest`、`GET /health`。
- 请求头 `X-Smart-Contract: 1`、`X-Smart-Timestamp`、`X-Smart-Nonce`、
  `X-Smart-Signature = hex(HMAC-SHA256(secret, ts + "." + METHOD + "." + urlPath + "." + nonce + "." + rawBody))`。
  你必须常量时间比较签名、拒绝 ±300 秒以外的时间戳、窗口内 nonce 去重。
- 请求体：`{"config": {后台为本插件填的配置}, "args": {动词入参}, "ctx": {"contract": 1}}`。插件无状态，不要存 `config`、不要打日志。
- 响应恒 HTTP 200：`{"code": 0, "message": "", "data": {…}}`。`code ≠ 0` 视为失败，`message` 原话展示。
- 生产环境 `base_url` 必须 https；默认超时 30 秒，清单 `timeouts` 按动词声明（键是去掉前导斜杠的路径，如 `"mail/v1/create": 60`，≤ 180）。
- 不跟随重定向，响应 ≤ 4MB。

### 3.2 清单 `GET /manifest`

```json
{"contract": 1, "name": "mail_example", "type": "mail_provider", "title": "示例企业邮箱", "version": "1.0.0",
 "description": "…", "author": "…", "homepage": "https://plugin.example.com",
 "config_schema": [
   {"key": "api_key", "label": "API Key", "type": "text", "required": true},
   {"key": "api_secret", "label": "API Secret", "type": "password", "required": true, "secret": true}
 ],
 "capabilities": ["upgrade_edition", "change_domain"],
 "timeouts": {"mail/v1/create": 60}}
```

- `type` 固定 `mail_provider`。`name` 小写字母开头、只含小写字母数字下划线，与插件市场 slug 一致。
- `capabilities`：第 1.1 节的可选能力。版本列表不在清单里，主程序调 `/mail/v1/info` 取（缓存 10 分钟）。

### 3.3 动词

时间一律 RFC3339（`2027-11-27T00:00:00+08:00`），也接受 `2006-01-02 15:04:05` 和 `2006-01-02`（按主程序时区）。
下表 `ref` 表示 `upstream_id` + `domain` 两个字段（平摊在 args 里）。

**必选：**

| path | args | data |
|---|---|---|
| `/mail/v1/info` | `{}` | `editions`: `[MailEdition]`、`min_users`、`max_users`、`min_years`、`max_years`、`password_rule` |
| `/mail/v1/prices` | `{}` | `prices`: `[MailEditionPrice]` |
| `/mail/v1/check-domain` | `domain` | `MailDomainCheck` |
| `/mail/v1/create` | `domain`、`edition`、`users`、`years`、`admin_password`、`idempotency_key` | `OpHandle` |
| `/mail/v1/renew` | `ref`、`edition`、`users`、`years`、`current_expiry`（可能为空）、`idempotency_key` | `OpHandle` |
| `/mail/v1/users` | `ref`、`edition`、`users`（改完后的总数）、`idempotency_key` | `OpHandle` |
| `/mail/v1/task` | `ref`、`task_id`、`op`（`create`/`renew`/`add_users`/`upgrade`/`change_domain`） | `OpHandle` |
| `/mail/v1/describe` | `ref` | `MailboxInfo` |
| `/mail/v1/password` | `ref`、`password` | 空 |
| `/mail/v1/dns-records` | `ref` | `records`: `[MailDNSRecord]` |

**可选（声明了对应能力才会调）：**

| 能力 | path | args | data |
|---|---|---|---|
| `upgrade_edition` | `/mail/v1/upgrade` | `ref`、`from_edition`、`to_edition`、`users`、`idempotency_key` | `OpHandle` |
| `change_domain` | `/mail/v1/change-domain` | `ref`（旧域名）、`new_domain`、`idempotency_key` | `OpHandle` |

`OpHandle` 例子：

```json
{"code": 0, "data": {"task_id": "T20261127001", "status": "pending"}}
{"code": 0, "data": {"task_id": "T20261127001", "status": "success",
                     "mailbox": {"upstream_id": "MB1", "domain": "example.com", "users": 5,
                                 "expires_at": "2027-11-27T00:00:00+08:00",
                                 "webmail_url": "https://mail.example.com", "admin_account": "postmaster@example.com"}}}
{"code": 0, "data": {"status": "failed", "fail_code": "insufficient_funds", "message": "代理账户余额不足"}}
```

主程序会拒绝：`status` 不是 `pending`/`success`/`failed`；`pending` 却没有 `task_id`；`dns-records` 里有缺 `type` 或 `value` 的记录。

### 3.4 错误怎么回

- **业务结果**（开通被拒、余额不足、域名不能用）：提交 / 查任务类动词用 `code: 0` + `status: "failed"` + `fail_code`，平台按第 1.4 节处理。
- **调用失败**（签名不对、上游超时、参数缺失）：`code ≠ 0` + `message`。提交 / 查任务类会被当临时错误退避重试；
  同步类（info、prices、check-domain、describe、password、dns-records）直接把 `message` 展示给操作的人。

### 3.5 自检与登记

`smart plugin-check https://plugin.example.com <密钥>` 检查清单、健康、签名、重放拒绝（与其它类型的外部插件同一个工具）。
登记：后台「插件管理 → 添加外部插件」→ 在插件列表启用 → 填配置 →「企业邮箱 › 版本与价格」同步。
外部邮箱服务商插件**不需要**像注册商那样做「证件外发」确认（不经手实名证件），但会收到管理员密码，请只登记你信任的服务。

## 4. 插件作者自查

- [ ] 提交类动词同一个 `idempotency_key` 返回同一个上游任务
- [ ] `pending` 一定带 `task_id`；上游同步出结果的直接回 `success` / `failed`
- [ ] 余额不足一定映射成 `insufficient_funds`（否则平台会给客户退款，而上游订单可能其实还在）
- [ ] 域名不能开通映射成 `domain_unavailable`（平台不退款、让客户换域名）
- [ ] 密码不落盘、不进日志；外部插件不保存请求里的 `config`
- [ ] `message` 写人话
- [ ] 能力声明与实际实现一致：没实现的不要声明；版本的 `upgrade_to` 只写真能升的
- [ ] 成功时尽量回填 `mailbox.expires_at`、`webmail_url`、`admin_account`
