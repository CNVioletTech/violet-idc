# 财务 · 前端对接说明（后台改造批次 C：审批中心、对账）

「财务」顶栏入口下的两页新页面：**审批中心**、**对账**。前端照这份写页面；与代码不一致时以代码为准（文末列了源码位置）。

先说清楚的边界，页面文案请照着写：

- 审批中心**不另写业务动作**。最后一步「通过」执行的就是原来的退款 / 放款 / 确认收款 / 开票，任一步「驳回」执行的就是原来的驳回。
  钱怎么动、单据状态怎么变，与原来那几个审批页完全一样。
- **线下入款**（对公转账、USDT 的待支付单）：「通过」= 确认到账；「驳回」= **关闭这张待支付单**（钱没到账，余额不动），
  客户要付款得重新发起。**只有对公转账、USDT 的待支付单能驳回**；支付宝、微信等网关渠道的待支付单在审批中心只能「通过」
  （人工确认收款），不能驳回。驳回按钮按接口给每张单据返回的 `reject_supported` / `can_reject` 出，别按类型写死。
- 对账**只读**：只把问题列出来，不修数据、不自动冲正。页面上别放「修复」「冲正」之类的按钮。
- 原来的审批页地址跳到审批中心即可；原来的审批接口仍然能用（见第 4 节），老后台（经典版）不用改。

## 0. 通用约定

**鉴权**：全部是 `/api/v1/admin/...`，要管理员登录态 + 接口权限点（第 6 节）。

**响应**：与其它接口一样。成功 `{"code":10000,"success":true,"message":"操作成功","data":{…}}`；
失败 `success` 为 false，`code` 见第 7 节，`message` 是可以直接展示的中文。
最后一步执行原逻辑失败时，回的是**原逻辑自己的错误码和文案**（例如退款渠道不可用 60841、开票缺文件地址 66xxx），原样提示即可。

**分页**：`page`（从 1 起）、`limit`（默认 20，最大 200）。列表是 `data: {list, count}`，审批中心列表另带 `types`。

**时间**：返回一律 `YYYY-MM-DD HH:mm:ss`（服务器时区），没有值时是空串。筛选参数 `start_time` / `end_time` 接受
`YYYY-MM-DD` 或 `YYYY-MM-DD HH:mm:ss`，只写日期的 `end_time` 按当天结束算。

**版本**：每个接口归哪个版本集中在 `pkg/edition/finance.go`。目前：

| 功能 | 接口 | 社区版 | 商业版 |
|---|---|---|---|
| 审批中心（列表、详情、通过、驳回、审批记录） | `/approvals`、`/approval-records` | 有 | 有 |
| 　其中：退款、提现、线下入款三类 | | 有 | 有 |
| 　其中：开票 | | 无（跟着电子发票 `fapiao`） | 有 |
| 多步审核配置（每类 1 到 3 步、每步指定角色、能否连审） | `/approval-flows` | **无**（固定 1 步、不限角色） | 有 |
| 对账（发起、历史、详情、差异明细） | `/reconcile/runs` | 有 | 有 |

前端按 `GET /api/v1/site/version` 的 `features` 隐藏：`features.approval_flow=false` 时不出「审批流程」配置入口；
`features.fapiao=false` 时审批中心没有「开票」页签（接口返回的 `types` 里本来也不会有）。

## 1. 审批中心：概念

四类单据，`type` 取值：

| type | 名称 | 单据在哪 | 「通过」（最后一步）执行 | 「驳回」执行 |
|---|---|---|---|---|
| `refund` | 退款 | `refunds` | 原退款审批：退回余额或原路退回 + 退款后的联动（佣金冲回、订单与实例、账单回冲…） | 原退款驳回 |
| `withdrawal` | 提现 | `withdrawals` | 原放款：解冻（余额申请时已扣） | 原驳回：退回余额 |
| `offline_payment` | 线下入款（人工确认收款） | `payments`：**任何渠道**的待支付单（列表默认只列对公转账 `offline`、`usdt`，见下） | 原「确认收款」：置已支付、充值入余额 / 订单置已支付并开通 | 关闭这张待支付单（见 2.4） |
| `fapiao` | 开票（商业版） | `fapiao_requests` | 原开票：电子票填文件地址、纸质票填快递 | 原驳回 |

**线下入款的范围**：管理员人工确认任何一张待支付单到账（不管是对公转账、USDT，还是支付宝、微信、易支付等网关渠道的掉单），
都走「线下入款」这一条审批流、都留审批记录。审批中心列表默认只列对公转账和 USDT 的待支付单；其他渠道的待支付单
（多半是客户点了支付却没付的）不出现在列表里，**开始审以后**（有人在审批中心审过第 1 步、或出厂 1 步时已经确认过）才出现。
配成多步时，支付记录页对一张网关渠道的待支付单点「确认收款」会回 73006；前端拿到 73006 时，请跳到这张单的审批中心详情
`/approvals/offline_payment/:支付单ID`（详情、通过对任何渠道的待支付单都能用），第 1 步的人在那里审。

**网关渠道的单子不能驳回**：驳回线下入款 = 关掉这张待支付单。网关渠道的单子客户可能正在付，关掉以后客户付成功了，
订单付款单的已支付回调会被拒（已关闭的订单付款单不入账），钱在网关、订单没付，只能人工退款。所以只有对公转账、USDT
的待支付单能驳回；其他渠道的单子 `reject_supported=false`、`can_reject=false`，调驳回接口回 73007（`data.error`
里写着原因），支付单不动。这些单子没人确认收款时，由网关回调或超时关闭自己了结。

**统一状态** `status`：`pending` 待审核（多步审核进行到一半也是它）、`approved` 已通过（钱 / 单据已按原逻辑处理）、
`rejected` 已驳回（线下入款被驳回的支付单原状态是 3 已关闭，统一状态算 `rejected`）、
`closed` 其他结束（用户作废开票申请、支付单超时 / 随订单取消而关闭、失败）。原表各自的状态码在 `raw_status`：
退款 0 待审核 / 1 已批准 / 2 处理中 / 3 已完成 / 4 已拒绝；提现 0 待审核 / 1 已放款 / 2 已驳回；
支付单 0 待支付 / 1 已支付 / 2 失败 / 3 已关闭 / 4 已退款；开票 1 待开票 / 2 已开票 / 3 已驳回 / 4 已作废。

