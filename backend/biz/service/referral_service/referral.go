// Package referral_service 推广返佣：注册绑定、支付记佣、延迟结算、退款冲回。
//
// 规则（阶段 B 决策）：一级返佣；比例/延迟/开关走 config 表
// （referral.rate 默认 0.10、referral.settle_delay_days 默认 7、referral.enabled 没有这一行时按 true 算——
// 2.6.3.0 起从没用过返佣的库启动时会写一行 false，见 default_off.go）；
// 佣金 = 订单实付 × 比例，支付成功产生"待结算"，延迟期满 cron 入推广人现金余额，
// 退款审批通过则作废（未结算）或负向冲回（已结算）。
package referral_service

import (
	"context"
	"errors"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/alert"
	"Printf/backend_template/pkg/money"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/shopspring/decimal"
)

// 佣金状态
const (
	commPending  = 1 // 待结算
	commSettled  = 2 // 已结算
	commReversed = 3 // 已冲回/作废
)

// Config 返佣配置（config 表可覆盖）。
type Config struct {
	Enabled   bool
	Rate      decimal.Decimal
	DelayDays int
}

func loadConfig(ctx context.Context) Config {
	cfg := Config{Enabled: true, Rate: decimal.NewFromFloat(0.10), DelayDays: 7}
	if globals.DB == nil || globals.DB.Pool == nil {
		return cfg
	}
	rows, err := globals.DB.Pool.Query(ctx,
		`SELECT key, value FROM config WHERE key IN ('referral.rate','referral.settle_delay_days','referral.enabled')`)
	if err != nil {
		return cfg
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) != nil {
			continue
		}
		switch k {
		case "referral.rate":
			if r, err := decimal.NewFromString(strings.TrimSpace(v)); err == nil && r.GreaterThan(decimal.Zero) && r.LessThan(decimal.NewFromInt(1)) {
				cfg.Rate = r
			}
		case "referral.settle_delay_days":
			if d, err := strconv.Atoi(strings.TrimSpace(v)); err == nil && d >= 0 {
				cfg.DelayDays = d
			}
		case "referral.enabled":
			cfg.Enabled = strings.TrimSpace(v) != "false" && strings.TrimSpace(v) != "0"
		}
	}
	return cfg
}

// EncodeCode 用户ID → 推广码（大写 base36）。
func EncodeCode(userID int64) string {
	return strings.ToUpper(strconv.FormatInt(userID, 36))
}

// DecodeCode 推广码 → 用户ID；非法返回 0。
func DecodeCode(code string) int64 {
	id, err := strconv.ParseInt(strings.ToLower(strings.TrimSpace(code)), 36, 64)
	if err != nil || id <= 0 {
		return 0
	}
	return id
}

