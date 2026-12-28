package realname_service

// 在线实名核验的**向租户收费**逻辑。
//
// 背景：支付宝身份认证 initialize 每调一次平台就真金白银付一次（1 元/次）。
// 平台给每个租户留若干次免费额度，超出后按插件配置的金额从租户余额扣回成本。
//
// 三条硬约束（顺序不能改）：
//  1. 判断 + 扣费一律发生在调 rp.Initialize **之前**。余额不足直接拒绝，
//     绝不能"先调用再发现扣不到钱"——那 1 元是平台白花的。
//  2. 复用窗口内复用旧核验单的路径**不收费**：那条路没调 initialize，平台没有成本。
//  3. 扣余额与写两张流水表在**同一个事务**里，口径严格按 docs/finance-ledger.md：
//     - 租户余额减少 → asset_transactions(type=debit, 正数扣减额, 有余额快照)
//     - 平台收到钱   → transaction_records(type=deduct, **正数**，平台现金视角)
//
// 扣费提交后 initialize 仍可能失败（配置错、网关超时）。那种情况下平台没花钱，
// 却已经收了租户的钱，必须补偿退回（refundCertifyFee）——见 certify.go 的调用点。
// 补偿走独立事务而不是"把 initialize 包进扣费事务"：后者会让 asset_accounts 的
// 行锁一直持有到外部 HTTP 调用返回，出账定时任务会被堵在锁队列上。

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// 插件 ConfigSchema 里的计费配置项。这两个 key 与 plugins/realname/alipay.go
// 的 ConfigField.Key 必须一致；默认值也要与那里的 Default 一致
// （Manager.Config 返回的是库里的原始值，**不会**替调用方套用 schema 默认值，
// 所以本文件必须自己兜底：本次改动之前保存过配置的插件根本没有这两个 key）。
const (
	cfgKeyFreeTimes = "free_times"
	cfgKeyFeeAmount = "fee_amount"

	// DefaultFreeTimes 未配置时的免费次数。
	// 取 1 而不是 0：给每个租户一次善意的首次认证；也不取更大值——
	// 30 分钟复用窗口已经吸收了"用户刷新页面/扫码没扫上"这类重试，
	// 真正落到第 2 次 initialize 的基本是首次核验没通过后的重来，平台已经付过两次钱了。
	DefaultFreeTimes = 1
	// DefaultFeeAmount 未配置时每次收费金额（元），即支付宝的按次成本价。
	DefaultFeeAmount = "1.00"
)

// ErrInsufficientBalance 余额不足以支付本次核验服务费。
// 返回这个错误时**没有**调用渠道 initialize，平台不产生成本。
var ErrInsufficientBalance = errors.New("realname: 余额不足，无法支付实名核验服务费")

// feeSplit 一次扣费在某个资产账户上的落点，用于失败补偿时原路退回。
type feeSplit struct {
	accountID int64
	amount    decimal.Decimal
}

// feePolicy 从插件配置解析计费策略。非法/缺失一律回落到默认值，
// 绝不因为运营填了个乱码就把收费静默关掉（那是资损）或把用户全部挡住。
func feePolicy(provider string) (freeTimes int, fee decimal.Decimal) {
	cfg := map[string]string{}
	if globals.PluginManager != nil {
		cfg = globals.PluginManager.Config(provider)
	}

	freeTimes = DefaultFreeTimes
	if raw := strings.TrimSpace(cfg[cfgKeyFreeTimes]); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 0 {
			freeTimes = n
		} else {
			hlog.Warnf("realname: 插件 %s 的 %s=%q 不是合法的非负整数，按默认值 %d 计",
				provider, cfgKeyFreeTimes, raw, DefaultFreeTimes)
		}
	}

	fee = money.Parse(DefaultFeeAmount)
	if raw := strings.TrimSpace(cfg[cfgKeyFeeAmount]); raw != "" {
		if d, err := money.ParseStrict(raw); err == nil && !d.IsNegative() {
			fee = d
		} else {
			hlog.Warnf("realname: 插件 %s 的 %s=%q 不是合法的非负金额，按默认值 %s 计",
				provider, cfgKeyFeeAmount, raw, DefaultFeeAmount)
		}
	}
	return freeTimes, fee
}