**步骤**（商业版可配，社区版固定 1 步）：每类 1 到 3 步。

- 前面的步骤「通过」只是流转到下一步，钱和单据都不动；**最后一步「通过」才执行原动作**。任一步「驳回」即结束并执行原驳回。
- 每一步可以指定哪些角色能审；**没指定角色的步骤，谁能审跟原来一样**：持有该类原「通过 / 驳回」接口权限点的角色
  （退款 `admin:refunds::approve:post` / `admin:refunds::reject:post`，提现 `admin:withdrawals::approve:post` / `…::reject:post`，
  线下入款通过和驳回都是 `admin:payments::confirm:post`（驳回没有原接口，能确认收款的人也能驳回），开票 `admin:fapiao-requests::issue:post` / `…::reject:post`）。超级管理员不受步骤角色限制。
- 「能否连审」：关掉后，同一张单据审过前面任何一步的人，后面的步骤（通过或驳回）都不能再审。超级管理员也受这条限制。
- 单据从**第一次被审批**起按当时的配置走完；之后改配置只影响还没开始审的单据。
- 出厂配置：每类 1 步、不限角色、可以连审——与改造前完全一样。

**谁能看到哪一类**：按原列表页的权限点逐类过滤（退款 `admin:refunds:get`、提现 `admin:withdrawals:get`、
线下入款 `admin:payments:get`、开票 `admin:fapiao-requests:get`）。看不到的类，列表、详情、审批记录里都不会出现。

**谁能进审批中心**：角色勾了审批中心的列表权限点，**或者**勾了上面任意一个老查看权限点，都能进审批中心的列表、详情、
审批记录（后端把四个老查看权限点登记为这三个接口的「替代权限点」，以后新建的角色只勾老权限也行）。
**谁能在审批中心审**：「通过」接口在角色勾了 `admin:approvals:::approve:post`，**或者**有任一类原来的通过权限点
（退款 `admin:refunds::approve:post`、提现 `admin:withdrawals::approve:post`、线下入款 `admin:payments::confirm:post`、
开票 `admin:fapiao-requests::issue:post`）时放行；「驳回」接口同理（`admin:approvals:::reject:post`，或退款 / 提现 / 开票原来的驳回权限点、
线下入款的确认收款权限点）。进来以后按类把关，**不会多给**：

- 没勾审批中心「通过 / 驳回」、只靠原权限点进来的角色，只能审它原本就能审的那一类。比如只有退款通过权限的，
  能在审批中心通过退款，不能通过提现；就算管理员把它配进了提现某一步的角色里，也要先勾审批中心的「通过」才行。
- 勾了审批中心「通过 / 驳回」的角色：步骤没配角色时按这一类原来的权限点判断，配了角色时按配置判断（和以前一样）。
- 列表里的 `can_approve` / `can_reject` 已经把这些都算进去了，按它亮按钮即可。

## 2. 审批中心接口

### 2.1 列表 `GET /api/v1/admin/approvals`

| 参数 | 说明 |
|---|---|
| `type` | 类型，可多个用逗号分隔（`refund,withdrawal`）；不传 = 能看到的全部 |
| `status` | `pending` / `approved` / `rejected` / `closed`；不传 = 全部 |
| `mine` | `1` = 只看「当前这一步我能审」的（待我审批）；会自动只看待审核 |
| `tenant_id` | 申请人（客户 / 租户 ID） |
| `keyword` | 单号或客户名称，模糊匹配 |
| `start_time` / `end_time` | 申请时间 |
| `page` / `limit` | 分页 |

按申请时间倒序。返回：

```json
{
  "list": [{
    "type": "refund", "type_title": "退款", "id": 12, "no": "RF20261203…",
    "tenant_id": 5, "tenant_name": "某某科技", "username": "alice",
    "amount": "40.00", "status": "pending", "raw_status": 0,
    "summary": "退款原因：多充了",
    "created_at": "2026-12-03 10:00:00",
    "current_step": 1, "total_steps": 2, "current_step_name": "财务初审", "final_step": false,
    "can_approve": true, "can_reject": true, "reject_supported": true,
    "final_fields": [], "blocked_reason": ""
  }],
  "count": 1,
  "types": [{"type": "refund", "title": "退款", "pending": 3}, {"type": "withdrawal", "title": "提现", "pending": 0}]
}
```

- `summary`：一句中文摘要，列表直接显示。按类型：退款「退款原因：…」；提现「提现到支付宝 / 微信 / 银行卡 · 户名」；
  线下入款「线下充值 / 订单付款 / 账单付款 · 对公转账 / USDT」；开票「电子普票 / 纸质普票 / 增值税专票 · 账单 账单号」。
- `types`：这个人能看到的类型和各自的待审数，页签与角标用（不受其他筛选条件影响）。一个都没有时页面显示「没有可审批的类型」。
- `current_step` / `current_step_name` / `final_step` / `can_*` 只对待审核的单据有意义；已结束的 `current_step=0`。
- `final_step=true` 表示这一步通过就会执行原动作（退款 / 放款 / 到账 / 开票），按钮文案可以写成「通过并退款」「确认到账」之类。
- `can_approve` / `can_reject`：当前这一步「我」能不能审。为 false 时 `blocked_reason` 说明原因：`role`（角色不对）、
  `same_approver`（不能连审，我审过前面的步骤）、`center_permission`（步骤里配了这个角色，但它既没勾审批中心的
  「通过 / 驳回」权限点、也没有这一类原来的通过 / 驳回权限点；勾上审批中心的「通过 / 驳回」即可）。
  按钮置灰并提示。
- `final_fields`：最后一步通过时可以带的字段（见 2.3），前端在 `final_step=true` 时出对应输入框。
- `reject_supported`：**这张单据**能不能驳回（不是按类型）。目前只有线下入款里网关渠道（支付宝、微信、易支付……）的单子是 false，
  其余都是 true。为 false 时不出驳回按钮（`can_reject` 也是 false）。

### 2.2 详情 `GET /api/v1/admin/approvals/:type/:id`

返回列表里那一行的全部字段，外加：