// Bind 注册时绑定推荐关系。幂等宽松：码非法/自荐/推广人不存在/已绑定时静默跳过。
func Bind(ctx context.Context, refereeUserID int64, code string) {
	if code == "" || refereeUserID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	referrerID := DecodeCode(code)
	if referrerID <= 0 || referrerID == refereeUserID {
		return
	}
	// 返佣关着不建推荐关系（Q78 的延伸）：不然等站长哪天打开返佣，这些关系就开始记佣金；
	// 而且「已有推广人」的租户绑不了渠道码（channel_service.Bind 只算一个来源），关着返佣反倒把渠道码挡了
	if !Enabled(ctx) {
		return
	}
	var exists int
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM users WHERE id = $1 AND deleted_at IS NULL`, referrerID).Scan(&exists); err != nil || exists == 0 {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		`INSERT INTO referrals (referrer_user_id, referee_user_id) VALUES ($1, $2)
		 ON CONFLICT (referee_user_id) DO NOTHING`, referrerID, refereeUserID); err != nil {
		hlog.CtxWarnf(ctx, "referral bind failed referrer=%d referee=%d: %v", referrerID, refereeUserID, err)
	}
}

// AccrueCommission 订单支付成功记佣（被推荐人租户 → 推广人待结算佣金）。
// 与会员消费累计并列挂在两条支付成功路径上；失败仅告警。
func AccrueCommission(ctx context.Context, refereeTenantID, orderID int64, amount string) {
	if refereeTenantID <= 0 || orderID <= 0 || amount == "" || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	cfg := loadConfig(ctx)
	if !cfg.Enabled {
		return
	}
	// 租户 → 用户 → 推荐关系
	var referrerUserID int64
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT r.referrer_user_id
		FROM tenants t JOIN referrals r ON r.referee_user_id = t.user_id
		WHERE t.id = $1`, refereeTenantID).Scan(&referrerUserID)
	if err != nil || referrerUserID <= 0 {
		return // 无推荐关系
	}
	amt, err := decimal.NewFromString(amount)
	if err != nil || amt.LessThanOrEqual(decimal.Zero) {
		return
	}
	// 计佣基数只认订单实付里的真金白银：赠送余额和授信透支不计佣，
	// 否则「平台送的钱/平台垫的钱」经一次下单就变成推广人可提现的现金，
	// 是一条零成本套现通道（送 100 券 → 下单 → 拿 10 元现金佣金）。
	base := cashBaseOf(ctx, orderID, amt)
	if base.LessThanOrEqual(decimal.Zero) {
		hlog.CtxInfof(ctx, "referral: order %d 实付中无现金部分（赠送余额/授信），不计佣", orderID)
		return
	}
	comm := base.Mul(cfg.Rate).Round(2)
	if comm.LessThanOrEqual(decimal.Zero) {
		return
	}
	no := "CM" + strings.ToUpper(strconv.FormatInt(time.Now().UnixNano(), 36))
	// order_amount 记的是计佣基数（现金部分），不是订单实付总额——
	// 事后要能解释这笔佣金是按哪个数算出来的。
	// ON CONFLICT DO NOTHING + order_id 唯一索引：记佣对每张订单最多一次。
	// 裸 INSERT 时任何新增的支付完成路径（补单、人工确认、MQ 重投）都会直接落两条，
	// 而 ReverseByOrder 只冲回一条，差额永久留存。
	tag, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO referral_commissions
			(commission_no, referrer_user_id, referee_tenant_id, order_id, order_amount, rate, amount, status)
		VALUES ($1, $2, $3, $4, $5, $6, $7, 1)
		ON CONFLICT (order_id) DO NOTHING`,
		no, referrerUserID, refereeTenantID, orderID, base.StringFixed(2), cfg.Rate.String(), comm.StringFixed(2))
	if err != nil {
		// 42P10 = ON CONFLICT 的推断列上没有匹配的唯一索引。
		//
		// 本地库有 idx_ref_comm_order UNIQUE(order_id)，但它是靠迁移建的，
		// 目标环境上可能因为存在重复数据而建失败（CREATE UNIQUE INDEX 会报错，
		// 迁移若被人工跳过就留下一个没有唯一索引的表）。那种环境下这条 INSERT
		// 恒定报 42P10，于是**每一张订单的佣金都记不上** —— 推广人一分钱拿不到，
		// 而日志里只有一行 Warn，没人会发现。
		//
		// 降级：去掉 ON CONFLICT 直接 INSERT，佣金照记（宁可重复也不能不记，
		// 重复可以事后对账冲掉，漏记是永久损失），同时打资金告警要求补索引。
		if isMissingUniqueIndex(err) {
			alert.Moneyf(ctx, alert.ScenarioReferralIndexMissing,
				"referral_commissions.order_id 缺唯一索引(42P10)，order=%d 的佣金改用普通 INSERT 落库，"+
					"记佣幂等性已失效，请立即按 docs/finance-ledger.md「上线前去重检查 SQL」补索引", orderID)
			if _, ierr := globals.DB.Pool.Exec(ctx, `
				INSERT INTO referral_commissions
					(commission_no, referrer_user_id, referee_tenant_id, order_id, order_amount, rate, amount, status)
				VALUES ($1, $2, $3, $4, $5, $6, $7, 1)`,
				no, referrerUserID, refereeTenantID, orderID, base.StringFixed(2), cfg.Rate.String(), comm.StringFixed(2)); ierr != nil {
				alert.Moneyf(ctx, alert.ScenarioReferralIndexMissing,
					"referral_commissions 降级 INSERT 仍失败 order=%d: %v", orderID, ierr)
				return
			}
			hlog.CtxWarnf(ctx, "referral: order %d 佣金以降级方式记入（无唯一索引，可能重复）", orderID)
			return
		}
		hlog.CtxWarnf(ctx, "referral accrue failed order=%d: %v", orderID, err)
		return
	}
	if tag.RowsAffected() == 0 {
		hlog.CtxInfof(ctx, "referral: order %d 已记过佣金，本次跳过", orderID)
		return
	}
	hlog.CtxInfof(ctx, "referral: order %d amount %s (cash base %s) → commission %s to user %d (pending)",
		orderID, amount, base.StringFixed(2), comm.StringFixed(2), referrerUserID)
}

// cashBaseOf 取一张订单实付金额里可计佣的现金部分。
//
// 余额支付会为每个被扣的资产账户留一条 asset_transactions(debit, related_type='order')，
// 据此把「现金账户扣的钱」摘出来：
//   - gift（赠送余额）扣的部分不计佣 —— 那是平台送的额度；
//   - credit 授信、以及现金账户被透支成负数的那一段也不计佣 —— 那是平台垫的钱，
//     所以每条只取 min(扣减额, max(扣款前余额, 0))；
//   - 网关支付（支付宝/微信/USDT…）没有这些明细，整笔都是真钱，按订单实付计。
//
// 查不到明细行 = 不是余额支付，回落订单实付；查询本身出错时同样回落，
// 宁可按老口径计佣，也不要因为一条统计查询失败而漏掉推广人的钱。
func cashBaseOf(ctx context.Context, orderID int64, paid decimal.Decimal) decimal.Decimal {
	if globals.DB == nil || globals.DB.Pool == nil || orderID <= 0 {
		return paid
	}
	var (
		cashPaid string
		rowCount int64
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT COALESCE(SUM(
		         CASE WHEN aa.type = 'cash'
		              THEN LEAST(at.amount, GREATEST(at.balance_before, 0))
		              ELSE 0 END), 0)::text,
		       COUNT(*)
		FROM asset_transactions at
		JOIN asset_accounts aa ON aa.id = at.account_id
		WHERE at.related_type = 'order' AND at.related_id = $1 AND at.type = 'debit'`, orderID).
		Scan(&cashPaid, &rowCount)
	if err != nil {
		hlog.CtxWarnf(ctx, "referral: order %d 计佣基数查询失败，回落订单实付: %v", orderID, err)
		return paid
	}
	if rowCount == 0 {
		return paid // 网关/线下收款：整笔都是真钱
	}
	base := money.Parse(cashPaid)
	if base.GreaterThan(paid) {
		base = paid
	}
	if base.IsNegative() {
		return decimal.Zero
	}
	return base
}

