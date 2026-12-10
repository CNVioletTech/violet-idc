package reconcile_service

// 5 项对账检查。**口径的唯一来源是 docs/finance_reconcile.sql**（make reconcile 跑的那份）：
// 每项的 CountSQL 与脚本里那条 SELECT 逐字相同（空白与注释除外），checks_test.go 会读脚本逐条比对，
// 脚本改了这里没跟上测试就会变红。DetailSQL 用同一个 WHERE 条件把违规行取出来当差异明细，
// 一次对账里两条在同一个快照（REPEATABLE READ 只读事务）里跑，明细行数与违规行数对得上。
//
// 只读：这里只有 SELECT。不修数据、不自动冲正——命中了说明有一笔账实不符，要人工核对。
// 已知存量命中的原因见 docs/finance-ledger.md §5「已知不一致（对账基线）」。

// Check 一项检查。
//
// 给财务人员看的是 Title / Description（白话：发生了什么、可能的原因）；表名、字段这些技术细节
// 都放在 Technical 里，前端可以折叠显示。Name 是脚本输出的 check_name，与 make reconcile 对照用。
type Check struct {
	No          int       `json:"no"`
	Key         string    `json:"key"`
	Title       string    `json:"title"`       // 白话标题
	Name        string    `json:"name"`        // 与脚本输出的 check_name 一致（技术名称）
	Description string    `json:"description"` // 白话说明：发生了什么、可能的原因
	RefType     string    `json:"ref_type"`    // 差异明细指向的表
	Technical   Technical `json:"technical"`
	CountSQL    string    `json:"-"`
	DetailSQL   string    `json:"-"` // 参数 $1 = 最多取几行
}

// Technical 一项检查的技术细节（排查用）。
type Technical struct {
	CheckName string   `json:"check_name"` // 脚本里的检查名（与 make reconcile 输出一致）
	Tables    []string `json:"tables"`     // 涉及的表
	Rule      string   `json:"rule"`       // 判定规则（用表名、字段写的口径）
	Baseline  string   `json:"baseline"`   // 历史存量怎么看（见 docs/finance-ledger.md §5）
}

func sqlTs(col string) string { return "COALESCE(to_char(" + col + ", 'YYYY-MM-DD HH24:MI:SS'), '')" }

