# 注册商插件（契约 v1）

> 面向写域名注册商插件的开发者。两种写法：
>
> - **进程内 Go 插件**：编进主程序，实现 `pkg/plugin/registrar.go` 的接口（西部数码、阿里云这类内置插件）。
> - **外部 HTTP 插件**：你自己部署一个 HTTP 服务，按本文第 3 节实现 `/registrar/v1/*`，客户在后台登记即可，主程序不用重新打包。
>
> 参考实现：`plugins/registrar/mock.go`（测试注册商，全部能力都实现了）、`plugins/registrar/external.go`（HTTP 适配器，看它就知道主程序怎么调你）。
> 域名业务本身的接口见 `docs/domain-api.md`。

## 0. 版本

- 进程内接口与外部 HTTP 协议同号，当前 **v1**（`plugin.RegistrarContractVersion = 1`，HTTP 路径前缀 `/registrar/v1/`）。
- 不兼容的改动出 v2（路径 `/registrar/v2/`），**v1 至少再保留两个功能版**。一个插件服务可以同时实现两套路径。
- 兼容的改动（加可选字段、加可选能力）不升版本：插件要忽略不认识的入参字段，主程序会忽略不认识的回包字段。

## 1. 平台怎么用你

### 1.1 能力

必选：查询、拉价格、持有人模板（含实名）、注册、续费、改 DNS、查任务、查域名信息。
可选（在能力里声明，没声明的平台不调、客户界面不显示）：

| 能力 | 用途 |
|---|---|
| `transfer` | 转入（带转移码，附带续费 1 年） |
| `redeem` | 赎回期内赎回 |
| `change_contact` | 过户：换持有人模板 |
| `transfer_out` | 取转移码、开关注册商锁 |
| `dns` | 注册商自带的免费解析（平台不自建 DNS，「平台自带解析」就是管你这里的记录） |
| `contact_verification` | 持有人模板要交实名证件照（国内注册商都是） |

### 1.2 异步模型

注册、续费、转入、赎回、改 DNS、过户都是**提交 → 返回上游任务号 → 平台轮询**：

```
平台建任务（domain_tasks）
  → 调提交动词（带 idempotency_key）
       回 status=pending + task_id  → 平台按退避间隔调「查任务」，直到 success / failed
       回 status=success / failed   → 当场出结果（上游本来就同步的，直接这么回）
```

- 轮询间隔：提交后 5 分钟内约 20 秒一次，1 小时内 2 分钟，24 小时内 10 分钟，之后 30 分钟。
- **72 小时**还没结果：平台把任务挂起、通知管理员（不自动退款，因为上游可能最终办成了）。
- 提交 / 查询抛**临时错误**（网络、上游限流、`Temporary=true`、外部插件 `code≠0`）：退避重试（30 秒起翻倍，封顶 30 分钟），
  最多 8 次；从没提交成功的判失败退款，已经提交过的挂起交人工。

### 1.3 幂等

- 每次提交带 `idempotency_key`，格式 `<任务号>-<第几次提交>`（如 `DT1795769338540439-1`）。
  **同一个 key 重复提交必须返回同一个上游任务**，不能再扣一次上游的钱——平台在超时、进程重启后会重发。
- 管理员对「上游余额不足」挂起的任务点重试时，key 的后缀会 +1（`…-2`）：这是一次新的提交，你要真的去上游再下一单。
- 上游自己不支持幂等的（如西部数码），插件要在本地记 `key → 上游任务号`（外部插件用自己的存储，Go 插件可以用 `plugin_kv` 表）。

### 1.4 失败分类

失败时给分类码（Go：`*plugin.RegistrarError.Code`；HTTP：回包 `fail_code`），平台据此处理：

| 分类码 | 平台怎么做 |
|---|---|
| `insufficient_funds` | **上游账户余额不足**：不退款，任务挂起，通知管理员；管理员给上游充值后一键重试 |
| `domain_taken` | 已被注册：该域名判失败，**自动退回客户余额** |
| `invalid_contact` | 持有人模板不可用：判失败退款 |
| `invalid_auth_code` | 转移码错误：判失败退款 |
| `not_renewable` | 当前状态不能续费 / 赎回：判失败退款 |
| `unsupported` | 不支持该操作 |
| `upstream_error`（或空） | 其它上游业务错误：判失败退款 |

