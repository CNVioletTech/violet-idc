# 财务口径（Finance Ledger）—— 唯一权威文档

本文件是计费域资金记账的**唯一权威口径**。任何写 `transaction_records` /
`asset_transactions` / 改 `asset_accounts.balance` 的代码，都以本文为准；与
proto 注释、库列注释冲突时**以本文 + 代码常量为准**（下有交叉验证清单）。

代码侧的符号约定原文在 `biz/model/repo/transaction_record_write.go` 的 `TxRecord`
文档注释里，本文是它的上位说明 + 现状盘点 + 对账规则。

---

## 1. 两张流水表的分工

| 维度 | `transaction_records` | `asset_transactions` |
|---|---|---|
| 语义 | 租户级**资金事件账** | 账户级**余额变动明细** |
| 口径 | 对账 / 客服 / 管理端「交易流水」页 | 账户余额审计、逐笔追溯 |
| 主键关联 | `tenant_id`（+ 可选 payment_id / asset_account_id） | `account_id`（挂在某个 asset_account 上） |
| 有无余额快照 | 无 | 有：`balance_before` / `balance_after` |
| 金额符号 | **平台现金视角**（正=平台收钱，负=平台付钱） | **账户余额视角**（见 §3，方向由 type 表达） |
| 谁读它 | `payment_service` 交易流水列表、财务报表 | `asset_service` 资产流水列表、余额链对账 |

一句话：**`transaction_records` 记「平台和这个租户之间发生了什么资金事件」，
`asset_transactions` 记「某个资产账户的余额是怎么一步步变成现在这样的」。**

### 什么事件写哪张（要不要两张都写）

- **凡是改了 `asset_accounts.balance` 的**，必须写一条 `asset_transactions`
  （否则余额链断裂，对账检查1/检查2 会命中）。
- **凡是平台与租户之间真实发生了资金收付的**，必须写一条 `transaction_records`
  （否则管理端「交易流水」页 / 对账看不到这笔钱）。
- 很多事件**两张都要写**（充值、余额支付、退款回余额、佣金结算/冲回、调账）：
  余额动了 → 写 asset_transactions；平台现金视角有收付 → 写 transaction_records。
- 只写一张的例外：
  - **订单的网关/线下收款**（`alipay_notify.go` `handleGatewayPaid`）只写 `transaction_records`：
    钱直接付给订单，客户余额没动，不写 `asset_transactions`。
  - **充值的网关/线下收款**两张都写，而且在**同一个事务**里：`handleGatewayPaid` 先写
    `transaction_records(recharge)`，再调 `repo.RechargeInTx` 加余额并写 `asset_transactions(credit)`，
    一起提交；入账失败整体回滚、支付单保持待支付，网关重推或人工同步可以安全重放。

  历史上按量扣费只写 AT、提现只写 TR，账单支付两张都不写 —— 这三处已在
  「补三处资金流水缺口」一轮补齐，现在都是同一事务内两张都写（见 §5）。

---

## 2. 现状盘点表（事件 → 写了哪张表 → 金额符号）

全仓 grep 所有写入点后的现状。符号列：TR=transaction_records，AT=asset_transactions。
「AT 符号」写的是该行 `type` + `amount` 的实际取值。