// SettleDue 结算到期佣金（cron 每日调用）：入推广人现金账户 + 记流水。
//
// 结算 = 佣金变成推广人可提现的现金，一旦提走就再也追不回来，所以
// **结算必须晚于退款结论**。两道闸：
//
//  1. 时间窗 referral.settle_delay_days（config 表，默认 7 天）。本系统对
//     退款申请不设期限，单靠时间窗永远不可能"等够"，所以它只是常规缓冲，
//     真正兜底的是第 2 条。运营侧应把它调到不短于对外承诺的退款期限。
//  2. 订单状态闸：订单已取消/已退款/已关闭（status 2/3/4），或该订单的支付单
//     上还挂着未出结论的退款单（refunds.status 0待审/1已批/2处理中），一律
//     跳过本轮，等结论出来再说。没有这一条时，7 天窗口一过就把钱结出去，
//     第 8 天审批的退款只能把推广人余额往负里冲（现在冲回还有下限，
//     结果就是平台直接吃掉这笔佣金）。
func SettleDue(ctx context.Context) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	cfg := loadConfig(ctx)
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT rc.id, rc.commission_no, rc.referrer_user_id, rc.amount::text
		FROM referral_commissions rc
		WHERE rc.status = 1
		  AND rc.created_at <= NOW() - ($1 || ' days')::interval
		  AND NOT EXISTS (
		        SELECT 1 FROM orders o
		        WHERE o.id = rc.order_id AND o.status IN (2, 3, 4))
		  AND NOT EXISTS (
		        SELECT 1 FROM refunds r
		        JOIN payments p ON p.id = r.payment_id
		        WHERE p.related_type = 'order' AND p.related_id = rc.order_id
		          AND r.status IN (0, 1, 2))
		ORDER BY rc.id LIMIT 500`, strconv.Itoa(cfg.DelayDays))
	if err != nil {
		hlog.CtxErrorf(ctx, "referral settle: query due failed: %v", err)
		return
	}
	type due struct {
		id     int64
		no     string
		userID int64
		amount string
	}
	var list []due
	for rows.Next() {
		var d due
		if rows.Scan(&d.id, &d.no, &d.userID, &d.amount) == nil {
			list = append(list, d)
		}
	}
	rows.Close()

	settled := 0
	for _, d := range list {
		if creditReferrer(ctx, d.userID, d.amount, d.no, d.id) {
			settled++
		}
	}
	if len(list) > 0 {
		hlog.CtxInfof(ctx, "referral settle: %d/%d settled", settled, len(list))
	}
}

// creditReferrer 单笔结算：确保推广人租户与现金账户 → 加余额 + 流水 + 佣金置已结算（同事务）。
func creditReferrer(ctx context.Context, userID int64, amount, commissionNo string, commissionID int64) bool {
	tenantID := middleware.EnsureTenantForUser(ctx, userID, "")
	if tenantID <= 0 {
		return false
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return false
	}
	defer func() { _ = tx.Rollback(ctx) }()

	// 确保现金账户存在并锁行
	var accountID int64
	var balanceBefore string
	err = tx.QueryRow(ctx,
		`SELECT id, balance FROM asset_accounts WHERE tenant_id = $1 AND type = 'cash' ORDER BY priority DESC, id LIMIT 1 FOR UPDATE`,
		tenantID).Scan(&accountID, &balanceBefore)
	if err != nil {
		if err = tx.QueryRow(ctx,
			`INSERT INTO asset_accounts (tenant_id, type, name, balance, priority) VALUES ($1, 'cash', '现金账户', 0, 100) RETURNING id, balance`,
			tenantID).Scan(&accountID, &balanceBefore); err != nil {
			hlog.CtxWarnf(ctx, "referral settle: ensure cash account failed tenant=%d: %v", tenantID, err)
			return false
		}
	}

	if _, err = tx.Exec(ctx,
		`UPDATE asset_accounts SET balance = balance + $1::numeric, updated_at = NOW() WHERE id = $2`,
		amount, accountID); err != nil {
		return false
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO asset_transactions
			(account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id, created_at)
		VALUES ($1, 'commission', $2, $3, $3::numeric + $2::numeric, 'commission', $4, $5, 0, NOW())`,
		accountID, amount, balanceBefore, commissionID, "推广佣金结算 "+commissionNo); err != nil {
		return false
	}
	// 交易流水：佣金结算此前只写 asset_transactions，管理端「交易流水」页看不到。
	// 平台视角是出款，记负数。
	if err = repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId:       tenantID,
		Type:           repo.TxRecordTypeCommission,
		Amount:         repo.NegAmount(amount),
		AssetAccountId: accountID,
		RelatedType:    repo.TxRelatedCommission,
		RelatedId:      commissionID,
		Description:    "推广佣金结算 " + commissionNo,
	}); err != nil {
		hlog.CtxWarnf(ctx, "referral settle: insert transaction_record failed commission=%d: %v", commissionID, err)
		return false
	}
	// 状态翻转必须核对生效行数：并发/多实例结算同一笔时，两边都会加余额、写流水，
	// 但只有一边能把 status 从 1 翻到 2。若本次翻不动（RowsAffected!=1），回滚整笔，
	// 杜绝佣金双发。
	tag, err := tx.Exec(ctx,
		`UPDATE referral_commissions SET status = 2, settled_at = NOW(), updated_at = NOW() WHERE id = $1 AND status = 1`,
		commissionID)
	if err != nil {
		return false
	}
	if tag.RowsAffected() != 1 {
		return false
	}
	return tx.Commit(ctx) == nil
}