`message` 会**原话**显示给客户和运营，写人能看懂的话（「域名已被注册」，不要「errcode=5003」）。

### 1.5 持有人模板与实名

- 平台存一份持有人资料；**每个注册商各建一份上游模板、各自过实名**。平台记录你返回的上游模板编号和审核状态。
- 「建模板 → 交实名资料」在很多上游是两步（西部数码、阿里云），在插件里串起来，对平台是**一次** `SubmitContact`。
- 证件照只在这次调用的内存里，平台**不落盘**。插件也不要留存（外部插件尤其不要写日志）。
- 审核要时间的回 `pending`，平台每 5 分钟调 `QueryContact`，直到 `approved` / `rejected`。
- 驳回后客户补资料重新提交时，入参带着之前的 `upstream_id`：能在原模板上改就改，改不了就新建并返回新的编号。
- 只有 `approved` 的模板会被用来注册 / 转入 / 过户；注册时 `contact_id` 就是你返回的上游模板编号。

### 1.6 测试后缀与测试插件

- `TestSuffixes`（如西部数码的 `.test`）：上游提供的「下单走通流程、不产生真实域名」的后缀。同步价格时平台把它标成测试后缀，
  后台能看到、生产环境客户端不展示。
- `TestOnly = true`：整个插件只用于测试（如 `registrar_mock`），生产环境不计入「域名产品线可用」。

### 1.7 外部插件与证件外发确认

外部 HTTP 插件会收到客户的证件照（base64 随请求下发）。**管理员启用外部注册商插件前必须先确认**
「证件会发到该插件服务器」，主程序会拦住未确认的启用（`72114`）。插件地址变更后需要重新确认。

## 2. 进程内 Go 接口

```go
import "Printf/backend_template/pkg/plugin"

type RegistrarPlugin interface {
    Plugin // Manifest() plugin.Manifest，Type 必须是 plugin.TypeRegistrar

    RegistrarInfo(ctx) RegistrarInfo                                   // 能力声明，会被频繁调用，不要发网络请求
    Check(ctx, names []string) ([]DomainCheckResult, error)            // 批量查询，≤ 50 个
    Prices(ctx) ([]SuffixPrice, error)                                 // 成本价
    SubmitContact(ctx, ContactSubmission) (*ContactResult, error)      // 建/改模板 + 交实名
    QueryContact(ctx, upstreamID string) (*ContactResult, error)
    Register(ctx, RegisterRequest) (*OpHandle, error)                  // 异步
    Renew(ctx, RenewRequest) (*OpHandle, error)                        // 异步
    SetNameServers(ctx, NameServerRequest) (*OpHandle, error)          // 异步；NameServers 为空 = 改回注册商默认 DNS
    QueryTask(ctx, TaskQuery) (*OpHandle, error)                       // 轮询
    Describe(ctx, name string) (*DomainInfo, error)                    // 同步域名状态
}

// 可选能力：实现接口 + 在 RegistrarInfo().Features 里打开，两者都满足平台才会调
type RegistrarTransfer    interface { TransferIn(ctx, TransferRequest) (*OpHandle, error) }
type RegistrarRedeem      interface { Redeem(ctx, RedeemRequest) (*OpHandle, error) }
type RegistrarOwnerChange interface { ChangeContact(ctx, ChangeContactRequest) (*OpHandle, error) }
type RegistrarTransferOut interface {
    AuthCode(ctx, name string) (string, error)
    SetTransferLock(ctx, name string, locked bool) error
}
type RegistrarDNS interface {
    ListRecords(ctx, name string) ([]DNSRecord, error)
    AddRecord(ctx, name string, rec DNSRecord) (*DNSRecord, error)    // 返回带 ID 的新记录
    UpdateRecord(ctx, name string, rec DNSRecord) error                // rec.ID 必填
    DeleteRecord(ctx, name, recordID string) error
}
```

约定：

- 域名一律**小写 ASCII**（中文域名已转 punycode，`xn--…`），不带结尾的点。需要中文原文的上游，读请求里的 `Unicode` 字段或自己用 `golang.org/x/net/idna` 转。
- 后缀带点小写：`.com`、`.com.cn`。
- 金额是两位小数的字符串，默认人民币；`SuffixPrice.Currency` 填别的币种时，平台按后台「币种与汇率」折成人民币存成本价。
- 失败返回 `*plugin.RegistrarError`（`plugin.NewRegistrarError(plugin.RegErrDomainTaken, "域名已被注册")`），
  临时错误设 `Temporary: true` 或直接返回普通 error（普通 error 一律当临时错误重试）。