| 事件 | 代码位置 | 写 TR？ | TR.type / 符号 | 写 AT？ | AT.type / amount |
|---|---|---|---|---|---|
| 租户充值入账 | `asset_aggregate_repo.go` `RechargeInTx()`（由下一行的收款事务调用；`Recharge()` 是它的独立事务包装，目前没有调用方） | 否（TR 由同一事务里的收款写） | — | 是 | `credit` / **正** |
| 网关·线下收款(订单) | `alipay_notify.go` `handleGatewayPaid` (~L186) | 是 | `payment` / **正** | 否 | — |
| 网关·线下收款(充值) | `alipay_notify.go` `handleGatewayPaid` (~L186/196) | 是 | `recharge` / **正** | 是（同一事务内 `RechargeInTx` 写） | `credit` / 正 |
| 余额支付订单 | `order_service/pay_order.go` (~L202/231) | 是 | `payment` / **正** | 是 | `debit` / **正**(扣减额) |
| 账单支付(PayInvoice) | `billing_aggregate_repo.go` (~L517) | 是 | `payment` / **正** | 是 | `debit` / **正**(扣减额) |
| 按量计费扣费 | `billing_engine/deduct.go` (~L103) | 是 | `deduct` / **正** | 是 | `debit` / **正**(扣减额) |
| 退款完成·出款 | `payment_repo.go` `AdminApproveRefund` (~L686) | 是 | `refund` / **负** | (回余额时↓) | — |
| 退款回入余额 | `payment_repo.go` (~L730) | (同上一条TR) | — | 是 | `credit` / **正** |
| 充值单退款·扣减余额 | `payment_repo.go` (~L638) | (同 refund TR) | — | 是 | `debit` / **负**(见 §3 注意) |
| 提现申请(冻结) | `asset_service/withdraw.go` (~L60/76) | 是 | `withdraw` / **负** | 是 | `debit` / **正**(扣减额) |
| 管理员调账 | `asset_aggregate_repo.go` `AdminAdjust...` (~L505/518) | 是 | `adjust` / **取反后**(加余额=负) | 是 | `adjust` / 有符号(加正扣负) |
| 佣金结算 | `referral_service/referral.go` (~L219/227) | 是 | `commission` / **负** | 是 | `commission` / **正**(入余额) |
| 佣金冲回 | `referral_service/referral.go` (~L292/300) | 是 | `commission` / **正** | 是 | `commission` / **负**(出余额) |
| 在线实名核验服务费 | `realname_service/fee.go` `chargeCertifyFee` | 是 | `deduct` / **正** | 是 | `debit` / **正**(扣减额) |
| 同上·发起失败退回 | `realname_service/fee.go` `refundCertifyFee` | 是 | `refund` / **负** | 是 | `credit` / **正**(回余额) |
| 订单部分履约失败·系统自动退款（如单个域名注册失败、企业邮箱开通 / 续费 / 加用户 / 升级失败，tag `[domain_item:id]` / `[mail_item:id]`） | `payment_service/auto_refund.go` `RefundOrderPartToBalance` → `repo.CreateRefund` + `repo.AdminApproveRefund` | 是（同「退款完成·出款」） | `refund` / **负** | 是（同「退款回入余额」：余额支付原路回原账户，网关支付入 cash） | `credit` / **正** |

标为不一致 / 需注意的（详见 §5）：

- ~~**充值(Recharge) 的 TR 与 AT 分属两个事务**~~ —— **已改**：`handleGatewayPaid` 在收款事务里写
  TR(type=`recharge`)，并在同一事务里调 `repo.RechargeInTx` 加余额、写 AT(credit)，一起提交或一起回滚，
  不会再只落一张。
- **账单支付**：已按产品决策 #9 方案 A 补齐 payments + TR（§6）。
- **提现**：AT 记 `debit` 而不是 `freeze` —— 这一步 `balance` 真的减少了
  （同时 `frozen_amount` 增加），记 `freeze` 会直接违反对账检查3 的
  「freeze 前后余额不变」。放款/驳回时对 `frozen_amount` 的后续处置目前没有
  代码路径（全系统没有 withdrawals 表），不写 AT。
- **充值单退款扣减**(payment_repo L638)：唯一一处 `debit` 用**负数** amount
  （其余 debit 都是正数扣减额）。方向仍自洽（见 §3），但 amount 符号与其它 debit 相反。
- **在线实名核验服务费**：`related_type` 是新增的 `realname`（`repo.TxRelatedRealName`），
  `related_id` 恒为 0(NULL) —— 收费必须发生在调渠道 initialize **之前**（那一步按次真花钱，
  余额不足要能拦住），此刻核验单还没建、没有 id 可引。追溯靠 `description` 里的
  `outer_order_no`，它在 `real_name_verifications` 上有唯一索引。
  扣费提交后 initialize 仍可能失败（平台没花钱），此时走 `refundCertifyFee` 按逐账户
  落点原路退回，**独立事务**：把外部 HTTP 调用包进扣费事务会让 `asset_accounts`
  的行锁一直持有到渠道返回，出账定时任务会被堵在锁队列上。

---

## 3. 金额符号规约

### 3.1 `transaction_records.amount` —— 平台现金视角（一律以此为准）