```json
{
  "flow": {
    "total_steps": 2, "current_step": 2, "allow_same_approver": false, "started": true,
    "steps": [
      {"step": 1, "name": "财务初审", "role_ids": [3], "roles": [{"id": 3, "name": "财务专员", "deleted": false}],
       "anyone_with_permission": false, "state": "approved", "record": { …审批记录… }},
      {"step": 2, "name": "财务主管复核", "role_ids": [4], "roles": [ … ], "anyone_with_permission": false, "state": "current"}
    ]
  },
  "biz": { …按类型的单据原始字段，见下表… },
  "records": [ …这张单据的全部审批记录，按时间正序… ]
}
```

- `flow.steps[].state`：`approved` 已通过、`rejected` 在这一步被驳回、`current` 当前待审、`waiting` 还没轮到；
  改造前就处理完的历史单据没有审批记录，`state` 为空串。
- `anyone_with_permission=true`：这一步没指定角色，持有原审批权限点的人都能审，页面显示「有该类审批权限的人」。
- `started=true`：已经开始审，按开始时的配置走（之后改配置不影响它）。

`biz` 的字段：

| type | 字段 |
|---|---|
| `refund` | `refund_no` `payment_id` `order_id` `amount` `reason` `status` `remark` `gateway_refund_id` `approved_by` `approved_at` `completed_at` `created_at`；原支付单 `payment_no` `payment_method` `payment_type` `payment_amount` `payment_related_type` `payment_related_id`；`refund_method`（2.6.0.0 起，见下）；`initiated_by_admin` `initiated_by_admin_name` `initiated_by_me`（2.6.3.1 起，见下）；`notices`（见下「退款的提示」） |
| `withdrawal` | `withdraw_no` `asset_account_id` `account_type` `account_name` `amount` `method` `account_holder` `account_no` `status` `remark` `approved_by` `approved_at` `review_note` `payout_ref` `created_at` |
| `offline_payment` | `payment_no` `type`（`pay` 订单 / `recharge` 充值） `payment_method`（`offline` / `usdt`） `amount` `currency` `foreign_amount` `related_type` `related_id` `order_no` `status` `remark` `gateway_transaction_id` `voucher_url` `voucher_note`（客户上传的水单） `paid_at` `created_at` |
| `fapiao` | `request_no` `invoice_id` `invoice_no` `fapiao_type`（1 电子普票，其余纸质） `amount` `title_snapshot`（抬头快照对象） `status` `reject_reason` `file_url` `express_company` `express_no` `remark` `issued_at` `created_at` |

`voucher_url` 是客户填的外链，渲染成链接时加 `rel="noopener noreferrer"`、新窗口打开（与支付记录页一致）。

退款的 `refund_method`（2.6.0.0 起）：客户申请时选的退款方式，`original` 原路退回 / `balance` 退到余额 / `""` 查不到。
口径和退款列表的 `refund_method` 完全一样（第 4 节末尾）：申请时另存的那份，审批、驳回都不动它；这个字段上线前的老单，
还没处理时从 `remark` 取，已经审批或驳回过的查不到、为空串，页面显示「—」。有了它，详情页不用再另外调原退款接口取退款方式。
充值单的退款不管选了什么都原路退回（再往余额里加就是凭空生钱），`refund_method` 仍如实给客户当初选的。

退款的 `initiated_by_admin` / `initiated_by_admin_name`（2.6.3.1 起）：管理员在后台「支付记录」里对多收的钱点「退回多收的钱」
（`POST /api/v1/admin/payments/:id/duplicate-refund`）代客户发起的退款单，是发起的管理员 ID 和用户名；客户自己申请的是 `0` / `""`。
`initiated_by_me`：发起人就是当前看详情的管理员时为 `true`（其余 `false`）。允许发起人自己审批（只有一个管理员的站也能退），
前端可以据此在通过按钮旁提示「这张是你自己发起的」；发起和审批在操作日志里各有一条。

**退款的提示 `notices`**：退款通过以后还要管理员自己处理的事，数组，没有就是 `[]`。每条
`{"key": "manual_payout", "message": "…", "vars": {…}}`：`key` 给前端认，`message` 是按请求语言拼好的话，直接显示就行。
还没审的单子给的是预告（现在通过会怎样；`manual_payout` 会写明通过之前先不要打款），审过的给通过时记下的。同一份提示还在：审批结果的 `notices`（2.3）、
退款列表 / 详情的 `extra.notices`、运营提醒。

| key | 什么时候有 | vars |
|---|---|---|
| `manual_payout` | 选的是原路退回，但渠道没有退款接口（对公转账、USDT、易支付、没声明 `refund` 的外部插件）：系统只登记，钱要管理员自己打给客户 | `channel` 渠道名（插件标题，中文；`message` 里的已按请求语言换好）、`method` 渠道代码、`amount` 金额 |
| `balance_unsure` | 余额付的，但扣款流水没有或对不上（很早的老数据），查不到当初扣的是赠送还是现金：先整笔退到客户的赠送余额（不能提现），请管理员核对后调账。通过以后才有，没有预告 | `amount` 金额 |
| `order_partial` | 组合支付（余额 + 渠道）只退完了其中一笔：不算全额退款，订单、机器、优惠券都不动。只是说明，不发运营提醒 | `paid` 订单实付、`refunded` 退完这笔一共退了多少 |
| `renew_kept` | 退的是续费单：机器不终止，到期日不往回减 | `instance` 机器、`expires` 现在的到期日 |
| `renew_upstream_pending` | 同上，而且客户约过降配、上游还没续满：到时系统会自动去上游续，不想续要先改到期日 | 多一个 `held_from` 上游只续到哪天 |
| `spec_kept` | 退的是升降配单：机器不终止，规格不改回去 | `instance` |
| `instance_transferred` | 新购单退了，但机器已经过户给别的客户：不动 | `instance` |
| `instance_kept` | 新购单退了，但机器后来续过费、升过配、付过账单（没退的）：不终止 | `instance`、`orders` 那几张订单号（到期自动续费的写「自动续费」，账单写「账单 + 账单号」，最多列最近 3 张） |
| `instance_unpaid` | 退的是续费 / 升降配单，而新购单早就退了、也没有别的有效订单：机器还在运行，该不该停由管理员定 | `instance` |
| `coupon_returned` | 全额退款，用掉的优惠券退回给客户。说明，不发运营提醒（下面一条也是） | `code` 券码 |
| `coupon_expired` | 全额退款，但优惠券已经过期，不退 | `code` |

