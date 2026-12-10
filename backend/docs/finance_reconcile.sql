-- 财务三表对账检查（只读扫描）
--
-- 口径定义见 docs/finance-ledger.md。本脚本对现存数据做只读扫描，逐项
-- 打印"违规行数"，用来在 CI / 人工核账时把三表不自洽的数据暴露出来。
-- 一条干净的「充值 → 支付 → 退款」链在 检查1 / 检查2 / 检查4 上应为 0。
--
-- 用法:
--   PGPASSWORD=backend psql -h localhost -p 55432 -U backend -d backend_template \
--     -f docs/finance_reconcile.sql
--   或: make reconcile
--
-- 说明: 这是"发现问题"的诊断，不是"修数据"。命中即代表存在一笔账实不符，
-- 需人工核对。已知会命中的存量原因见 docs/finance-ledger.md「已知不一致」。
--
-- 后台「对账」页用的是这里的原句（biz/service/reconcile_service/checks.go），
-- 改这里要同步改那边：checks_test.go 会逐条比对，对不上就变红。

\pset footer off
\echo '==== 财务三表对账扫描 ===='

-- 检查 1: 资产账户余额链自洽
-- 同一账户按 (created_at,id) 排序，本条 balance_before 必须等于上一条 balance_after，
-- 否则说明中间有一次改了 asset_accounts.balance 却没写 asset_transactions（链断裂）。
WITH ordered AS (
    SELECT account_id,
           balance_before::numeric AS bb,
           LAG(balance_after::numeric) OVER (
               PARTITION BY account_id ORDER BY created_at, id) AS prev_after
    FROM asset_transactions
)
SELECT '检查1 余额链断裂(本条balance_before≠上一条balance_after)' AS check_name,
       count(*) AS violations
FROM ordered
WHERE prev_after IS NOT NULL AND prev_after <> bb;

-- 检查 2: 账户当前余额 = 最后一条流水的 balance_after
-- 命中说明发生过"改余额不写流水"（例如提现只写 transaction_records、不写
-- asset_transactions，就会在这里暴露）。仅对有流水的账户校验。
WITH tail AS (
    SELECT DISTINCT ON (account_id) account_id, balance_after::numeric AS after
    FROM asset_transactions
    ORDER BY account_id, created_at DESC, id DESC
)
SELECT '检查2 账户余额≠最后一条流水balance_after' AS check_name,
       count(*) AS violations
FROM tail t
JOIN asset_accounts a ON a.id = t.account_id
WHERE t.after <> a.balance::numeric;

-- 检查 3: asset_transactions 单行方向自洽
-- credit 应使余额增加、debit 应使余额减少（balance_after 与 balance_before 的差
-- 方向要与 type 对齐）。命中通常是 amount 符号写反 / debit 写了负数金额。
-- 注意 amount 本身的正负在本仓不统一（见 finance-ledger.md），故这里只校验
-- balance_after-balance_before 的方向，不校验它是否等于 ±amount。
SELECT '检查3 asset_transactions方向与type不符' AS check_name,
       count(*) AS violations
FROM asset_transactions
WHERE (type = 'credit'   AND balance_after::numeric < balance_before::numeric)
   OR (type = 'debit'    AND balance_after::numeric > balance_before::numeric)
   OR (type = 'freeze'   AND balance_after::numeric <> balance_before::numeric)
   OR (type = 'unfreeze' AND balance_after::numeric <> balance_before::numeric);

-- 检查 4: 每笔成功收款都要有对应的 transaction_records 收款流水
-- payments.status=1(成功) 且 type='pay'/'recharge' 的单子，应在 transaction_records
-- 里有一条 payment/recharge 正数流水与之对应（payment_id 关联）。
-- 命中说明"钱收了但对账账上没有"。账单支付(PayInvoice)现在也落 payments +
-- transaction_records（产品决策 #9 方案 A），同样被这条覆盖。
SELECT '检查4 成功payments缺失transaction_records收款流水' AS check_name,
       count(*) AS violations
FROM payments p
WHERE p.status = 1
  AND p.type IN ('pay', 'recharge')
  AND NOT EXISTS (
      SELECT 1 FROM transaction_records tr
      WHERE tr.payment_id = p.id
        AND tr.type IN ('payment', 'recharge')
        AND tr.amount::numeric > 0
  );

-- 检查 5: transaction_records 符号与 type 规约一致
-- 平台现金视角: payment/recharge/deduct 恒为正(平台收钱);
-- refund/withdraw 恒为负(平台付钱); commission/adjust 可正可负(结算/冲回、加/扣),
-- 故不校验这两类的符号，只校验前五类。amount=0 也算异常(没有零额资金事件)。
SELECT '检查5 transaction_records符号违反平台现金视角' AS check_name,
       count(*) AS violations
FROM transaction_records
WHERE (type IN ('payment', 'recharge', 'deduct') AND amount::numeric <= 0)
   OR (type = 'refund' AND amount::numeric >= 0)
   -- withdraw 恒负，唯一例外：提现驳回写正数冲销申请时的负数（净额归零，
   -- 与 commission 冲回同模式），见 withdrawal_repo.AdminRejectWithdrawal
   OR (type = 'withdraw' AND amount::numeric >= 0
       AND NOT (amount::numeric > 0 AND description LIKE '提现驳回冲销%'));

\echo '==== 扫描结束: 各项 violations 均为 0 表示三表自洽 ===='
