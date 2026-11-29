package asset_service

import (
	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/asset"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"context"
	"fmt"
	"time"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
)

// assetAccountTypeCash 现金账户：用户真金白银充进来的钱，也是唯一可提现的账户类型。
const assetAccountTypeCash = "cash"

// Withdraw 用户提现（创建提现单 + 冻结金额，待管理员审核）架构 §6.10 §5.7
func (s *AssetService) Withdraw(ctx context.Context, c *app.RequestContext, req *asset.WithdrawReq) (*asset.WithdrawResp, int) {
	resp := &asset.WithdrawResp{}

	tenantID := getTenantIDFromCtx(c)
	if tenantID <= 0 {
		// 路由挂的是 JWTAuthOptional，匿名请求也会进来。此前返回 AssetSuccess，
		// 客户端会显示「提现已提交」而实际什么都没做；与同包 Recharge /
		// ListAssetAccount 对齐，返回身份缺失。
		return resp, code.AssetTenantMissing
	}

	// 仅租户所有者可提现。
	//
	// 提现是把钱转出平台的唯一路径，收款账号由申请人自己填 —— 与"付账单、充值、
	// 开票"这类钱在体系内流转的财务动作不是一个量级：后者最坏是把钱花在自家服务上，
	// 前者最坏是钱进了别人的银行卡，且事后只能靠人工追。所以连 admin 子账号
	// 也不放行（见 middleware.TenantRoleIsManager 的口径这里刻意不用），
	// 一律要求租户所有者本人。
	//
	// 中间件那一层（tenant_resolver.go 的 financeWriteDenyPrefixes）已经挡了
	// finance 子账号走 HTTP 的情况，这里是业务层兜底：任何绕开中间件的调用路径
	// —— 内部调用、将来新挂的路由、忘了挂 TenantResolver 的路由 —— 都不能把钱提走。
	if role := middleware.TenantRoleFromRequest(c); role != middleware.TenantRoleOwner {
		hlog.CtxWarnf(ctx, "withdraw rejected: 非租户所有者, tenant=%d role=%s", tenantID, role)
		return resp, code.ForbiddenAccess
	}

	amount, err := money.ParseStrict(req.Amount)
	if err != nil || !amount.IsPositive() {
		return resp, code.InvalidAmount
	}
	// 金额只规整一次，后续冻结扣款、提现单、两张流水全用同一个值：
	// 提交 10.00005 时若扣款用原串、落库用 Format4，balance_before 会由
	// RETURNING 反推出未规整值，余额链在第 5 位小数上分叉。
	amountStr := money.Format4(amount)

	// 校验账户归属 + 类型 + 状态 + 余额
	var ownerTenant int64
	var accStatus int16
	var balanceStr, accType string
	row := globals.DB.Pool.QueryRow(ctx,
		`SELECT tenant_id, type, status, balance::numeric::text FROM asset_accounts WHERE id = $1`, req.AccountId)
	if err := row.Scan(&ownerTenant, &accType, &accStatus, &balanceStr); err != nil {
		return resp, code.AssetAccountNotFound
	}
	if ownerTenant != tenantID {
		return resp, code.AssetAccountNotFound
	}
	// 冻结/关闭的账户（风控）不得提现——否则冻结形同虚设。
	if accStatus != 1 {
		return resp, code.AccountFrozen
	}
	// 只有现金账户可以提现。
	//
	// 此前这里只按 id 查、只校验归属和余额，**从不看 type**：租户把自己赠送账户的
	// id 传进来，就能把平台送的营销赠款提现成真金白银 —— 等于直接送现金。
	// 赠送余额与充值余额在扣费上分得很清楚（priority 0 vs 1，赠送先消耗），
	// 提现这一侧却完全没分。
	//
	// 信用额度(credit)同理不可提现：那是平台授信，不是用户的钱。
	// 用白名单而不是黑名单：以后新增账户类型（积分、代金券、带宽配额…）
	// 默认不可提现才是安全的，漏加一行黑名单就是资损。
	if accType != assetAccountTypeCash {
		return resp, code.WithdrawAccountTypeNotAllowed
	}
	if money.Parse(balanceStr).LessThan(amount) {
		return resp, code.InsufficientBalance
	}

	// 冻结金额：balance -= amount, frozen_amount += amount
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return resp, code.WithdrawFailed
	}
	defer tx.Rollback(ctx)

	// RETURNING 一次拿到改动前后的余额：asset_transactions 的 balance_before/after
	// 必须与本条 UPDATE 的实际效果一致，不能用事务外那次预读的 balanceStr
	//（那是没加锁读的，并发下会写出错位的余额链）。
	// 条件更新是并发下防超扣的唯一屏障：WHERE 带 status=1 且 balance>=amount，
	// 由数据库保证「先到先得」。事务外那次预读余额是没加锁的，两笔并发提现都能
	// 通过 L57 预检，只有这里的谓词能拦下第二笔（匹配不到行 → ErrNoRows）。
	var balBefore, balAfter string
	if err := tx.QueryRow(ctx,
		`UPDATE asset_accounts
		 SET balance = balance - $1::numeric, frozen_amount = frozen_amount + $1::numeric, updated_at = NOW()
		 WHERE id = $2 AND status = 1 AND balance >= $1::numeric
		 RETURNING (balance + $1::numeric)::text, balance::text`,
		amountStr, req.AccountId).Scan(&balBefore, &balAfter); err != nil {
		if err == pgx.ErrNoRows {
			// 并发下余额已被另一笔提现扣走 / 账户刚被冻结：拒绝，绝不允许扣成负数
			return resp, code.InsufficientBalance
		}
		return resp, code.WithdrawFailed
	}

	withdrawNo := fmt.Sprintf("WD%d", time.Now().UnixNano())

	// 落一条提现单：这是放款/驳回的载体。此前全系统没有 withdrawals 表，
	// 冻结的钱没有任何后续处置路径（finance-ledger §5 记载的结构性缺口）。
	withdrawalID, err := repo.CreateWithdrawalTx(ctx, tx, &entity.Withdrawal{
		TenantId:       tenantID,
		WithdrawNo:     withdrawNo,
		AssetAccountId: req.AccountId,
		Amount:         amountStr,
		Method:         req.Method,
		AccountHolder:  zeronull.Text(valueOrEmpty(req.AccountHolder)),
		AccountNo:      zeronull.Text(valueOrEmpty(req.AccountNo)),
		Remark:         zeronull.Text(valueOrEmpty(req.Remark)),
	})
	if err != nil {
		hlog.CtxErrorf(ctx, "withdraw: create withdrawal record failed: %v", err)
		return resp, code.WithdrawFailed
	}

	// 余额流水：提现此前只改 balance/frozen_amount 却不写 asset_transactions，
	// 余额链在这里必然断裂（对账检查1/检查2 的根因之一，finance-ledger §5 缺口 1）。
	//
	// type 用 debit 而不是 freeze：freeze 的口径是「balance 不变、只动 frozen_amount」，
	// 而这里 balance 真的减少了，记 freeze 会直接违反对账检查3。
	// amount 记正数扣减额，与 pay_order / deduct / PayInvoice 的 debit 保持一致
	//（方向看 balance_before/after，见 finance-ledger §3.2）。
	if _, err := tx.Exec(ctx,
		`INSERT INTO asset_transactions
		   (account_id, type, amount, balance_before, balance_after,
		    related_type, related_id, description, created_at)
		 VALUES ($1, 'debit', $2::numeric, $3::numeric, $4::numeric, 'withdraw', $5, $6, NOW())`,
		req.AccountId, amountStr, balBefore, balAfter,
		withdrawalID, fmt.Sprintf("提现冻结 %s", withdrawNo)); err != nil {
		return resp, code.WithdrawFailed
	}
	// 在 transaction_records 中登记提现。注意：这条 INSERT 在事务内，
	// 失败会使整个事务 abort（旧实现列名与表结构不符，导致提现 100% 失败）。
	// 金额记负数：按平台视角，提现是平台出款（旧实现记正数，在流水页显示成收入）。
	if err := repo.InsertTxRecord(ctx, tx, &repo.TxRecord{
		TenantId:       tenantID,
		Type:           repo.TxRecordTypeWithdraw,
		Amount:         repo.NegAmount(amountStr),
		AssetAccountId: req.AccountId,
		RelatedType:    repo.TxRelatedAssetAccount,
		RelatedId:      req.AccountId,
		// 收款户名/账号仍一并落进说明：便于财务在流水页直接看到打款对象，
		// 不必跳去提现单（结构化数据现已存于 withdrawals 表，此处是冗余便利信息）
		Description: fmt.Sprintf("提现申请 %s (%s 户名:%s 账号:%s %s)",
			withdrawNo, req.Method,
			valueOrEmpty(req.AccountHolder), valueOrEmpty(req.AccountNo),
			valueOrEmpty(req.Remark)),
	}); err != nil {
		return resp, code.WithdrawFailed
	}
	if err := tx.Commit(ctx); err != nil {
		return resp, code.WithdrawFailed
	}

	resp.WithdrawNo = withdrawNo
	resp.Status = 1
	resp.Amount = amountStr
	return resp, code.AssetSuccess
}

func getTenantIDFromCtx(c *app.RequestContext) int64 {
	if v, ok := c.Get("tenant_id"); ok {
		if id, ok := v.(int64); ok {
			return id
		}
	}
	return 0
}

func valueOrEmpty(p *string) string {
	if p == nil {
		return ""
	}
	return *p
}