**什么时候算全额退款**（#124）：这张订单各支付单已退的合计达到订单实付才算，订单变「已退款」。组合支付只退一笔不算。
只有新购单全额退款才终止机器；审批通过、审批中心、系统自动退款（域名、邮箱没办成）是同一个判断。
推广佣金按「这次退的 / 订单实付」的比例冲回。用掉的优惠券没过期就退回来（变回可用，客户的券列表里能看到）；
部分退款不退券。每张订单各退一次：退回的券又用在别的订单上，那张也全额退款、券没过期就再退回来。

客户申请退款（`POST /api/v1/refunds`）时，订单的机器已经过户给别的客户的回 **60848**，不建退款单。

### 2.3 通过 `POST /api/v1/admin/approvals/:type/:id/approve`

请求体（全部可选）：

```json
{ "comment": "意见", "step": 1, "total_steps": 2,
  "payout_ref": "", "trade_no": "", "file_url": "", "express_company": "", "express_no": "" }
```

| 字段 | 用在 | 说明 |
|---|---|---|
| `comment` | 每一步 | 这一步的意见，**只进审批记录**，客户看不到（不再当备注写进退款单、提现单、支付单、开票申请）。驳回时的 `comment` 是驳回原因，照旧写进原单据给客户看（见 2.4） |
| `step` / `total_steps` | 每一步 | **请每次都带上**：对话框里展示的那一份详情的 `current_step`、`total_steps`（用户确认的是哪一步、以为一共几步）。和单据现在的真实步骤对不上时回 **73015**，钱和进度都不动，见下面「按旧数据审」 |
| `payout_ref` | 提现最后一步 | 银行 / 渠道回执号 |
| `trade_no` | 线下入款最后一步 | 银行流水号 / 链上哈希；不填按 `manual-<支付单号>` |
| `file_url` | 开票最后一步 | 电子普票**必填**（文件地址）。只接受 `http://` 或 `https://` 开头、带域名的完整地址，最长 512 个字符，否则回 **66118**（原开票接口同样校验，安全检查第 5 条）；客户控制台会把它当链接打开 |
| `express_company` / `express_no` | 开票最后一步 | 纸质发票**必填** |

返回：

```json
{"type": "refund", "id": 12, "action": "approve", "step": 1, "total_steps": 2,
 "finished": false, "next_step": 2, "next_step_name": "财务主管复核", "status": "pending"}
```

`finished=true` 表示原动作已执行（`status` 变成 `approved`）；`false` 表示只是流转到 `next_step`。
退款最后一步通过时可能带 `notices`（见 2.2「退款的提示」）：要显示给审批人看，不能只弹「已通过」。

**按旧数据审（73015）**：对话框打开着的时候，单据可能已经变了——别人审过了前一步，或者管理员改了流程（还没开始审的单据
按当前配置算总步数）。审批人看到的是「这一步通过后还要第 2 步审，钱和单据都还不动」，实际提交的却可能是最后一步，
会直接退款 / 放款 / 入账 / 开票。所以：

- 通过、驳回都带上 `step`、`total_steps`（取对话框里展示的那份详情）。后端锁住这张单据的进度以后核对，对不上回：

  ```json
  {"code": 73015, "success": false, "message": "这张单据刚被别人审过，现在的步骤和你看到的不一样，请刷新后再审",
   "data": {"current_step": 2, "total_steps": 2, "current_step_name": "财务主管复核", "final_step": true, "status": "pending"}}
  ```

  这时什么都没做（不写记录、不流转、不动钱）。前端用 `data` 刷新对话框（标题、「这一步」、通过后会发生什么、
  退款的不可逆提醒、最后一步要填的字段），醒目地提示「这张单据刚被别人审过，现在是第 N 步 / 已经是最后一步」，
  让审批人重新确认；同时刷新列表。
- 只带 `step` 也行，只核对步骤；但还没开始审的单据流程被改了（比如两步改成一步）时只有 `total_steps` 能发现，建议两个都带。
- 不带（或传 0）不核对，和以前一样：老前端、原接口不受影响。
- 单据状态不用另带：只有待审的单据能审，别人已经审完（不再待审）时照旧回 73003。

### 2.4 驳回 `POST /api/v1/admin/approvals/:type/:id/reject`

请求体 `{"comment": "驳回原因", "step": 1, "total_steps": 2}`，**原因必填**（73008），最长 500 字（开票的驳回原因按库里的长度截到 255 字）。
`step` / `total_steps` 与 2.3 相同：请带上，对不上回 73015、什么都不做。
任何一步都能驳回，驳回即结束，执行原驳回逻辑；原因同时写进原单据（退款的拒绝原因、提现的审核说明、开票的驳回原因、
线下入款支付单的备注）。返回结构同 2.3，`finished=true`、`status=rejected`。`reject_supported=false` 的单据回 73007
（目前只有线下入款里网关渠道的待支付单，见第 1 节），什么都不做。

**线下入款的驳回**：把这张待支付单关闭（状态 3），与网关支付单超时关闭走同一段逻辑，钱没到账所以余额、流水都不动。

- 充值单：关闭即结束，客户要充值得重新发起一笔。
- 订单的付款单：只关支付单、**订单不动**，仍是待支付——客户可以在订单上重新发起付款（换渠道也行），
  到了付款截止时间没付，订单照常超时取消。与网关支付单被关闭后的表现一致。
- 关闭后原「确认收款」接口也确认不了这张单（与超时关闭的支付单一样）。例外：USDT 配了链上监听、客户事后真的转了账，
  监听回调会照常给**充值单**入账（与网关充值单超时关闭后扫码付款的处理一致，钱确实收到了）。
- **给客户看的驳回原因**：支付记录接口（客户端 `GET /api/v1/payments`，管理端 `GET /api/v1/admin/payments`、`/admin/payments/:id`）
  的每一条多了字段 **`reject_reason`**（字符串）：
  - 被驳回关闭的线下支付单：就是管理员填的驳回原因本身（不带操作人、不带内部备注），例如 `"银行流水里没有这笔转账"`；
  - 其它所有支付单（待支付、已支付、超时关闭、随订单取消关闭……）：空串 `""`。
  - 客户控制台的支付记录里，`status=3`（已关闭）且 `reject_reason` 非空时显示「已驳回：<原因>」，为空时照旧显示「已关闭」。