// pluginVerifyCount 该租户已发起过的**渠道**核验次数（source=插件，不区分 provider、不看结果）。
// 人工审批流水(source=2)不计——那条路不花钱。
func pluginVerifyCount(ctx context.Context, q querier, tenantID int64) (int, error) {
	var n int
	err := q.QueryRow(ctx,
		`SELECT COUNT(*) FROM real_name_verifications WHERE tenant_id = $1 AND source = $2`,
		tenantID, entity.RealNameVerifySourcePlugin).Scan(&n)
	return n, err
}

// nextCertifyFee 本次发起核验要收多少钱（decimal，0 表示免费）。
// used >= freeTimes 才收费；freeTimes=1 意味着"第 1 次免费、第 2 次起收费"。
func nextCertifyFee(ctx context.Context, q querier, tenantID int64, provider string) (decimal.Decimal, error) {
	freeTimes, fee := feePolicy(provider)
	if !fee.IsPositive() {
		return decimal.Zero, nil
	}
	used, err := pluginVerifyCount(ctx, q, tenantID)
	if err != nil {
		return decimal.Zero, err
	}
	if used < freeTimes {
		return decimal.Zero, nil
	}
	return fee, nil
}

// chargeCertifyFee 在一个事务里扣租户余额并写两张流水表，返回逐账户扣款落点。
//
// 扣费优先级 priority ASC，与 billing_engine/deduct.go、PayInvoice 一致
// （gift_balance > cash_balance > credit）。总余额不足时**不做部分扣款**，
// 直接返回 ErrInsufficientBalance。
//
// 这里没有复用 billing_engine.deductFromAccounts：那个函数不导出，而 billing_engine
// 会把整个出账定时任务组（notify/insight/membership/referral…）拖进实名认证的依赖链。
// 本函数是它的同款实现，记账口径逐字对齐 docs/finance-ledger.md §2 的「按量计费扣费」那一行。
func chargeCertifyFee(ctx context.Context, q querier, tenantID int64, amount decimal.Decimal, outerNo string) ([]feeSplit, error) {
	if !amount.IsPositive() {
		return nil, nil
	}
	desc := fmt.Sprintf("实名认证服务费（核验单 %s）", outerNo)

	tx, err := q.Begin(ctx)
	if err != nil {
		return nil, err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 聚合函数不允许 FOR UPDATE：先锁行，再在内存里求和预检
	rows, err := tx.Query(ctx,
		`SELECT id, balance::numeric::text FROM asset_accounts
		 WHERE tenant_id = $1 AND status = 1
		 ORDER BY priority ASC, id ASC FOR UPDATE`, tenantID)
	if err != nil {
		return nil, err
	}
	type acc struct {
		id      int64
		balance decimal.Decimal
	}
	var (
		accs  []acc
		total = decimal.Zero
	)
	for rows.Next() {
		var (
			a          acc
			balanceStr string
		)
		if err := rows.Scan(&a.id, &balanceStr); err != nil {
			rows.Close()
			return nil, err
		}
		a.balance = money.Parse(balanceStr)
		total = total.Add(a.balance)
		accs = append(accs, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	if total.LessThan(amount) {
		return nil, ErrInsufficientBalance
	}

	var (
		splits         []feeSplit
		firstAccountID int64
		remaining      = amount
	)
	for _, a := range accs {
		if !remaining.IsPositive() {
			break
		}
		take := a.balance
		if take.GreaterThan(remaining) {
			take = remaining
		}
		if !take.IsPositive() {
			continue
		}
		balAfter := a.balance.Sub(take)
		if firstAccountID == 0 {
			firstAccountID = a.id
		}
		if _, err := tx.Exec(ctx,
			`UPDATE asset_accounts
			 SET balance = $1, total_consumed = COALESCE(total_consumed, 0) + $2, updated_at = NOW()
			 WHERE id = $3`,
			money.Format4(balAfter), money.Format4(take), a.id); err != nil {
			return nil, err
		}
		// 余额动了就必须有 asset_transactions，否则余额链断裂（对账检查1/2）
		if _, err := tx.Exec(ctx,
			`INSERT INTO asset_transactions
			   (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, created_at)
			 VALUES ($1, 'debit', $2, $3, $4, $5, 0, $6, NOW())`,
			a.id, money.Format4(take), money.Format4(a.balance), money.Format4(balAfter),
			repo.TxRelatedRealName, desc); err != nil {
			return nil, err
		}
		splits = append(splits, feeSplit{accountID: a.id, amount: take})
		remaining = remaining.Sub(take)
	}
	if remaining.IsPositive() {
		return nil, ErrInsufficientBalance
	}

	// 平台现金视角：这是平台确认的一笔服务收入，记 deduct 且为**正数**。
	// related_id 只能留 0(NULL)——核验单还没建（建单必须在 initialize 之后拿到
	// certify_id 才有意义），此刻还没有 id 可引。追溯靠 description 里的
	// outer_order_no，它在 real_name_verifications 上有唯一索引。
	if err := repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId:       tenantID,
		Type:           repo.TxRecordTypeDeduct,
		Amount:         money.Format(amount),
		AssetAccountId: firstAccountID,
		RelatedType:    repo.TxRelatedRealName,
		Description:    desc,
	}); err != nil {
		return nil, err
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, err
	}
	return splits, nil
}

// refundCertifyFee 补偿退款：initialize 失败（平台没花钱）时把刚扣的服务费原路退回。
// 按 chargeCertifyFee 记录的逐账户落点反向入账，金额与账户完全对称。
//
// 返回 error 只用于日志——调用方此刻已经要给用户报"发起核验失败"了，
// 退款再失败也不该改变那个结论，但必须留下能被发现的痕迹。
func refundCertifyFee(ctx context.Context, q querier, tenantID int64, splits []feeSplit, outerNo string) error {
	if len(splits) == 0 {
		return nil
	}
	desc := fmt.Sprintf("实名认证服务费退回（核验单 %s 发起失败）", outerNo)

	tx, err := q.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()

	total := decimal.Zero
	var firstAccountID int64
	for _, s := range splits {
		if !s.amount.IsPositive() {
			continue
		}
		var beforeStr, afterStr string
		// RETURNING 里的 balance 已是新值，balance_before 用新值减回退款额得到，
		// 与实际改动天然一致（不依赖读时快照，避免并发下写出错误的余额链）
		if err := tx.QueryRow(ctx,
			`UPDATE asset_accounts
			 SET balance = balance + $1::numeric,
			     total_consumed = GREATEST(COALESCE(total_consumed, 0) - $1::numeric, 0),
			     updated_at = NOW()
			 WHERE id = $2
			 RETURNING (balance - $1::numeric)::numeric::text, balance::numeric::text`,
			money.Format4(s.amount), s.accountID).Scan(&beforeStr, &afterStr); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("退款目标账户 %d 不存在", s.accountID)
			}
			return err
		}
		if _, err := tx.Exec(ctx,
			`INSERT INTO asset_transactions
			   (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, created_at)
			 VALUES ($1, 'credit', $2, $3, $4, $5, 0, $6, NOW())`,
			s.accountID, money.Format4(s.amount), beforeStr, afterStr,
			repo.TxRelatedRealName, desc); err != nil {
			return err
		}
		if firstAccountID == 0 {
			firstAccountID = s.accountID
		}
		total = total.Add(s.amount)
	}
	if !total.IsPositive() {
		return nil
	}
	// 平台现金视角：钱退回给租户 = 平台出款，refund 记**负数**（对账检查5 断言 refund 恒负）
	if err := repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId:       tenantID,
		Type:           repo.TxRecordTypeRefund,
		Amount:         repo.NegAmount(money.Format(total)),
		AssetAccountId: firstAccountID,
		RelatedType:    repo.TxRelatedRealName,
		Description:    desc,
	}); err != nil {
		return err
	}
	return tx.Commit(ctx)
}