// ReverseByOrder 全额冲回（管理端手工冲回、订单全额退款）。
func ReverseByOrder(ctx context.Context, orderID int64, reason string) {
	ReverseByOrderRatio(ctx, orderID, reason, decimal.NewFromInt(1))
}

// ReverseByOrderRatio 按比例冲回佣金：ratio = 本次退款额 / 订单支付额，取值 (0,1]。
//
// 为什么要按比例（而不是"只在全额退款时才冲"）：
// 原实现无金额参数，按 order_id 一律冲回**整笔**佣金，部分退款也会调到这里——退 1 元也把 100 元订单的
// 10 元佣金整个扣回去，推广人余额直接被扣成负数。
// 反过来若改成"移到守卫之后、只在全额退款时冲"，则退 99.99% 的单一分佣金都不冲，
// 那本身就是一条套利通道（下单 → 记佣 → 退掉 99.99% → 佣金原样留着）。
// 只有按实退比例冲减两头都堵得住，也是唯一账实一致的口径。
//
// 冲减基数取「原始佣金」= order_amount × rate（两列都在库里），而不是当前
// amount：多次部分退款时 amount 已经被前几次减过，再按比例乘会越冲越少
// （退 30% 两次只冲回 30%+21%）。基数固定才能让 N 次部分退款合计冲回 N 次比例之和。
func ReverseByOrderRatio(ctx context.Context, orderID int64, reason string, ratio decimal.Decimal) {
	if orderID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if ratio.LessThanOrEqual(decimal.Zero) {
		return
	}
	if one := decimal.NewFromInt(1); ratio.GreaterThan(one) {
		ratio = one
	}
	// 组合支付的两笔同时通过退款、或正好赶上结算时，读到的数已经被别人改了：重读再冲，不能就这么漏掉这一笔。
	for range reverseMaxTries {
		if !reverseOnce(ctx, orderID, reason, ratio) {
			return
		}
	}
	hlog.CtxErrorf(ctx, "[ALERT] referral reverse: 订单 %d 的佣金试了 %d 次都赶上别人在改，这次没冲（%s），请人工核对", orderID, reverseMaxTries, reason)
}