- 支付单备注 `remark` 里追加 `[线下入款驳回：原因]`（不带操作人，谁驳回的看审批记录）。客户端显示驳回原因请用
  `reject_reason`。
- **客户端支付记录（`GET /api/v1/payments`）不再返回 `remark` 和 `extra`**（安全检查第 9 条）：`remark` 里有内部文字（确认收款的备注、
  驳回时追加的说明），`extra` 是内部扩展字段。客户端每一条只有这些字段：`id` `payment_no` `tenant_id` `tenant_name` `user_id`
  `username` `order_id` `order_no` `invoice_id` `invoice_no` `amount` `currency` `foreign_amount` `pay_method` `third_party_no`
  `status` `paid_at` `created_at` `updated_at` `voucher_url` `reject_reason`。管理端的支付记录接口不变。
  客户控制台现有代码不用改（只用到其中几项，本来就不读 `remark`）。
- 系统里没有「支付单被驳回」这类现成的通知事件，这一批没有新造，客户靠支付记录看到。
- **订单详情提示被驳回**（2.6.0.0）：客户端 `GET /api/v1/orders/:id`、管理端 `GET /api/v1/admin/orders/:id` 的 `data`
  在原字段旁边多一个 `offline_payment_rejected`（对象或 `null`）。这张订单**最近的一张**支付单是被驳回关闭的线下付款单时非空：
  ```json
  "offline_payment_rejected": {"payment_id": 321, "payment_no": "PAY202612080321", "payment_method": "offline",
                               "reason": "银行流水里没有这笔转账", "rejected_at": "2026-12-08 21:30:00"}
  ```
  `payment_method` 是 `offline`（对公转账）或 `usdt`；`reason` 同支付记录的 `reject_reason`；`rejected_at` 是关闭时间。
  客户之后又发起了付款（有更新的支付单）、订单已经付了、最近那张是超时 / 随订单取消关闭的，都是 `null`。
  订单待支付（`status=0`）时建议在详情顶部提示「您提交的线下付款已被驳回：{reason}，可以重新付款或联系客服」。
- **订单列表也带**（2.6.0.0 跟进 #27）：客户端 `GET /api/v1/orders`、管理端 `GET /api/v1/admin/orders` 的 `data.list` 每一项
  在原字段旁边多一个 `offline_payment_rejected`，和详情里的同名字段同含义、同类型（对象或 `null`），整页一条 SQL 取。
  `data` 仍是 `{list, count}`，原有字段不变。客户订单页直接读列表里的这个字段，**不用再对每张待支付订单单独查详情**；
  老后端的列表没有这个字段（`undefined`），想兼容老后端的话 `undefined` 时再退回查详情。
  代理商的开放接口 `GET /api/open/v1/orders/:id`、`GET /api/open/v1/orders` 复用客户端 handler，同样带这个字段（列表 2.6.0.0 起）。

**线下充值单自动关闭**（2.6.0.0）：对公转账 / USDT 的**充值**待支付单，创建超过 N 天、客户没上传付款凭证、审批中心也没开始审的，
由「订单超时」定时任务（`order_timeout`）自动关闭（状态 3，和超时关闭同一句；`remark` 追加「[N 天内没有上传付款凭证，自动关闭]」，
不写 `reject_reason`，客户端照旧显示「已关闭」）。N 是系统配置 `billing.offline_recharge_expire_days`（「系统配置 → 计费催收 →
线下充值单超时(天)」，出厂 7，填 0 = 不自动关，即以前的行为）。传了凭证的、审批已经开始的一律不动，等财务通过或驳回；
订单的付款单不在此列（随订单超时取消一起关；传过凭证的见下一段）。关掉以后 USDT 监听真到账了照常入账；对公转账事后才转账的，要客户重新发起或财务调账。

**订单传过付款凭证，到付款时限先不取消**（#124）：对公转账 / USDT 的订单，客户传过付款凭证、或审批中心已经开始审的，过了付款时限
（`extra.expires_at`）不会自动取消，订单仍是待支付（`status=0`），**最多再留 7 天**。提前结束的办法：财务通过（照常入账开通）、
财务驳回（订单在下一轮「订单超时」任务里取消，约 10 分钟内）、客户或管理员取消订单。到了上限还没人处理，订单自动取消、支付单关闭、
冻结的余额退回、优惠券可以再用。等确认期间优惠券仍算被这张订单占用。过了付款时限还留着、以及到上限取消时，各发一次运营提醒（事件 `pay.duplicate`）。

- 订单详情、列表（客户端和管理端）：在等确认的订单 `extra.voucher_hold_until` 是最多留到什么时候（RFC3339）；没有这个字段 = 没在等。
  有它时不要再按 `extra.expires_at` 显示倒计时或「已超时」，改成「已提交付款凭证，等待财务确认，订单最多保留到 {时间}」。
- 客户传凭证接口成功时 `data.hold_until` 是同一个时间；充值单没有（`data` 仍为空）。
- 过了付款时限的订单不能再发起新的付款（照旧回「订单已过期」），只能等财务确认，或取消后重新下单。

**客户换付款凭证**（客户控制台 `POST /api/v1/payments/:paymentNo/voucher`，安全检查第 7 条）：线下入款在审批中心**开始审以后**
（有了审批进度，比如两步配置里第 1 步已经审过），客户再上传或更换付款凭证会回 **66603**「这笔付款已经在审核中，不能再更换付款凭证；
如需更正请联系客服」，凭证不变。客户控制台拿到 66603 时原样提示即可（可以把「上传凭证」按钮置灰）。还没开始审的照旧可以换。

### 2.5 审批记录 `GET /api/v1/admin/approval-records`

参数：`type`（可多个，逗号分隔）、`biz_id`（单据 ID，配合 `type`）、`tenant_id`、`admin_id`、`action`（`approve` / `reject`）、
`source`（`center` 审批中心 / `legacy` 原接口）、`start_time` / `end_time`、`page` / `limit`。按时间倒序，只列能看到的类型。