- 提交类方法当场出结果的回 `OpHandle{Status: plugin.OpSuccess / plugin.OpFailed}`；要等的回 `OpPending` + `TaskID`（**必填**）。
- 成功时尽量在 `OpHandle.Domain` 回填到期时间等信息，平台据此更新本地；没给的平台按「现在 + 年限」推算。
- 不支持的可选操作返回 `plugin.ErrRegistrarUnsupported`。

注册与配置：

```go
func init() { plugin.Register(&myRegistrar{}) }

func (p *myRegistrar) Manifest() plugin.Manifest {
    return plugin.Manifest{
        Name: "westcn", Type: plugin.TypeRegistrar, Title: "西部数码", Version: "1.0.0",
        ConfigSchema: []plugin.ConfigField{
            {Key: "username", Label: "代理账号", Type: plugin.FieldText, Required: true},
            {Key: "api_password", Label: "API 密码", Type: plugin.FieldPassword, Required: true, Secret: true},
        },
    }
}
```

- 配置从 `globals.PluginManager.Config("<name>")` 读（后台「插件管理」里填）；参考 `mock.go` 的 `cfg()`。
- 包要被导入才会注册：域名模块的插件在 `internal/app/domain_module.go` 里 blank import（`_ "…/plugins/registrar"`），新插件包照着加一行。
- 内置插件直连注册商，不经第三方服务器，不需要管理员确认证件外发（`SendsDocumentsOffsite` 留 false）。

数据结构（字段含义见 `pkg/plugin/registrar.go` 注释，HTTP 协议里的 JSON 字段名同下表 json tag）：

| 类型 | 字段 |
|---|---|
| `RegistrarInfo` | `Features`、`MinYears`/`MaxYears`（0 = 1/10）、`DefaultNameServers`、`DocumentKinds`（按持有人类型：`{"personal":["id_front","id_back"],"enterprise":["license"]}`）、`TestSuffixes`、`TestOnly`、`SendsDocumentsOffsite` |
| `DomainCheckResult` | `name`、`available`、`premium`、`premium_price`、`reason`（`registered`/`reserved`/`invalid`/`unsupported`/原话） |
| `SuffixPrice` | `suffix`、`currency`、`register`（首年）、`renew`（每年）、`transfer`（含 1 年）、`redeem`、`min_years`、`max_years` |
| `ContactProfile` | `type`（`personal`/`enterprise`）、`owner`、`owner_en`、`contact`、`contact_en`、`country`（ISO 两位）、`province`、`city`、`address`、`address_en`、`zip`、`phone`、`email`、`id_type`、`id_number` |
| `ContactDocument` | `kind`（`id_front`/`id_back`/`license`/`other`）、`filename`、`mime_type`、`Data`（字节，HTTP 里是 `data_base64`） |
| `ContactResult` | `upstream_id`、`status`（`pending`/`approved`/`rejected`）、`reason` |
| `OpHandle` | `task_id`、`status`（`pending`/`success`/`failed`）、`message`、`fail_code`、`domain`（`DomainInfo`） |
| `DomainInfo` | `name`、`status`（上游原始状态）、`registered_at`、`expires_at`、`name_servers`、`locked`、`redemption`（是否赎回期） |
| `DNSRecord` | `id`、`host`（`@`/`www`）、`type`（A/AAAA/CNAME/MX/TXT/NS/CAA/SRV）、`value`、`ttl`、`priority`、`line` |

## 3. 外部 HTTP 插件协议 v1

### 3.1 传输、签名、信封

与「进程外插件契约」完全一致（`docs/external-plugin-contract.md` 第 2、3 节），这里只列要点：

- 每个动词 `POST {base_url}{path}`，`Content-Type: application/json`；`GET /manifest`、`GET /health`。
- 请求头 `X-Smart-Contract: 1`、`X-Smart-Timestamp`、`X-Smart-Nonce`、
  `X-Smart-Signature = hex(HMAC-SHA256(secret, ts + "." + METHOD + "." + urlPath + "." + nonce + "." + rawBody))`。
  你必须常量时间比较签名、拒绝 ±300 秒以外的时间戳、窗口内 nonce 去重。