// reverseMaxTries 冲佣金撞上并发时最多试几次。
const reverseMaxTries = 5

// reverseOnce 冲一次。回 true = 读完以后这笔佣金被别人改了、什么都没动，要重读再来。
func reverseOnce(ctx context.Context, orderID int64, reason string, ratio decimal.Decimal) (again bool) {
	var id, userID int64
	var status int16
	var curAmt, no, orderAmt, rateStr string
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, referrer_user_id, status, amount::text, commission_no,
		       order_amount::text, rate::text
		FROM referral_commissions WHERE order_id = $1 AND status IN (1,2)`, orderID).
		Scan(&id, &userID, &status, &curAmt, &no, &orderAmt, &rateStr)
	if err != nil {
		return false // 无佣金
	}
	cur := money.Parse(curAmt)
	if !cur.IsPositive() {
		return false // 已经冲干净了
	}
	// 原始佣金；order_amount/rate 缺失（历史数据）时回落当前 amount
	origComm := money.Parse(orderAmt).Mul(money.Parse(rateStr)).Round(2)
	if !origComm.IsPositive() {
		origComm = cur
	}
	rev := origComm.Mul(ratio).Round(2)
	if rev.GreaterThan(cur) {
		rev = cur // 冲回额永远不超过还挂着的佣金
	}
	if !rev.IsPositive() {
		return false
	}
	remain := cur.Sub(rev)

	if status == commPending {
		// 未结算：钱还没出去，直接从待结算额里扣，扣光则整笔作废。
		// 带 amount = 原值 的乐观锁：并发/重复冲回只生效一次。
		nextStatus := commPending
		mark := "订单部分退款冲减: "
		if !remain.IsPositive() {
			nextStatus = commReversed
			mark = "订单退款作废: "
		}
		tag, err := globals.DB.Pool.Exec(ctx, `
			UPDATE referral_commissions
			SET amount = $2::numeric, status = $3, remark = $4, updated_at = NOW()
			WHERE id = $1 AND status = 1 AND amount = $5::numeric`,
			id, money.Format(remain), nextStatus, mark+reason, curAmt)
		if err != nil {
			hlog.CtxErrorf(ctx, "[ALERT] referral reverse: 佣金 %s（订单 %d）没冲成: %v", no, orderID, err)
			return false
		}
		if tag.RowsAffected() != 1 {
			return true
		}
		hlog.CtxInfof(ctx, "referral reverse: pending commission %s -%s (remain %s, order %d)",
			no, money.Format(rev), money.Format(remain), orderID)
		return false
	}

	// 已结算：钱已经进了推广人的现金账户，要负向冲回。
	tenantID := middleware.EnsureTenantForUser(ctx, userID, "")
	if tenantID <= 0 {
		return false
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return false
	}
	defer func() { _ = tx.Rollback(ctx) }()
	var accountID int64
	var balanceBefore string
	if err = tx.QueryRow(ctx,
		`SELECT id, balance FROM asset_accounts WHERE tenant_id = $1 AND type = 'cash' ORDER BY priority DESC, id LIMIT 1 FOR UPDATE`,
		tenantID).Scan(&accountID, &balanceBefore); err != nil {
		return false
	}
	// 冲回下限：不得把可提现余额冲成负数。
	//
	// 原实现注释写着"允许余额为负，账实一致"，但负余额在本系统里没有任何
	// 承接机制——扣费/提现/下单一路按 balance 判断，一个负数账户会让推广人
	// 后续所有真金白银的充值先被这笔隐性欠款吃掉，且没有任何页面告诉他为什么。
	// 所以冲到 0 为止，冲不动的部分记进 remark 并打资金告警，由运营按追偿流程处理。
	actual := rev
	bal := money.Parse(balanceBefore)
	if bal.LessThan(actual) {
		if bal.IsPositive() {
			actual = bal
		} else {
			actual = decimal.Zero
		}
	}
	short := rev.Sub(actual)

	if actual.IsPositive() {
		amtStr := money.Format(actual)
		if _, err = tx.Exec(ctx,
			`UPDATE asset_accounts SET balance = balance - $1::numeric, updated_at = NOW() WHERE id = $2`,
			amtStr, accountID); err != nil {
			return false
		}
		if _, err = tx.Exec(ctx, `
			INSERT INTO asset_transactions
				(account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id, created_at)
			VALUES ($1, 'commission', $2::numeric * -1, $3, $3::numeric - $2::numeric, 'commission', $4, $5, 0, NOW())`,
			accountID, amtStr, balanceBefore, id, "推广佣金冲回 "+no+": "+reason); err != nil {
			hlog.CtxWarnf(ctx, "referral reverse: insert tx failed commission=%d: %v", id, err)
			return false
		}
		// 冲回是平台把已付出的佣金收回来，记正数。金额记**实际扣到的**那部分，
		// 不是应冲额——账实一致优先于"账面看起来冲干净了"。
		if err = repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
			TenantId:       tenantID,
			Type:           repo.TxRecordTypeCommission,
			Amount:         amtStr,
			AssetAccountId: accountID,
			RelatedType:    repo.TxRelatedCommission,
			RelatedId:      id,
			Description:    "推广佣金冲回 " + no + ": " + reason,
		}); err != nil {
			hlog.CtxWarnf(ctx, "referral reverse: insert transaction_record failed commission=%d: %v", id, err)
			return false
		}
	}

	mark := "已结算冲回 " + money.Format(actual) + ": " + reason
	if short.IsPositive() {
		mark += "（余额不足，欠追回 " + money.Format(short) + "）"
	}
	nextStatus := commSettled
	if !remain.IsPositive() {
		nextStatus = commReversed
	}
	// status + amount 双重守卫 + 生效行数核对：退款审批与管理端手工冲回可能并发
	// 命中同一笔已结算佣金，两边都读到同一个 amount、各扣一次余额。只有一边能
	// 让这条 UPDATE 生效，翻不动就回滚，防止余额被重复扣回。
	tag, err := tx.Exec(ctx, `
		UPDATE referral_commissions
		SET amount = $2::numeric, status = $3, remark = $4, updated_at = NOW()
		WHERE id = $1 AND status = 2 AND amount = $5::numeric`,
		id, money.Format(remain), nextStatus, mark, curAmt)
	if err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] referral reverse: 佣金 %s（订单 %d）没冲成: %v", no, orderID, err)
		return false
	}
	if tag.RowsAffected() != 1 {
		return true // 余额那边的改动随事务回滚
	}
	if err := tx.Commit(ctx); err != nil {
		hlog.CtxErrorf(ctx, "[ALERT] referral reverse: 佣金 %s（订单 %d）没冲成: %v", no, orderID, err)
		return false
	}
	if short.IsPositive() {
		alert.Moneyf(ctx, alert.ScenarioCommissionReverseShort,
			"佣金 %s（order=%d）应冲回 %s，推广人现金余额只够冲 %s，欠追回 %s，请走人工追偿",
			no, orderID, money.Format(rev), money.Format(actual), money.Format(short))
	}
	hlog.CtxInfof(ctx, "referral reverse: settled commission %s -%s (remain %s, order %d)",
		no, money.Format(actual), money.Format(remain), orderID)
	return false
}

// isMissingUniqueIndex 判断错误是否为 PostgreSQL 42P10
// （invalid_column_reference：ON CONFLICT 推断列上没有匹配的唯一/排他约束）。
func isMissingUniqueIndex(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "42P10"
}