```json
{"list": [{"id": 1, "type": "refund", "type_title": "退款", "biz_id": 12, "biz_no": "RF…", "tenant_id": 5,
  "step": 1, "total_steps": 2, "step_name": "财务初审", "action": "approve", "final": false,
  "admin_id": 7, "admin_name": "zhangsan", "role_id": 3, "role_name": "财务专员",
  "comment": "初审通过", "source": "center", "created_at": "2026-12-03 10:05:00"}], "count": 1}
```

`final=true` 表示这一条执行了原动作（最后一步通过、或驳回）。审批记录只追加，不能改不能删。
原接口（第 4 节）成功时也会写一条，`source=legacy`。

## 3. 审批流程配置（商业版）

### 3.1 查看 `GET /api/v1/admin/approval-flows`

`data.list` 是本版本里每一类的配置；`data.can_edit` 表示当前这个人能不能改流程——**只有超级管理员是 `true`**（见 3.2），
为 `false` 时配置页只读，隐藏「保存」按钮：

```json
{"type": "refund", "title": "退款",
 "steps": [{"step": 1, "name": "审核", "role_ids": [], "roles": [], "anyone_with_permission": true}],
 "allow_same_approver": true, "is_default": true, "reject_supported": true,
 "approve_authority": "admin:refunds::approve:post", "reject_authority": "admin:refunds::reject:post",
 "in_progress": 0, "updated_by": 0, "updated_at": ""}
```

- `is_default=true`：没配过，用的是出厂配置（1 步、不限角色、可以连审）。
- `reject_supported`：这一类能不能驳回（按类型）。线下入款这一类是 true，但其中网关渠道的单子不能驳回（见第 1 节），
  具体某张单据看审批中心列表 / 详情里的 `reject_supported`。
- `in_progress`：已经开始审、还没走完的单据数。改配置前提示「这 N 张单据仍按原配置走完」。
- `approve_authority` / `reject_authority`：步骤不指定角色时按这两个权限点判断，页面可以提示「不指定角色 = 有『退款-通过』权限的人」。
- 角色已被删除的，`roles[].deleted=true`，名称后标「已删除」；这一步除超级管理员外没人能审，提示管理员改掉。

### 3.2 修改 `PUT /api/v1/admin/approval-flows/:type`

**只有超级管理员能改**（主人 2026-12-03 定，安全检查第 8 条）：不是超级管理员的，就算角色勾了「审批流程-修改」也回 **73016**
「只有超级管理员能修改审批流程」，配置不变。理由：流程决定谁来审、几步、能否连审，能改流程的人可以把自己的角色配进每一步、
再打开连审，多步审核就形同虚设。查看照旧按「审批流程-查看」权限点。每次修改都记进管理端操作日志（谁、什么时候、请求内容），
配置上也记着最后修改的人（`updated_by`）。

```json
{"steps": [{"name": "财务初审", "role_ids": [3]}, {"name": "财务主管复核", "role_ids": [4]}], "allow_same_approver": false}
```

- `steps` 1 到 3 项（73010）；`name` 最多 32 字（73012），留空自动叫「第 N 步」（只有 1 步时叫「审核」）；
  `role_ids` 可以为空（= 按原权限点），角色必须存在且没删（73011），重复的自动去掉。
- `allow_same_approver` 不传时（安全检查第 6 条）：**1 步 = `true`**（和出厂一样）；**多步 = `false`**（同一个人不能连审两步）；
  这一类已经保存过多步配置的，不传就保留原来存的值。前端新建多步配置时，「允许同一个人审多步」开关默认不勾，建议每次都把开关的值传上来。
- 改回出厂配置：传 1 步、不指定角色、`allow_same_approver: true`。
- 角色候选用现有的角色列表接口。返回值同 3.1 的一项。

## 4. 原有审批接口（保留可用）

原来几个审批页用的接口都还在，路径、参数、返回都没变：

| 类型 | 通过 | 驳回 |
|---|---|---|
| 退款 | `POST /api/v1/admin/refunds/:id/approve` | `POST /api/v1/admin/refunds/:id/reject` |
| 提现 | `POST /api/v1/admin/withdrawals/:id/approve` | `POST /api/v1/admin/withdrawals/:id/reject` |
| 线下入款 | `POST /api/v1/admin/payments/:id/confirm`（确认收款） | 无原接口，只能在审批中心驳回 |

开票（商业版）：通过 `POST /api/v1/admin/fapiao-requests/:id/issue`，驳回 `POST /api/v1/admin/fapiao-requests/:id/reject`。

它们的含义仍是「执行动作」：

- 出厂 1 步：与改造前完全一样，只是成功后多写一条审批记录（`source=legacy`）。
- 配成多步后，原「通过」接口**只有在前面的步骤都已通过、当前是最后一步时才执行**，并同样检查这一步的角色和能否连审；
  还有前置步骤没审完时回 **73006**「已启用多步审核，请先在审批中心完成前面的步骤」，钱和状态都不动。
  所以原接口回成功，就一定代表钱 / 单据已经按原逻辑处理了。
- 原「驳回」接口在任何一步都能用，驳回即结束，同样检查当前这一步的角色。
- 确认收款接口对**任何渠道**的待支付单都经过审批流（以前支付宝、微信等网关渠道的待支付单不经过，多步时能被一个人确认，已修）：
  出厂 1 步时照旧直接确认、多写一条审批记录；多步时前面的步骤没审完回 73006。
  网关回调、管理员「同步渠道状态」（向网关查单）不是人工确认，不经过审批流。
- 系统自动退款（订单部分开通失败自动退到余额）不经过审批流，与改造前一样。USDT 配了链上监听的，到账回调自动确认，
  也不经过审批流（和网关回调一样，不是人工审批）。

新控制台建议全部改用审批中心接口；原接口给经典版后台和已有脚本用。

**退款单的退款方式（`refund_method`）**：退款列表 / 详情接口（管理端 `GET /api/v1/admin/refunds`、`/admin/refunds/:id`，
客户端 `GET /api/v1/refunds`）里的 `refund_method` 现在有值：`original` 原路退回 / `balance` 退到余额。
以前这个字段一直是空的，退款方式只在 `remark` 里，审批或驳回时会被备注覆盖；现在申请时另存了一份，审批、驳回都不动它。
`remark` 的用法不变（审批后是审批备注，驳回后是驳回原因，`reject_reason` 照旧从这里来）。
这次改动之前就已经审批或驳回的老退款单，退款方式已经被覆盖、没有回填，`refund_method` 为空串，页面显示「—」即可。