- 请求体：`{"config": {后台为本插件填的配置}, "args": {动词入参}, "ctx": {"contract": 1}}`。插件无状态，不要存 `config`、不要打日志。
- 响应恒 HTTP 200：`{"code": 0, "message": "", "data": {…}}`。`code ≠ 0` 视为失败，`message` 原话展示。
- 生产环境 `base_url` 必须 https；默认超时 30 秒，清单 `timeouts` 按动词声明（键是去掉前导斜杠的路径，如 `"registrar/v1/register": 60`，≤ 180）。
- 不跟随重定向，响应 ≤ 4MB。

### 3.2 清单 `GET /manifest`

```json
{"contract": 1, "name": "reg_example", "type": "registrar", "title": "示例注册商", "version": "1.0.0",
 "description": "…", "author": "…", "homepage": "https://plugin.example.com",
 "config_schema": [
   {"key": "username", "label": "代理账号", "type": "text", "required": true},
   {"key": "api_password", "label": "API 密码", "type": "password", "required": true, "secret": true}
 ],
 "capabilities": ["transfer", "redeem", "change_contact", "transfer_out", "dns", "contact_verification", "info"],
 "timeouts": {"registrar/v1/register": 60, "registrar/v1/contact/submit": 90}}
```

- `type` 固定 `registrar`。`name` 小写字母开头、只含小写字母数字下划线，与插件市场 slug 一致。
- `capabilities`：第 1.1 节的可选能力，外加 `info`（声明了主程序才会调 `/registrar/v1/info` 取年限、默认 DNS 等细节）。

### 3.3 动词

时间一律 RFC3339（`2027-11-27T00:00:00+08:00`），也接受 `2006-01-02 15:04:05` 和 `2006-01-02`（按主程序时区）。

**必选：**

| path | args | data |
|---|---|---|
| `/registrar/v1/check` | `names`: 字符串数组（≤ 50） | `results`: `[DomainCheckResult]` |
| `/registrar/v1/prices` | `{}` | `prices`: `[SuffixPrice]` |
| `/registrar/v1/contact/submit` | `ref`（平台模板标识，如 `C41`）、`upstream_id`（重新提交时有）、`profile`: `ContactProfile`、`documents`: `[{kind, filename, mime_type, data_base64}]` | `ContactResult` |
| `/registrar/v1/contact/query` | `upstream_id` | `ContactResult` |
| `/registrar/v1/register` | `name`、`unicode`、`years`、`contact_id`（上游模板编号）、`name_servers`（空数组 = 默认 DNS）、`idempotency_key` | `OpHandle` |
| `/registrar/v1/renew` | `name`、`years`、`current_expiry`（平台记录的到期时间，可能为空）、`idempotency_key` | `OpHandle` |
| `/registrar/v1/nameservers` | `name`、`name_servers`（空数组 = 改回默认）、`idempotency_key` | `OpHandle` |
| `/registrar/v1/task` | `task_id`、`op`（`register`/`renew`/`transfer`/`redeem`/`nameservers`/`change_contact`）、`name` | `OpHandle` |
| `/registrar/v1/describe` | `name` | `DomainInfo` |

**可选（声明了对应能力才会调）：**

| 能力 | path | args | data |
|---|---|---|---|
| `transfer` | `/registrar/v1/transfer` | `name`、`unicode`、`auth_code`、`contact_id`、`years`（恒 1）、`idempotency_key` | `OpHandle` |
| `redeem` | `/registrar/v1/redeem` | `name`、`idempotency_key` | `OpHandle` |
| `change_contact` | `/registrar/v1/change-contact` | `name`、`contact_id`（新模板的上游编号）、`idempotency_key` | `OpHandle` |
| `transfer_out` | `/registrar/v1/auth-code` | `name` | `auth_code` |
| `transfer_out` | `/registrar/v1/lock` | `name`、`locked` | 空 |
| `dns` | `/registrar/v1/dns/list` | `name` | `records`: `[DNSRecord]` |
| `dns` | `/registrar/v1/dns/add` | `name`、`record`: `DNSRecord`（无 id） | `record`: 带 `id` 的 `DNSRecord` |
| `dns` | `/registrar/v1/dns/update` | `name`、`record`: `DNSRecord`（有 id） | 空 |
| `dns` | `/registrar/v1/dns/delete` | `name`、`record_id` | 空 |
| `info` | `/registrar/v1/info` | `{}` | `min_years`、`max_years`、`default_name_servers`、`document_kinds`、`test_suffixes` |

