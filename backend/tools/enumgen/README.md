# enumgen — 前后端枚举单一来源

把前端手写的 21 个 `Record<number, ...>` 字典，收敛为**从后端权威来源生成**一份
`eleadmin/src/api/smart/enums.generated.ts`，杜绝“不同的人各自抄一遍 proto 注释”
导致的方向反转（本轮已发生三次：tenant_type 个人↔企业、real_name_status 审核中↔已实名、
billing_cycle 回存改错周期）。

## 权威优先级（冲突时从高到低）

1. **biz/service 层 Go const 与 mapper 函数** —— 接口实际的 int 取值与判定行为。
   例：`tenant_service/submit_real_name.go` 的 `realNameStatusVerified=1 / realNameStatusReview=2`；
   `service_instance_service/mapper.go` 的 `billingTypeStrToInt / billingCycleStrToInt`；
   `coupon_service` 的 `couponTypeName / couponTypeToInt`。
2. **库列注释 + 实测数据** —— 存储层地面真相，用于代码没有显式 const 的档位
   （例：`tenants.status` 的 3欠费/4注销）。
3. **`idl/entity/*.proto` 的 `orm.comment`** —— 参考，个别正确个别错。
4. **`idl/hertz/*.proto`（API proto）注释及其 `*.pb.go` 生成物** —— **最低**，已证实多处错。

> 结论：权威值直接内联在 `main.go` 的 `registry` 里，每条标注真实来源；**不**从 proto
> 注释自动解析（proto 会错，且“存储层字符串”与“API 层数值”表示不同）。

## 已知的 proto 注释错误（本工具用覆盖表修正，并在产物里标注）

- `idl/hertz/tenant/tenant.proto` real_name_status 写成 “0未认证 **1审核中 2已认证** 3认证失败”，
  **1/2 写反**；生成物 `biz/model/hertz/tenant/tenant.pb.go` 同错。
  正确：1=已实名 2=审核中（依据 `submit_real_name.go` 常量，且 `idl/entity/tenant.proto` 正确）。
  生成的 `REAL_NAME_STATUS` 文案 2.6.0.0 起统一叫「未实名 / 已实名 / 审核中 / 认证失败」（proto 注释还是「未认证 / 已认证」，不影响生成）。
- `idl/hertz/tenant/tenant.proto` status 写成 “1正常 2冻结 **3注销**”，**漏一档且 3 标错**；
  库列与 `idl/entity/tenant.proto` 为 “1正常 2冻结 **3欠费 4注销**”。
- 任务描述曾称 `idl/entity/tenant.proto` 的 real_name 也反了 —— 经核对**当前该文件是对的**，
  以事实为准，未纳入覆盖表。

## 跑法 / 何时跑

```bash
# 在后端仓库根目录
go run ./tools/enumgen          # 生成/更新 eleadmin/src/api/smart/enums.generated.ts
go run ./tools/enumgen -check   # 只校验 proto 是否出现“新漂移”，不写文件；有新漂移退出码 1
```

**什么时候跑**：改了任何后端枚举（新增档位、改语义、动 proto/mapper/const）之后。
建议接入 CI，与既有 `tools/listfiltercheck` 并列。

## 护栏：漂移校验（这才是核心价值）

`registry` 里每个枚举登记了对应 API proto 的注释原文与“proto 声称的 value→label”。
运行时做两级校验：

- proto 注释原文**找不到了**（有人改了 proto）→ 打印 `[漂移]`，退出码 1，逼人来确认方向。
- proto 声称的 value→label 与权威 registry **不一致**：
  - 已登记为已知错误（`ProtoKnownWrong=true`）→ 打印 `[已知错误·已覆盖]`，正常退出。
  - **未登记的新不一致** → `[漂移]` + 退出码 1。

即：下一次有人再把某个枚举写反、或 proto 与代码开始各说各话时，这个工具会在生成/CI
阶段把它顶出来，而不是等到页面上显示反了才发现。

## 本轮已迁移（5 个，都是出过方向反转的）

| 生成常量 | 前端引用处 | 权威来源 |
|---|---|---|
| `TENANT_TYPE` | `finance.ts` 再导出 | 库 `tenants.type` + `tenant_service/mapper.go` |
| `REAL_NAME_STATUS` | `finance.ts` 再导出 | `submit_real_name.go` const（proto 已知反） |
| `BILLING_TYPE` | `finance.ts` 再导出 | `service_instance_service/mapper.go billingTypeStrToInt` |
| `BILLING_CYCLE`（前端名 `CYCLE_TEXT`） | `finance.ts` 再导出 | `service_instance_service/mapper.go billingCycleStrToInt` |
| `COUPON_TYPE` + `COUPON_TYPE_CODE(_INV)` | `admin-catalog.ts` 的 `COUPON_TYPE/CT_STR/CT_INT` | `coupon_service couponTypeName` |

### 库真实值 → 生成常量 → 页面显示（迁移正确性核对）

- 租户 158/311 `type=1` → `TENANT_TYPE[1]='个人'` → 页面“个人”（不再反成企业）。
- 全部租户 `real_name_status=0` → `REAL_NAME_STATUS[0]='未实名'`；`=1`→'已实名'、`=2`→'审核中'
  （不再把审核中显示成已实名；2.6.0.0 前的叫法是「未认证 / 已认证」）。
- 服务实例 `billing_type='prepaid'` →(mapper)→ API `1` → `BILLING_TYPE[1]='包周期'`。
- 券模板 7 `type='discount_amount'` →(mapper)→ API `1`；catalog `CT_STR[1]='discount_amount'`
  → `COUPON_TYPE['discount_amount']='满减'`。券 8 `discount_rate` → '折扣'。

## 待迁移（其余手写字典，风险与注意点）

下列仍在各 `*.ts` 手写，按需分批迁移。迁移前务必核对**是否存在多套表示**：

- `finance.ts`：`TENANT_STATUS`（注意前端有 `0待审核`，后端不存在此档，需先对齐）、
  `INVOICE_STATUS`、`PAYMENT_STATUS`、`REFUND_STATUS`、`ORDER_STATUS`、`SI_STATUS`、
  `COMM_STATUS`、`CYCLE_CODE_TEXT`（字符串码版）。
- `admin-catalog.ts`：`PRODUCT_STATUS`、`COMMON_STATUS`、`BT_INT`/`BC_INT`
  （**注意 cycle 存在两套字符串词表**：SI mapper 用 `half_yearly/yearly`，
  pricing_plans 库用 `semi_annually/annually`；不能盲目统一）。
- `admin-system.ts`：`ACCOUNT_STATUS`。
- `admin-resource.ts`：`DOMAIN_STATUS`、`POOL_STATUS`。
- `ticket.ts`：`TICKET_STATUS`、`TICKET_PRIORITY`。
- `fapiao.ts`：`FAPIAO_TYPE`、`FAPIAO_STATUS`。

## 已知的跨表语义冲突（迁移时必须警惕）

- **billing_type 三套语义**：`pricing_plans`/`service_instances` 库存 varchar
  (`prepaid/postpaid/one_time`)；`product_addons` 库存 smallint(`1随周期 3一次性`)；
  API 对外统一成 int(`1包周期 2按量 3一次性`)。生成常量给的是 **API 层**表示。
- **coupon type 两套表示**：库 `coupons/coupon_templates.type` 存字符串
  (`discount_amount` 等)，API 返回 int(`1..4`)。
- **billing_cycle 两套字符串词表 + 数字版**：见上。