申请退款、「退回多收的钱」不传 `refund_method` 时：渠道会自动打款的（支付宝、微信……）默认 `original`；不会自动打款的
（对公转账、USDT、易支付、没声明 `refund` 的外部插件）默认 `balance`。充值单除外，充值退款只能是把钱退出去，默认 `original`。
不会自动打款的渠道明确选了 `original`：`POST /api/v1/admin/refunds/:id/approve` 回**成功码 60847**（不是 60830），
退款单 `extra.manual_payout=true`（客户端列表也有这个键）。看到它，页面不能写成「已退到原支付账户」。

## 5. 对账

把 `make reconcile`（`docs/finance_reconcile.sql`）的 5 项检查做成接口。**违规行数与脚本在同一个库上逐项一致**
（接口用的就是脚本里的原句，测试会逐条比对）。异步执行：发起后立刻返回，轮询详情看状态。只读：业务表只有查询，
整轮在一个只读事务里跑；同一时刻只会有一轮在跑。

### 5.1 发起 `POST /api/v1/admin/reconcile/runs`

无请求体。返回这一轮（`status=running`）。已有一轮在跑时不新开，返回正在跑的那一轮，`already_running=true`，
前端提示「已有一次对账在运行」并直接跳到它。

### 5.2 历史 `GET /api/v1/admin/reconcile/runs?status=&page=&limit=`

`status`：`running` / `succeeded` / `failed`。按发起时间倒序，每一项的结构同 5.3。

### 5.3 详情 `GET /api/v1/admin/reconcile/runs/:id`

```json
{"id": 3, "status": "succeeded", "triggered_by": 1, "triggered_name": "admin",
 "started_at": "2026-12-03 10:00:00", "finished_at": "2026-12-03 10:00:01", "duration_ms": 420,
 "total_violations": 9, "error": "",
 "checks": [
   {"no": 1, "key": "chain_break",
    "title": "余额变动记录前后接不上",
    "description": "同一个客户资产账户的余额变动记录按时间排下来，有一条的「变动前余额」和上一条的「变动后余额」对不上——…常见原因：…",
    "name": "检查1 余额链断裂(本条balance_before≠上一条balance_after)",
    "ref_type": "asset_transactions",
    "technical": {"check_name": "检查1 余额链断裂(本条balance_before≠上一条balance_after)", "tables": ["asset_transactions"],
                  "rule": "同一 account_id 按 (created_at, id) 排序，本条 balance_before ≠ 上一条 balance_after",
                  "baseline": "可能有历史存量（种子或导入数据），先和上次的结果比，新增的才需要排查"},
    "violations": 1, "detail_count": 1, "truncated": false}
 ]}
```

- **页面显示 `title` 和 `description`**（白话：发生了什么、可能的原因，财务人员看得懂）。表名、字段这些放在 `technical` 里
  （`check_name` 脚本里的检查名、`tables` 涉及的表、`rule` 判定规则、`baseline` 历史存量怎么看），默认折叠，排查时展开。
  `name` 仍是脚本里的检查名（与 `technical.check_name` 相同），和命令行 `make reconcile` 的输出对照用，不要当标题显示。
- 文案按检查编号从当前版本取，以前跑过的对账记录也显示新文案。
- `status=running` 时 `checks` 先给出 5 项占位（`violations=0`），1～2 秒轮询一次详情，变成 `succeeded` / `failed` 再刷新。
- `failed` 时看 `error`（例如单条语句超时）。进程中途退出（重启、发版）留下的「运行中」，心跳停了约 1 分钟后，下次发起时就会被标成失败、开新的一轮。
- 每项 `violations` 是违规行数（与脚本一致）。`violations=0` 显示绿色。
- 检查 3、检查 5 应恒为 0，命中说明有新写入违反了记账口径，页面可以标红加重；检查 1、2、4 可能有历史存量，
  基线说明见 `docs/finance-ledger.md` §5。
- 差异明细每项最多存 500 行，超过时 `truncated=true`，页面提示「只列出前 500 行，共 N 行」。

检查项一览：

| no | key | `title` |
|---|---|---|
| 1 | `chain_break` | 余额变动记录前后接不上 |
| 2 | `balance_tail` | 账户余额和最后一条变动记录对不上 |
| 3 | `at_direction` | 余额变动方向和类型不符 |
| 4 | `payment_missing_tr` | 收到的钱没有记进交易流水 |
| 5 | `tr_sign` | 交易流水的正负号记反了 |

### 5.4 差异明细 `GET /api/v1/admin/reconcile/runs/:id/diffs?check=1&page=&limit=`

`check` 必填（1 到 5，73052）。`limit` 默认 50，最大 200。

```json
{"list": [{"id": 1, "check_no": 1, "ref_type": "asset_transactions", "ref_id": 88, "detail": { … }}],
 "count": 1, "truncated": false, "violations": 1}
```

`detail` 按检查项：

| 检查 | `ref_type` / `ref_id` | `detail` 字段 |
|---|---|---|
| 1 | `asset_transactions` / 断开的那条流水 | `account_id` `transaction_id` `type` `prev_transaction_id` `prev_balance_after` `balance_before` `gap` `created_at` |
| 2 | `asset_accounts` / 账户 | `account_id` `tenant_id` `account_type` `account_name` `balance` `last_balance_after` `diff` `last_transaction_id` `last_transaction_at` |
| 3 | `asset_transactions` / 流水 | `transaction_id` `account_id` `type` `amount` `balance_before` `balance_after` `related_type` `related_id` `description` `created_at` |
| 4 | `payments` / 支付单 | `payment_id` `payment_no` `tenant_id` `type` `amount` `payment_method` `related_type` `related_id` `paid_at` `created_at` |
| 5 | `transaction_records` / 交易流水 | `record_id` `tenant_id` `type` `amount` `payment_id` `related_type` `related_id` `description` `created_at` |

金额都是字符串。可以给 `tenant_id`、`account_id`、`payment_no` 做跳转（客户详情、资产账户流水、支付记录）。

## 6. 权限点

新接口的权限点都在 `tools/seed/seedmenu/zz_finance.go`，启动时自动补进权限点表：