**正数 = 平台收到钱，负数 = 平台付出钱。** 与管理端「交易流水」页配色
（收款绿 / 付出红）和列注释「正数收入，负数支出」一致。

| type | 符号 | 含义 |
|---|---|---|
| `payment` | **+** | 租户支付订单，平台收款 |
| `recharge` | **+** | 租户充值，平台收款 |
| `deduct` | **+** | 系统按量扣费，平台确认收入 |
| `refund` | **−** | 退款打回租户，平台出款 |
| `withdraw` | **−**(提现) / **+**(驳回冲销) | 提现=平台出款；驳回时写正数冲销申请那条负数，净额归零（同 commission 冲回模式，描述固定以「提现驳回冲销」开头） |
| `commission` | **−**(结算) / **+**(冲回) | 结算给推广人=出款；退款冲回收回=收款 |
| `adjust` | **−**(给租户加余额) / **+**(扣租户余额) | 加余额=平台赠予额度；扣款=平台收回 |

⚠️ **不要按"租户余额增减"来定符号** —— 那会让 refund(+) 和 payment(−) 与现有
数据、前端配色全部对不上。`adjust` 尤其反直觉：给租户**加**余额记的是**负数**
（用 `repo.NegAmount(req.Amount)`），因为那是平台掏出的额度。

对账检查5 会校验前五类（payment/recharge/deduct 恒正，refund/withdraw 恒负）；
commission/adjust 因可正可负不做符号断言。唯一豁免：`withdraw` 的正数行仅当
描述以「提现驳回冲销」开头（驳回冲销），其余正数 withdraw 仍算违规。

### 3.2 `asset_transactions.amount` —— 账户余额视角，方向由 type 表达

- `credit` 入账：余额增加，`balance_after > balance_before`。
- `debit` 出账：余额减少，`balance_after < balance_before`。
- `freeze` / `unfreeze`：`balance` 不变（动的是 `frozen_amount`），
  `balance_after == balance_before`。

**amount 的正负在本表不统一**：大多数 `debit` 存的是**正数**扣减额
（`pay_order` / `deduct` / `billing`），只有充值单退款扣减(`payment_repo` L638)
和佣金冲回存**负数**。因此**判断方向要看 `balance_after - balance_before`，
不要依赖 amount 的符号**。对账检查3 正是只校验 before/after 的方向、不校验它是否
等于 ±amount，就是为了容忍这个历史不统一。

> 收敛建议（不在本轮改）：新写入方一律让 `debit` 用正数扣减额、方向靠 type，
> 逐步把 L638 那处负数 debit 拉齐。改前先补一次对账基线。

### 3.3 与 proto / 库列注释的交叉验证（发现的错误注释）

| 出处 | 写的是 | 实际（代码常量 / 库） | 结论 |
|---|---|---|---|
| `transaction_records.type` 库列注释 | `...withdrawal/transfer/exchange` | 代码写的是 `withdraw`（无 al）、`deduct`、`adjust`；无 transfer/exchange | **库列注释过时**，以 `TxRecordType*` 常量为准 |
| `transaction_records.related_type` 库列注释 | `order/invoice/refund/service_instance` | 代码写 `order/invoice/refund/asset_account/commission/manual/usage/renewal`；无 `service_instance` | **库列注释过时**，以 `TxRelated*` 常量为准 |
| `asset_transactions.type` 库列注释 | `credit/debit/freeze/unfreeze` | 代码另有 `adjust`(调账) 和 `commission`(佣金) | **库列注释不全**，以 `AssetTxType*` + referral 实际写入为准 |
| payment proto 的 transaction_type 注释 | 只列到 5(调整) | HTTP 层枚举到 7，含 6=withdraw / 7=commission | **proto 注释不全**，映射以 `payment_service/init.go` 的 `transactionTypeName` 为准 |

HTTP `transaction_type` 数值 ↔ 字符串映射的**唯一定义**在
`payment_service/init.go::transactionTypeName`（1 payment / 2 refund / 3 recharge /
4 deduct / 5 adjust / 6 withdraw / 7 commission）。新增类型必须同步改那里和
`TxRecordType*` 常量。

---

## 4. 操作人来源