`OpHandle` 例子：

```json
{"code": 0, "data": {"task_id": "T20261127001", "status": "pending"}}
{"code": 0, "data": {"task_id": "T20261127001", "status": "success",
                     "domain": {"name": "example.com", "expires_at": "2027-11-27T00:00:00+08:00", "locked": true,
                                "name_servers": ["ns1.example.net", "ns2.example.net"]}}}
{"code": 0, "data": {"status": "failed", "fail_code": "insufficient_funds", "message": "代理账户余额不足"}}
```

主程序会拒绝：`status` 不是 `pending`/`success`/`failed`；`pending` 却没有 `task_id`；`contact/*` 没有 `upstream_id` 或状态不认识；`dns/add` 没返回 `id`。

### 3.4 错误怎么回

- **业务结果**（注册被拒、余额不足、转移码错误）：提交 / 查任务类动词用 `code: 0` + `status: "failed"` + `fail_code`，平台按第 1.4 节处理。
- **调用失败**（签名不对、上游超时、参数缺失）：`code ≠ 0` + `message`。提交 / 查任务类会被当临时错误退避重试；
  同步类（check、prices、describe、contact、auth-code、lock、dns）直接把 `message` 展示给操作的人。
- 模板审核不通过：`contact/*` 回 `code: 0` + `status: "rejected"` + `reason`，不要用 `code ≠ 0`。

### 3.5 自检

`smart plugin-check https://plugin.example.com <密钥>` 检查清单、健康、签名、重放拒绝（与其它类型的外部插件同一个工具）。
登记：后台「插件管理 → 添加外部插件」→ 在插件列表启用（首次启用会要求确认证件外发）→ 填配置 →「域名 › 后缀与价格」同步价格。

## 4. 给西部数码插件的对照

西部数码插件已实现（`plugins/westcn`，未经真实联调，见 `docs/provider-westcn.md`），下面是它的特点在本接口里各落在哪：

| 西部数码 | 落点 |
|---|---|
| 接口是 **GBK** 编码 | 插件内部用 `golang.org/x/text/encoding/simplifiedchinese.GBK` 编解码请求与响应；平台给的都是 UTF-8，中文域名原文在 `Unicode` 字段 |
| `token = md5(username + API 密码 + 毫秒时间)` | 插件每次请求现算，`username` / `api_password` 放 `ConfigSchema`（密码 `Secret: true`） |
| 建模板 → 交实名资料 → 注册时传模板 id | `SubmitContact` 里先建模板拿 id、再上传证件，回 `UpstreamID = 模板 id`、`Status = pending`；`QueryContact` 查审核；`RegisterRequest.ContactID` 就是这个模板 id |
| 以 `.test` 结尾的测试域名 | `RegistrarInfo.TestSuffixes = [".test"]`，`Prices` 里带上 `.test` 的价格；平台标成测试后缀，生产环境客户端不展示 |
| 下单接口没有幂等键 | 插件用 `plugin_kv` 记 `idempotency_key → 西部数码订单号`，重复提交直接回已有任务 |
| 注册结果要查订单状态 | `Register` 回 `pending` + 西部数码订单号作 `TaskID`；`QueryTask` 按 `TaskID`（或 `Name`）查 |
| 余额不足返回的错误码 | 映射成 `insufficient_funds`，平台会挂起等管理员充值重试 |

## 5. 插件作者自查

- [ ] 提交类动词同一个 `idempotency_key` 返回同一个上游任务
- [ ] `pending` 一定带 `task_id`；上游同步出结果的直接回 `success` / `failed`
- [ ] 余额不足一定映射成 `insufficient_funds`（否则平台会给客户退款，而上游订单可能其实还在）
- [ ] 证件照不落盘、不进日志；外部插件不保存请求里的 `config`
- [ ] `message` 写人话
- [ ] 能力声明与实际实现一致：没实现的不要声明
- [ ] 成功时尽量回填 `domain.expires_at`