| 权限点 | 接口 | 版本 |
|---|---|---|
| `admin:approvals:get` 审批中心-列表 | `GET /approvals` | 两版 |
| `admin:approvals:::get` 审批中心-详情 | `GET /approvals/:type/:id` | 两版 |
| `admin:approvals:::approve:post` 审批中心-通过 | `POST /approvals/:type/:id/approve` | 两版 |
| `admin:approvals:::reject:post` 审批中心-驳回 | `POST /approvals/:type/:id/reject` | 两版 |
| `admin:approval-records:get` 审批中心-审批记录 | `GET /approval-records` | 两版 |
| `admin:reconcile:runs:post` 对账-发起 | `POST /reconcile/runs` | 两版 |
| `admin:reconcile:runs:get` 对账-历史记录 | `GET /reconcile/runs` | 两版 |
| `admin:reconcile:runs::get` 对账-详情 | `GET /reconcile/runs/:id` | 两版 |
| `admin:reconcile:runs::diffs:get` 对账-差异明细 | `GET /reconcile/runs/:id/diffs` | 两版 |

商业版另有：`admin:approval-flows:get` 审批流程-查看（`GET /approval-flows`）、`admin:approval-flows::put` 审批流程-修改（`PUT /approval-flows/:type`）。
修改接口另外要求是超级管理员（3.2），只勾了这个权限点的非超管调用会回 73016；配置页按 `can_edit` 出保存按钮。

审批中心的权限点第一次补进库时，**只有查看类三项**（列表、详情、审批记录）会自动授给原来有任一类查看权限的角色，
原审批页跳到审批中心后财务人员不会突然看不到。**「通过」「驳回」两项不自动授**（安全检查第 2 条）：老角色照旧能审，
靠的是下面说的放行规则（有这一类原来的通过 / 驳回权限点就能在审批中心审这一类），而且每一类仍按它原来的权限点把关——
只有开票权限的老角色，就算被配进退款的步骤，也审不了退款。不会多给：审批中心里每一类仍按原权限点过滤。审批流程配置和对账是新能力，不自动授，由管理员在角色管理里勾选。
另外，以后新建的角色即使没勾审批中心的这 5 个点，只要有对应的老权限点也能用审批中心（第 1 节「谁能进 / 谁能审」）：
这是后端的放行规则，不往角色里写数据。

菜单建议：审批中心在角色有 `admin:approvals:get` **或**有 `admin:refunds:get`、`admin:withdrawals:get`、`admin:payments:get`、
`admin:fapiao-requests:get` 任意一个时显示（与后端放行条件一致；`/admin/info` 返回的是角色实际勾选的权限点，前端要自己做这个「或」）；对账页要 `admin:reconcile:runs:get`，「发起对账」按钮要 `admin:reconcile:runs:post`。
审批中心的「通过 / 驳回」按钮不用前端判断权限点，按列表返回的 `can_approve` / `can_reject` 显示。
「审批流程」入口要 `admin:approval-flows:get`。

## 7. 错误码

| code | 文案 | 什么时候 |
|---|---|---|
| 73000 | 请求参数不对 | 状态 / 时间格式不对 |
| 73001 | 审批类型不存在 | `type` 写错，或本版本没有这一类（社区版的 `fapiao`） |
| 73002 | 单据不存在 | |
| 73003 | 这张单据已经处理过了 | 别人先处理了；刷新列表 |
| 73004 | 你的角色不能审批这一步 | |
| 73005 | 同一个人不能审同一张单据的两步 | 配置为不能连审时 |
| 73006 | 已启用多步审核，请先在审批中心完成前面的步骤 | 只有原接口会回 |
| 73007 | 这一类暂不支持驳回 | 这张单据不能驳回：目前只有线下入款里网关渠道（支付宝、微信、易支付……）的待支付单，`message` 后面附了原因。按 `reject_supported` 出按钮就不会碰到 |
| 73008 | 请填写驳回原因 | |
| 73009 | 保存失败 | |
| 73010 | 审核步骤要在 1 到 3 步之间 | |
| 73011 | 所选角色不存在 | |
| 73012 | 步骤名称不能超过 32 个字 | |
| 73013 | 当前版本没有多步审核配置 | |
| 73014 | 这张单据正在处理中，请稍后刷新 | 同一张单据有人正在执行最后一步（退款 / 放款 / 确认到账 / 开票 / 驳回），等了 15 秒还没结束。刷新列表再看 |
| 73015 | 这张单据刚被别人审过，现在的步骤和你看到的不一样，请刷新后再审 | 通过 / 驳回带的 `step` / `total_steps` 和单据现在的真实步骤对不上。`data` 带现在的真实步骤（`current_step` `total_steps` `current_step_name` `final_step` `status`），什么都没做。用它刷新对话框让审批人重新确认（见 2.3） |
| 73016 | 只有超级管理员能修改审批流程 | 非超级管理员调 `PUT /approval-flows/:type`（商业版）。配置页按 `can_edit` 隐藏保存按钮就不会碰到 |
| 73050 | 对账记录不存在 | |
| 73051 | 发起对账失败 | |
| 73052 | 检查项不存在 | `check` 不是 1 到 5 |

另外，最后一步执行原逻辑失败时回原逻辑的错误码（退款 608xx、提现 6064x、确认收款 608xx、开票 661xx），文案可直接展示。
其中开票文件地址不合法是 **66118**「发票文件地址不正确：只支持 http 或 https 开头、带域名的完整地址，最长 512 个字符」。
客户端换付款凭证被拒是 **66603**（见 2.4「客户换付款凭证」）。

## 8. 源码位置

- 版本归属：`pkg/edition/finance.go`
- 路由：`internal/app/finance_module.go`；原接口的守卫挂在 `biz/router/payment/middleware.go`、`biz/router/fapiao/middleware.go`、
  `internal/app/common_routes.go`
- 审批中心：`biz/service/approval_service/`（`kinds.go` 四类各自执行哪段原逻辑，`engine.go` 步骤与原接口守卫，`query.go` 列表与详情）
- 对账：`biz/service/reconcile_service/`（`checks.go` 5 项检查，与 `docs/finance_reconcile.sql` 逐条对齐）
- 处理函数：`biz/handler/finance/finance.go`
- 表：`biz/model/entity/finance.entity.go`；回滚 `docs/finance_rollback.sql`
- 错误码：`pkg/code/finance.go`