// Checks 全部检查，顺序与脚本一致。
var Checks = []Check{
	{
		No: 1, Key: "chain_break", RefType: "asset_transactions",
		Title:       "余额变动记录前后接不上",
		Name:        "检查1 余额链断裂(本条balance_before≠上一条balance_after)",
		Description: "同一个客户资产账户的余额变动记录按时间排下来，有一条的「变动前余额」和上一条的「变动后余额」对不上——中间有一次余额被改了，却没有留下变动记录。常见原因：有人直接改了数据库里的余额、早期导入或演示数据、某段程序改余额时漏记了一笔。",
		Technical: Technical{Tables: []string{"asset_transactions"},
			Rule:     "同一 account_id 按 (created_at, id) 排序，本条 balance_before ≠ 上一条 balance_after",
			Baseline: "可能有历史存量（种子或导入数据），先和上次的结果比，新增的才需要排查"},
		CountSQL: `WITH ordered AS (
    SELECT account_id,
           balance_before::numeric AS bb,
           LAG(balance_after::numeric) OVER (
               PARTITION BY account_id ORDER BY created_at, id) AS prev_after
    FROM asset_transactions
)
SELECT '检查1 余额链断裂(本条balance_before≠上一条balance_after)' AS check_name,
       count(*) AS violations
FROM ordered
WHERE prev_after IS NOT NULL AND prev_after <> bb`,
		DetailSQL: `WITH ordered AS (
    SELECT id, account_id, type, created_at,
           balance_before::numeric AS bb,
           LAG(balance_after::numeric) OVER (
               PARTITION BY account_id ORDER BY created_at, id) AS prev_after,
           LAG(id) OVER (
               PARTITION BY account_id ORDER BY created_at, id) AS prev_id
    FROM asset_transactions
)
SELECT id, jsonb_build_object(
         'account_id', account_id, 'transaction_id', id, 'type', type,
         'prev_transaction_id', prev_id, 'prev_balance_after', prev_after::text,
         'balance_before', bb::text, 'gap', (bb - prev_after)::text,
         'created_at', ` + sqlTs("created_at") + `)::text
FROM ordered
WHERE prev_after IS NOT NULL AND prev_after <> bb
ORDER BY account_id, created_at, id
LIMIT $1`,
	},
	{
		No: 2, Key: "balance_tail", RefType: "asset_accounts",
		Title:       "账户余额和最后一条变动记录对不上",
		Name:        "检查2 账户余额≠最后一条流水balance_after",
		Description: "客户资产账户现在的余额，和这个账户最后一条余额变动记录里的「变动后余额」不一样——余额被绕过变动记录改过。常见原因与上一项相同：手工改库、导入数据、改余额时漏记。只检查有过变动记录的账户。",
		Technical: Technical{Tables: []string{"asset_accounts", "asset_transactions"},
			Rule:     "asset_accounts.balance ≠ 该账户按 (created_at, id) 最后一条 asset_transactions.balance_after",
			Baseline: "可能有历史存量，通常与上一项同时出现"},
		CountSQL: `WITH tail AS (
    SELECT DISTINCT ON (account_id) account_id, balance_after::numeric AS after
    FROM asset_transactions
    ORDER BY account_id, created_at DESC, id DESC
)
SELECT '检查2 账户余额≠最后一条流水balance_after' AS check_name,
       count(*) AS violations
FROM tail t
JOIN asset_accounts a ON a.id = t.account_id
WHERE t.after <> a.balance::numeric`,
		DetailSQL: `WITH tail AS (
    SELECT DISTINCT ON (account_id) account_id, id, created_at, balance_after::numeric AS after
    FROM asset_transactions
    ORDER BY account_id, created_at DESC, id DESC
)
SELECT a.id, jsonb_build_object(
         'account_id', a.id, 'tenant_id', a.tenant_id, 'account_type', a.type, 'account_name', COALESCE(a.name, ''),
         'balance', a.balance::numeric::text, 'last_balance_after', t.after::text,
         'diff', (a.balance::numeric - t.after)::text,
         'last_transaction_id', t.id, 'last_transaction_at', ` + sqlTs("t.created_at") + `)::text
FROM tail t
JOIN asset_accounts a ON a.id = t.account_id
WHERE t.after <> a.balance::numeric
ORDER BY a.id
LIMIT $1`,
	},
	{
		No: 3, Key: "at_direction", RefType: "asset_transactions",
		Title:       "余额变动方向和类型不符",
		Name:        "检查3 asset_transactions方向与type不符",
		Description: "有余额变动记录写的是「入账」余额却变少了，写的是「出账」余额却变多了，或者冻结 / 解冻时余额本身变了。正常应该始终为 0；出现了说明有功能把账记反了，需要尽快排查。",
		Technical: Technical{Tables: []string{"asset_transactions"},
			Rule:     "type='credit' 且 balance_after < balance_before；type='debit' 且 balance_after > balance_before；type 为 freeze / unfreeze 且 balance_after ≠ balance_before",
			Baseline: "应恒为 0"},
		CountSQL: `SELECT '检查3 asset_transactions方向与type不符' AS check_name,
       count(*) AS violations
FROM asset_transactions
WHERE (type = 'credit'   AND balance_after::numeric < balance_before::numeric)
   OR (type = 'debit'    AND balance_after::numeric > balance_before::numeric)
   OR (type = 'freeze'   AND balance_after::numeric <> balance_before::numeric)
   OR (type = 'unfreeze' AND balance_after::numeric <> balance_before::numeric)`,
		DetailSQL: `SELECT id, jsonb_build_object(
         'transaction_id', id, 'account_id', account_id, 'type', type, 'amount', amount::numeric::text,
         'balance_before', balance_before::numeric::text, 'balance_after', balance_after::numeric::text,
         'related_type', COALESCE(related_type, ''), 'related_id', COALESCE(related_id, 0),
         'description', COALESCE(description, ''), 'created_at', ` + sqlTs("created_at") + `)::text
FROM asset_transactions
WHERE (type = 'credit'   AND balance_after::numeric < balance_before::numeric)
   OR (type = 'debit'    AND balance_after::numeric > balance_before::numeric)
   OR (type = 'freeze'   AND balance_after::numeric <> balance_before::numeric)
   OR (type = 'unfreeze' AND balance_after::numeric <> balance_before::numeric)
ORDER BY id
LIMIT $1`,
	},
	{
		No: 4, Key: "payment_missing_tr", RefType: "payments",
		Title:       "收到的钱没有记进交易流水",
		Name:        "检查4 成功payments缺失transaction_records收款流水",
		Description: "有支付成功的付款单或充值单，在交易流水里找不到对应的收款记录，按交易流水对账会漏掉这笔收入。常见原因：早期版本的余额支付没有写交易流水（历史存量），或者某个收款渠道的回调漏记了流水。",
		Technical: Technical{Tables: []string{"payments", "transaction_records"},
			Rule:     "payments.status=1 且 type in ('pay','recharge')，但不存在 payment_id 相同、type in ('payment','recharge')、amount > 0 的 transaction_records",
			Baseline: "可能有历史存量（交易流水上线之前的余额支付单），新增的才需要排查"},
		CountSQL: `SELECT '检查4 成功payments缺失transaction_records收款流水' AS check_name,
       count(*) AS violations
FROM payments p
WHERE p.status = 1
  AND p.type IN ('pay', 'recharge')
  AND NOT EXISTS (
      SELECT 1 FROM transaction_records tr
      WHERE tr.payment_id = p.id
        AND tr.type IN ('payment', 'recharge')
        AND tr.amount::numeric > 0
  )`,
		DetailSQL: `SELECT p.id, jsonb_build_object(
         'payment_id', p.id, 'payment_no', p.payment_no, 'tenant_id', p.tenant_id, 'type', p.type,
         'amount', p.amount::numeric::text, 'payment_method', COALESCE(p.payment_method, ''),
         'related_type', COALESCE(p.related_type, ''), 'related_id', COALESCE(p.related_id, 0),
         'paid_at', ` + sqlTs("p.paid_at") + `, 'created_at', ` + sqlTs("p.created_at") + `)::text
FROM payments p
WHERE p.status = 1
  AND p.type IN ('pay', 'recharge')
  AND NOT EXISTS (
      SELECT 1 FROM transaction_records tr
      WHERE tr.payment_id = p.id
        AND tr.type IN ('payment', 'recharge')
        AND tr.amount::numeric > 0
  )
ORDER BY p.id
LIMIT $1`,
	},
	{
		No: 5, Key: "tr_sign", RefType: "transaction_records",
		Title:       "交易流水的正负号记反了",
		Name:        "检查5 transaction_records符号违反平台现金视角",
		Description: "交易流水统一按「平台收钱记正数、平台付钱记负数」记账。这里列出的是收款、充值、扣费却记成负数或 0，退款、提现却记成正数的记录（提现被驳回时那条冲销记录除外）。正常应该始终为 0；出现了说明有功能把账记反了。",
		Technical: Technical{Tables: []string{"transaction_records"},
			Rule:     "type in ('payment','recharge','deduct') 且 amount ≤ 0；type='refund' 且 amount ≥ 0；type='withdraw' 且 amount ≥ 0，但描述以「提现驳回冲销」开头的正数冲销除外",
			Baseline: "应恒为 0"},
		CountSQL: `SELECT '检查5 transaction_records符号违反平台现金视角' AS check_name,
       count(*) AS violations
FROM transaction_records
WHERE (type IN ('payment', 'recharge', 'deduct') AND amount::numeric <= 0)
   OR (type = 'refund' AND amount::numeric >= 0)
   OR (type = 'withdraw' AND amount::numeric >= 0
       AND NOT (amount::numeric > 0 AND description LIKE '提现驳回冲销%'))`,
		DetailSQL: `SELECT id, jsonb_build_object(
         'record_id', id, 'tenant_id', tenant_id, 'type', type, 'amount', amount::numeric::text,
         'payment_id', COALESCE(payment_id, 0), 'related_type', COALESCE(related_type, ''),
         'related_id', COALESCE(related_id, 0), 'description', COALESCE(description, ''),
         'created_at', ` + sqlTs("created_at") + `)::text
FROM transaction_records
WHERE (type IN ('payment', 'recharge', 'deduct') AND amount::numeric <= 0)
   OR (type = 'refund' AND amount::numeric >= 0)
   OR (type = 'withdraw' AND amount::numeric >= 0
       AND NOT (amount::numeric > 0 AND description LIKE '提现驳回冲销%'))
ORDER BY id
LIMIT $1`,
	},
}

func init() {
	for i := range Checks {
		Checks[i].Technical.CheckName = Checks[i].Name
	}
}

// CheckByNo 按编号取检查项；没有回 nil。
func CheckByNo(no int) *Check {
	for i := range Checks {
		if Checks[i].No == no {
			return &Checks[i]
		}
	}
	return nil
}