**管理端所有写操作，operator_id 一律取 `utils.CurrentAdminID(c)`，
禁止 `c.Get("admin_id").(int64)` 直接断言。**

原因（见 `biz/utils/identity.go` 注释）：JWT 中间件往 `RequestContext` 里挂的是
`*middleware.AdminIdentity` **结构体指针**，不是裸 `int64`。直接
`c.Get("admin_id").(int64)` 的类型断言**必然失败**，结果 operator_id 恒为 0 或
兜底值，审计追溯整体失效。`utils.CurrentAdminID` 用行为接口
（`GetAdminID() int64`）识别身份对象，同时兼容 int64/int/float64（JWT claim 反
序列化后是 float64）等多种历史挂载形态，是唯一稳妥的取值口径。

- 取不到返回 0；`transaction_records` / `asset_transactions` 的 `operator_id`
  以 `NULLIF(...,0)` 落 NULL，表示"用户自助 / 系统任务"，不是管理员操作。
- 用户自助路径（提现、下单支付）不传 operator_id，留空即可。

---

## 5. 已知不一致（对账基线）

以下是当前 `make reconcile` 会命中的存量，均为**历史/种子数据或已知缺口**，
非本轮回归。检查3、检查5（本轮统一的符号口径）应恒为 0；若变红说明新写入方违反
了 §3 规约。

| 检查 | 当前命中 | 原因 | 处置 |
|---|---|---|---|
| 检查1 余额链断裂 | 1 | 种子账户 139 在两条流水之间余额从 405.95 跳到 1000.00，无对应 AT（改余额未写流水 / 种子直接写库） | 存量种子，登记为基线 |
| 检查2 余额≠尾行 balance_after | 1 | 同上账户 | 存量种子，登记为基线 |
| 检查3 AT 方向与 type 不符 | 0 | — | 绿；变红即新写入违规 |
| 检查4 成功 payments 无 TR 收款流水 | 7 | 均为 `InsertTxRecord` 接线**之前**创建的余额支付单，TR 里根本没有 payment 行 | 存量，登记为基线；新单（含账单支付）都会写 TR |
| 检查5 TR 符号违反平台视角 | 0 | — | 绿；变红即新写入违规 |

结构性缺口：

1. ~~**提现不写 asset_transactions**~~ —— **已补**。`withdraw.go` 在冻结余额的
   同一事务里写一条 `debit`（`related_type='withdraw'`），
   `balance_before/after` 取自 `UPDATE ... RETURNING`，与实际改动一致。
2. ~~**按量扣费不写 transaction_records**~~ —— **已补**。`deductFromAccounts`
   在扣款事务末尾写**一条**汇总 `deduct`（正数，`related_type` 为
   `usage`/`renewal`）。跨多个资产账户的扣费对平台是一次资金事件，
   逐账户明细仍由 AT 承载，`asset_account_id` 记第一个被扣的账户。
3. ~~**充值 TR 与 AT 跨两个事务**~~ —— **已补**。网关 / 线下收款的充值单在同一个收款事务里
   写 TR、加余额并写 AT（`alipay_notify.go` `handleGatewayPaid` → `repo.RechargeInTx`），
   入账失败整体回滚、支付单保持待支付。

---

## 6. 已决：账单支付（PayInvoice）可退 —— 方案 A

**决策**：产品决策 #9 选定**方案 A（账单可退）**，见 `docs/product-decisions.md`。
已实施。

`PayInvoice`（`billing_service/pay_invoice.go` → `billing_aggregate_repo.go`）
在**同一个事务**里写四样东西，与「余额支付订单」(`order_service/pay_order.go`
的 `payByBalance`) 完全对齐：

1. `asset_accounts.balance` 按 priority ASC 逐个扣减；
2. 每扣一个账户写一条 `asset_transactions(debit, 正数扣减额, related_type='invoice')`；
3. 一条 `payments(type='pay', payment_method='balance', payment_gateway='internal',
   related_type='invoice', related_id=invoice_id, status=1)`；
4. 一条 `transaction_records(type='payment', 正数, payment_id=上面那条)`。

因此账单支付现在：可退款（`CreateRefund` 按 `payment_id` 发起，
`AdminApproveRefund` 的 `refundToBalance` 认 `payment_method='balance'`，
退款原路回资产账户，见下）、在「支付记录」页可见
（`refund_mapper.fillPaymentRelatedOne` 把 `related_type='invoice'` 摊平成
`invoice_id`）、这笔收入进对账。

与 `pay_order.go` 的一处**有意差异**：`payByBalance` 插 `payments` 失败时只
`hlog.Warn` 不阻断（已扣款）；`PayInvoice` 这里**直接回滚整笔支付**。
payments 缺失 = 这张账单永远退不了款，属资金记账缺口，不能吞。

`payable <= 0`（账单已付清）时不写 payments/TR —— 没有零额资金事件。

**余额付的退回哪个账户**（`repo/refund_split.go`）：按这张支付单自己的扣款流水（说明里带支付单号的 `debit`）原路退，
赠送的退赠送、现金的退现金。同一张订单里冻结过又退回的（组合支付没付成）、别的支付单扣的都不算进占比。
流水没带支付单号的（账单付款）按原单据的净扣款算。流水没有或合计对不上的老数据：客户只有现金账户就退现金；
有赠送账户的整笔先退到赠送（不能提现），在退款单 `extra.balance_unsure` 标出来，提醒管理员核对后调账。

---

## 7. 对账检查（一致性校验）

脚本：`docs/finance_reconcile.sql`；入口：`make reconcile`（默认连本地开发库，
可用 `PGHOST/PGPORT/PGUSER/PGDATABASE/PGPASSWORD` 覆盖）。只读扫描，逐项打印
违规行数：

- **检查1** 余额链断裂：同账户按时间排序，本条 `balance_before` 必须接上一条
  `balance_after`。命中=改余额没写 AT。
- **检查2** 账户余额 = 最后一条 AT 的 `balance_after`。命中=余额被绕过 AT 改动
  （如提现）。
- **检查3** AT 单行方向与 `type` 一致（credit 增、debit 减、freeze/unfreeze 不变）。
- **检查4** 每笔成功 `payments(type=pay/recharge)` 都有对应 `transaction_records`
  收款流水（按 payment_id 关联）。
- **检查5** `transaction_records` 符号符合平台现金视角（§3.1）。

覆盖「充值 → 支付 → 退款」链：充值(检查2/3/4)、余额支付(检查1/3/4)、退款回余额
(检查1/3) 都被这几项贯穿校验。检查3、检查5 恒 0 表示本轮统一的符号口径成立；
检查1/2/4 的当前命中见 §5 基线。

后台「对账」页（`POST /api/v1/admin/reconcile/runs`，见 `docs/finance-frontend-api.md` §5）跑的是同样这 5 项：
违规行数用的就是本脚本里的原句（`biz/service/reconcile_service/checks.go`），`checks_test.go` 逐条比对，
**改脚本要同步改 checks.go**，否则测试变红。页面另外把违规行存成差异明细（每项最多 500 行），同样只读。

## 8. 上线前去重检查 SQL（唯一索引必须真的建上）

计费域有两处**幂等完全依赖唯一索引**的写入。索引在就是幂等，索引不在就是重复
记账，而代码侧看不出区别——`ON CONFLICT ... DO NOTHING` 在没有匹配唯一索引时
不是"退化成普通插入"，而是直接报 **42P10**（`invalid_column_reference`）。

| 依赖 | 索引 | 没有它会怎样 |
|---|---|---|
| 记佣幂等 | `referral_commissions` 上 `UNIQUE (order_id)`（本库为 `idx_ref_comm_order`） | `AccrueCommission` 每次都 42P10。已在 `referral.go` 降级为普通 INSERT + `referral_index_missing` 告警——**佣金不会漏记，但会重复**，而 `ReverseByOrder` 只冲回一条，差额永久留存 |
| 开票单幂等 | `fapiao_requests` 上 `UNIQUE (invoice_id) WHERE status IN (1,2)`（本库为 `uk_fapiao_requests_invoice_active`） | 同一张账单可以反复提交开票申请，财务按每一条各开一次票 |

**唯一索引可能建不上**：`CREATE UNIQUE INDEX` 遇到已有重复数据会直接失败，
迁移若被人工跳过，表就停在"没有索引"的状态，而服务照常起得来。所以上线前
必须先跑下面的去重检查，**有输出就先清数据、再建索引**。

```sql
-- 1) 索引到底在不在（两行都要有输出，缺哪行就是哪处幂等失效）
SELECT indexname, indexdef FROM pg_indexes
WHERE (tablename = 'referral_commissions' AND indexdef ILIKE '%UNIQUE%' AND indexdef ILIKE '%(order_id)%')
   OR (tablename = 'fapiao_requests'      AND indexdef ILIKE '%UNIQUE%' AND indexdef ILIKE '%invoice_id%');

-- 2) referral_commissions：同一订单多条佣金（建唯一索引前必须清空这个结果集）
SELECT order_id, COUNT(*) AS rows, SUM(amount) AS total_commission,
       array_agg(id ORDER BY id) AS ids
FROM referral_commissions
WHERE order_id IS NOT NULL
GROUP BY order_id HAVING COUNT(*) > 1
ORDER BY COUNT(*) DESC;

-- 3) fapiao_requests：同一账单有多条"活动"开票单（status 1待审/2已开）
SELECT invoice_id, COUNT(*) AS rows, array_agg(id ORDER BY id) AS ids,
       array_agg(status ORDER BY id) AS statuses
FROM fapiao_requests
WHERE invoice_id IS NOT NULL AND status IN (1, 2)
GROUP BY invoice_id HAVING COUNT(*) > 1
ORDER BY COUNT(*) DESC;
```

去重处置口径（**保留最早的一条，多出来的作废，绝不物理删除**——资金域的重复
记录是事故证据，删掉就查不清了）：

```sql
-- 佣金：多出来的置为已作废(status=3)，并在 remark 里写清它是谁的重复
UPDATE referral_commissions c SET status = 3,
       remark = '重复记佣，保留 id=' || k.keep_id || '（上线前去重）'
FROM (SELECT order_id, MIN(id) AS keep_id FROM referral_commissions
      WHERE order_id IS NOT NULL GROUP BY order_id HAVING COUNT(*) > 1) k
WHERE c.order_id = k.order_id AND c.id <> k.keep_id AND c.status <> 3;

-- 开票单：多出来的置为已驳回(status=3)
UPDATE fapiao_requests f SET status = 3,
       reject_reason = '重复申请，保留 id=' || k.keep_id || '（上线前去重）'
FROM (SELECT invoice_id, MIN(id) AS keep_id FROM fapiao_requests
      WHERE invoice_id IS NOT NULL AND status IN (1,2)
      GROUP BY invoice_id HAVING COUNT(*) > 1) k
WHERE f.invoice_id = k.invoice_id AND f.id <> k.keep_id AND f.status IN (1,2);
```

清完再建索引（`CONCURRENTLY` 避免锁表，注意它不能在事务里跑）：

```sql
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS idx_ref_comm_order
  ON referral_commissions (order_id);
CREATE UNIQUE INDEX CONCURRENTLY IF NOT EXISTS uk_fapiao_requests_invoice_active
  ON fapiao_requests (invoice_id) WHERE status IN (1, 2);
```

已作废的佣金行（status=3）**不参与**唯一索引 —— 上面的索引是全表唯一的，
所以作废行仍会占用 order_id。若去重后仍建不上，说明同一 order_id 下还留着
一条以上非作废行，回到检查 2 继续查。

---

## 账户类型与可提现性

`asset_accounts.type` 决定这笔钱能不能变成真金白银：

| type | priority | 扣费顺序 | 可提现 |
|---|---|---|---|
| `gift` 赠送余额 | 0 | 最先扣 | **否** |
| `cash` 现金账户 | 1 | 其次 | 是 |
| `credit` 信用额度 | 大 | 最后 | 否（平台授信，不是用户的钱）|

赠送余额优先消耗是为了「防止过期浪费、保护用户现金」（architecture §6.8）。

**提现只允许 `cash`，用白名单不用黑名单。** 以后新增账户类型（积分、代金券、
带宽配额…）默认不可提现才是安全的；漏加一行黑名单就是资损。

历史缺口：`withdraw.go` 原先只按 id 查账户、只校验归属与余额，**从不看 type**，
租户传自己赠送账户的 id 就能把营销赠款提现成现金 —— 扣费侧分得清清楚楚，
提现侧完全没分。已修（60639）。
