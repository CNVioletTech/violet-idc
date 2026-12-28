// 资产模块聚合仓储 - 跨 asset_accounts 与 asset_transactions 的领域操作
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"
	"errors"
	"fmt"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// =============== 账户状态 / 交易类型常量 ===============

// 资产账户状态
const (
	AssetAccountStatusActive = 1 // 正常
	AssetAccountStatusFrozen = 2 // 冻结
	AssetAccountStatusClosed = 3 // 关闭/过期
)

// 资产交易类型 (asset_transactions.type)
const (
	AssetTxTypeCredit   = "credit"   // 入账（充值/退款回入/赠送）
	AssetTxTypeDebit    = "debit"    // 出账（扣款/消费/提现）
	AssetTxTypeFreeze   = "freeze"   // 冻结
	AssetTxTypeUnfreeze = "unfreeze" // 解冻
	AssetTxTypeAdjust   = "adjust"   // 调账
)

// 关联类型
const (
	AssetRelatedRecharge = "recharge"
	AssetRelatedManual   = "manual"
)

// =============== 请求/响应类型 ===============

// ListAssetAccountReq 列出资产账户请求 (兼容 Service 层调用)
type ListAssetAccountReq struct {
	TenantId    *int64 `json:"tenant_id"`
	AccountType *int32 `json:"account_type"` // 1现金 2信用 3赠送 (映射到 type 字符串)
	Status      *int32 `json:"status"`
	Page        int32  `json:"page"`
	Limit       int32  `json:"limit"`
}

// ListAssetAccountResp 列出资产账户响应
type ListAssetAccountResp struct {
	List  []entity.AssetAccount `json:"list"`
	Count int64                 `json:"count"`
}

// ListAssetTransactionReq 列出资产流水请求
type ListAssetTransactionReq struct {
	Id              int64  `json:"id"`               // 账户ID
	AccountId       *int64 `json:"account_id"`       // 兼容字段
	TransactionType *int32 `json:"transaction_type"` // 1充值 2消费 3退款 4调整 5冻结 6解冻
	StartTime       string `json:"start_time"`
	EndTime         string `json:"end_time"`
	Page            int32  `json:"page"`
	Limit           int32  `json:"limit"`
}

// ListAssetTransactionResp 列出资产流水响应
type ListAssetTransactionResp struct {
	List  []entity.AssetTransaction `json:"list"`
	Count int64                     `json:"count"`
}

// RechargeAggregateReq 充值聚合请求 (Repo 内部使用)
type RechargeAggregateReq struct {
	AccountId   int64
	Amount      string // 必须 > 0
	RelatedID   *int64
	RelatedTyp  *string // 默认 "recharge"
	OperatorID  *int64
	Description *string
}

// AdjustAggregateReq 管理员调账聚合请求
type AdjustAggregateReq struct {
	AccountId  int64
	Amount     string  // 正数加款，负数扣款
	OperatorID int64   // 必填
	Reason     string  // 必填
	Remark     *string // 可选
}

// =============== 接口定义 ===============

// AssetRepo 资产聚合仓储接口
// 跨 asset_accounts 和 asset_transactions 的事务性操作
type AssetRepo interface {
	// 基础查询
	ListAssetAccount(ctx context.Context, req *ListAssetAccountReq) *ListAssetAccountResp
	ListAssetTransaction(ctx context.Context, req *ListAssetTransactionReq) *ListAssetTransactionResp
	GetAccountByID(ctx context.Context, id int64) *entity.AssetAccount

	// 状态变更
	AdminFreezeAssetAccount(ctx context.Context, id int64) bool
	AdminUnfreezeAssetAccount(ctx context.Context, id int64) bool

	// 资金变动 (DB 事务)
	AdminAdjustAssetAccount(ctx context.Context, req *AdjustAggregateReq) bool
	Recharge(ctx context.Context, req *RechargeAggregateReq) bool

	// 直接创建账户 (供初始化/测试)
	CreateAccount(ctx context.Context, account *entity.AssetAccount) bool
}

// NewAssetRepo 返回默认实现
func NewAssetRepo() AssetRepo {
	return &AssetRepoImpl{}
}

// AssetRepoImpl 实现
type AssetRepoImpl struct{}

var _ AssetRepo = (*AssetRepoImpl)(nil)

// =============== 内部工具 ===============

// accountTypeFromInt32 将 int32 账户类型映射到 entity.AssetAccount.Type 字符串
// 1现金账户 cash / 2信用账户 credit / 3赠送账户 voucher
func accountTypeFromInt32(t int32) string {
	switch t {
	case 1:
		return "cash"
	case 2:
		return "credit"
	case 3:
		return "voucher"
	case 4:
		return "quota"
	case 5:
		return "points"
	}
	return ""
}

// transactionTypeFromInt32 将 int32 交易类型映射到 entity.AssetTransaction.Type 字符串
// 1充值 credit / 2消费 debit / 3退款 credit / 4调整 adjust / 5冻结 freeze / 6解冻 unfreeze
func transactionTypeFromInt32(t int32) string {
	switch t {
	case 1, 3:
		return AssetTxTypeCredit
	case 2:
		return AssetTxTypeDebit
	case 4:
		return AssetTxTypeAdjust
	case 5:
		return AssetTxTypeFreeze
	case 6:
		return AssetTxTypeUnfreeze
	}
	return ""
}

// addAssetAmount 在数据库精度内做 numeric 加减并返回字符串。
//
// 用 decimal 而不是 float64：资产列是 numeric(16,4)，float64 只能精确表示到
// 2^53，换算成 0.0001 单位后约 9e11 就开始丢精度；更要紧的是本项目规定金额一律
// 走 pkg/money，这里曾是唯一的例外。
//
// 落 4 位（Format4）而不是 money.Format 的 2 位：asset_accounts.balance /
// frozen_amount / total_* 与 asset_transactions 的金额列都是 numeric(16,4)，
// 用 2 位会把按量计费产生的分位以下金额直接抹掉。
func addAssetAmount(a, b string) (string, error) {
	s, _, err := addAssetAmountDec(a, b)
	return s, err
}

// addAssetAmountDec 同 addAssetAmount，但一并返回入库值对应的 decimal。
//
// 调用方需要判断新余额的符号时用这个，不要拿返回的字符串再 ParseStrict 一遍：
// 那个字符串是 Format4 刚格式化出来的，必然能解析回去，多出来的 error 分支
// 永远不可达——既测不到，也只会让人误以为那里挡住了什么。
//
// 返回的 decimal 是 Round(4) 之后的值，与字符串、与入库值三者一致：
// 直接用未舍入的和判符号会出现 -0.00001 这种"字符串是 0.0000、判定却为负"的
// 分歧，把一笔实际扣到零的调账误判成透支。
func addAssetAmountDec(a, b string) (string, decimal.Decimal, error) {
	if a == "" {
		a = "0"
	}
	if b == "" {
		b = "0"
	}
	av, err := money.ParseStrict(a)
	if err != nil {
		return "", decimal.Zero, err
	}
	bv, err := money.ParseStrict(b)
	if err != nil {
		return "", decimal.Zero, err
	}
	sum := av.Add(bv).Round(4)
	return money.Format4(sum), sum, nil
}

// parseAssetAmount 解析金额并校验。
// 返回 decimal 而非 float64，调用方用 IsPositive/IsZero 判断，避免浮点比较。
func parseAssetAmount(amount string) (decimal.Decimal, error) {
	if amount == "" {
		return decimal.Zero, errors.New("amount is empty")
	}
	v, err := money.ParseStrict(amount)
	if err != nil {
		return decimal.Zero, err
	}
	return v, nil
}

// =============== 接口实现 ===============

// ListAssetAccount 列出资产账户
func (r *AssetRepoImpl) ListAssetAccount(ctx context.Context, req *ListAssetAccountReq) *ListAssetAccountResp {
	if req == nil {
		req = &ListAssetAccountReq{}
	}

	sb := pgq.Select("*").From("asset_accounts")
	countSb := pgq.Select("COUNT(*)").From("asset_accounts")

	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.AccountType != nil {
		typ := accountTypeFromInt32(*req.AccountType)
		if typ != "" {
			sb = sb.Where(pgq.Expr("type = ?", typ))
			countSb = countSb.Where(pgq.Expr("type = ?", typ))
		}
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListAssetAccountResp{List: []entity.AssetAccount{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListAssetAccountResp{List: []entity.AssetAccount{}, Count: 0}
	}

	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.AssetAccount](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListAssetAccountResp{List: []entity.AssetAccount{}, Count: total}
	}
	return &ListAssetAccountResp{List: list, Count: total}
}

// ListAssetTransaction 列出资产流水
func (r *AssetRepoImpl) ListAssetTransaction(ctx context.Context, req *ListAssetTransactionReq) *ListAssetTransactionResp {
	if req == nil {
		req = &ListAssetTransactionReq{}
	}

	sb := pgq.Select("*").From("asset_transactions")
	countSb := pgq.Select("COUNT(*)").From("asset_transactions")

	// 优先使用 Id (路径参数), 其次 AccountId
	if req.Id > 0 {
		sb = sb.Where(pgq.Expr("account_id = ?", req.Id))
		countSb = countSb.Where(pgq.Expr("account_id = ?", req.Id))
	} else if req.AccountId != nil && *req.AccountId > 0 {
		sb = sb.Where(pgq.Expr("account_id = ?", *req.AccountId))
		countSb = countSb.Where(pgq.Expr("account_id = ?", *req.AccountId))
	}

	if req.TransactionType != nil {
		typ := transactionTypeFromInt32(*req.TransactionType)
		if typ != "" {
			sb = sb.Where(pgq.Expr("type = ?", typ))
			countSb = countSb.Where(pgq.Expr("type = ?", typ))
		}
	}
	if req.StartTime != "" {
		sb = sb.Where(pgq.Expr("created_at >= ?", req.StartTime))
		countSb = countSb.Where(pgq.Expr("created_at >= ?", req.StartTime))
	}
	if req.EndTime != "" {
		sb = sb.Where(pgq.Expr("created_at <= ?", req.EndTime))
		countSb = countSb.Where(pgq.Expr("created_at <= ?", req.EndTime))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListAssetTransactionResp{List: []entity.AssetTransaction{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListAssetTransactionResp{List: []entity.AssetTransaction{}, Count: 0}
	}

	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.AssetTransaction](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListAssetTransactionResp{List: []entity.AssetTransaction{}, Count: total}
	}
	return &ListAssetTransactionResp{List: list, Count: total}
}

// GetAccountByID 查询单个账户
func (r *AssetRepoImpl) GetAccountByID(ctx context.Context, id int64) *entity.AssetAccount {
	sb := pgq.Select("*").From("asset_accounts").Where(pgq.Expr("id = ?", id))
	res, ok := postgres.Get[entity.AssetAccount](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return res
}

// AdminFreezeAssetAccount 冻结账户
func (r *AssetRepoImpl) AdminFreezeAssetAccount(ctx context.Context, id int64) bool {
	ub := pgq.Update("asset_accounts").
		Set("status", AssetAccountStatusFrozen).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// AdminUnfreezeAssetAccount 解冻账户
func (r *AssetRepoImpl) AdminUnfreezeAssetAccount(ctx context.Context, id int64) bool {
	ub := pgq.Update("asset_accounts").
		Set("status", AssetAccountStatusActive).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", id))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// CreateAccount 创建账户
func (r *AssetRepoImpl) CreateAccount(ctx context.Context, account *entity.AssetAccount) bool {
	repo := &AssetAccountRepoImpl{}
	return repo.Create(ctx, account)
}

// Recharge 充值: INSERT asset_transaction (credit) + UPDATE asset_account.balance += amount + total_recharged += amount
// 在 DB 事务内执行
func (r *AssetRepoImpl) Recharge(ctx context.Context, req *RechargeAggregateReq) bool {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "Recharge: begin tx failed: %v", err)
		return false
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := RechargeInTx(ctx, tx, req); err != nil {
		hlog.CtxErrorf(ctx, "Recharge: %v", err)
		return false
	}

	if err := tx.Commit(ctx); err != nil {
		hlog.CtxErrorf(ctx, "Recharge: commit failed: %v", err)
		return false
	}
	return true
}

// RechargeInTx 在调用方提供的事务里执行充值入账（锁账户 → 加余额/total_recharged → 写流水）。
// 抽出来是为了让网关回调把「收款落定」与「余额入账」放进同一事务：此前入账在
// 收款事务提交后单独调 Recharge，一旦入账失败（账户冻结/DB 抖动）钱已收、余额没加，
// 且已应答网关 success 不再重推，只剩一条日志。放进同一事务后失败即整体回滚、
// 支付单保持 pending，网关重推或 AdminSyncPayment 可安全重放。
func RechargeInTx(ctx context.Context, tx pgx.Tx, req *RechargeAggregateReq) error {
	if req == nil {
		return fmt.Errorf("recharge: nil req")
	}
	amt, err := parseAssetAmount(req.Amount)
	if err != nil || !amt.IsPositive() {
		return fmt.Errorf("recharge: invalid amount %q: %v", req.Amount, err)
	}

	// 1. SELECT 当前账户余额 (FOR UPDATE)
	var (
		balanceBefore  string
		totalRecharged string
		status         int16
	)
	if err := tx.QueryRow(ctx,
		"SELECT balance, total_recharged, status FROM asset_accounts WHERE id = $1 FOR UPDATE",
		req.AccountId,
	).Scan(&balanceBefore, &totalRecharged, &status); err != nil {
		return fmt.Errorf("recharge: lock account %d failed: %w", req.AccountId, err)
	}
	if status == AssetAccountStatusFrozen || status == AssetAccountStatusClosed {
		return fmt.Errorf("recharge: account %d not active, status=%d", req.AccountId, status)
	}

	balanceAfter, err := addAssetAmount(balanceBefore, req.Amount)
	if err != nil {
		return fmt.Errorf("recharge: add balance failed: %w", err)
	}
	totalRechargedAfter, err := addAssetAmount(totalRecharged, req.Amount)
	if err != nil {
		return fmt.Errorf("recharge: add total_recharged failed: %w", err)
	}

	// 2. UPDATE asset_account
	if _, err := tx.Exec(ctx,
		"UPDATE asset_accounts SET balance = $1, total_recharged = $2, updated_at = NOW() WHERE id = $3",
		balanceAfter, totalRechargedAfter, req.AccountId,
	); err != nil {
		return fmt.Errorf("recharge: update account %d failed: %w", req.AccountId, err)
	}

	// 3. INSERT asset_transaction
	relatedType := AssetRelatedRecharge
	if req.RelatedTyp != nil && *req.RelatedTyp != "" {
		relatedType = *req.RelatedTyp
	}
	var (
		relatedID  any
		operatorID any
		desc       any
	)
	if req.RelatedID != nil {
		relatedID = *req.RelatedID
	}
	if req.OperatorID != nil {
		operatorID = *req.OperatorID
	}
	if req.Description != nil {
		desc = *req.Description
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO asset_transactions
			(account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, NOW())`,
		req.AccountId, AssetTxTypeCredit, req.Amount, balanceBefore, balanceAfter,
		relatedType, relatedID, desc, operatorID,
	); err != nil {
		return fmt.Errorf("recharge: insert transaction failed: %w", err)
	}
	return nil
}

// AdminAdjustAssetAccount 管理员调账: 正数加款 / 负数扣款
// 自开事务；要和别的写入放进同一个事务时用 AdminAdjustAssetAccountInTx。
func (r *AssetRepoImpl) AdminAdjustAssetAccount(ctx context.Context, req *AdjustAggregateReq) bool {
	if err := validateAdjustReq(req); err != nil {
		hlog.CtxWarnf(ctx, "Adjust: %v", err)
		return false
	}
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		hlog.CtxErrorf(ctx, "Adjust: begin tx failed: %v", err)
		return false
	}
	defer func() { _ = tx.Rollback(ctx) }()

	if err := AdminAdjustAssetAccountInTx(ctx, tx, req); err != nil {
		if errors.Is(err, ErrAdjustInsufficient) {
			hlog.CtxWarnf(ctx, "Adjust: %v", err)
		} else {
			hlog.CtxErrorf(ctx, "Adjust: %v", err)
		}
		return false
	}
	if err := tx.Commit(ctx); err != nil {
		hlog.CtxErrorf(ctx, "Adjust: commit failed: %v", err)
		return false
	}
	return true
}

// ErrAdjustInsufficient 调账扣款后余额会变成负数。
var ErrAdjustInsufficient = errors.New("insufficient balance")

func validateAdjustReq(req *AdjustAggregateReq) error {
	if req == nil {
		return errors.New("nil req")
	}
	amt, err := parseAssetAmount(req.Amount)
	if err != nil {
		return fmt.Errorf("invalid amount %q: %w", req.Amount, err)
	}
	if amt.IsZero() {
		return fmt.Errorf("invalid amount %q: zero", req.Amount)
	}
	if req.OperatorID <= 0 {
		return errors.New("missing operator")
	}
	return nil
}

// AdminAdjustAssetAccountInTx 在调用方的事务里调账：锁账户行 → 改余额 → 写 asset_transactions
// 和 transaction_records。返回错误时由调用方回滚。
func AdminAdjustAssetAccountInTx(ctx context.Context, tx pgx.Tx, req *AdjustAggregateReq) error {
	if err := validateAdjustReq(req); err != nil {
		return err
	}

	var (
		balanceBefore string
		status        int16
		tenantID      int64
	)
	if err := tx.QueryRow(ctx,
		"SELECT balance, status, tenant_id FROM asset_accounts WHERE id = $1 FOR UPDATE",
		req.AccountId,
	).Scan(&balanceBefore, &status, &tenantID); err != nil {
		return fmt.Errorf("lock account %d failed: %w", req.AccountId, err)
	}

	// 取 decimal 形式一并判符号。原先写作 `balAfterF, _ := ParseFloat(balanceAfter)`，
	// 解析失败时值为 0，恰好通过 <0 检查并放行更新——把"算不出来"当成了"余额为零"。
	//
	// 这里的 err 分支在当前 schema 下不可达、也没有对应测试：req.Amount 上面已经
	// parseAssetAmount 过，balanceBefore 来自 numeric 列（Postgres 不会存进解析不了的值）。
	// 保留是因为 balanceBefore 属于本函数管不着的外部输入——列类型若被改宽、
	// 或换个不做校验的驱动，这里就是最后一道拦截。变异测试会报这行"存活"，是预期的。
	balanceAfter, balAfterDec, err := addAssetAmountDec(balanceBefore, req.Amount)
	if err != nil {
		return fmt.Errorf("add balance failed: %w", err)
	}
	// 扣款不能扣成负数。
	if balAfterDec.IsNegative() {
		return fmt.Errorf("%w: after=%s", ErrAdjustInsufficient, balanceAfter)
	}

	if _, err := tx.Exec(ctx,
		"UPDATE asset_accounts SET balance = $1, updated_at = NOW() WHERE id = $2",
		balanceAfter, req.AccountId,
	); err != nil {
		return fmt.Errorf("update account failed: %w", err)
	}

	// 描述拼接 reason + remark
	desc := req.Reason
	if req.Remark != nil && *req.Remark != "" {
		desc = desc + " | " + *req.Remark
	}

	if _, err := tx.Exec(ctx,
		`INSERT INTO asset_transactions
			(account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id, created_at)
			VALUES ($1, $2, $3, $4, $5, $6, NULL, $7, $8, NOW())`,
		req.AccountId, AssetTxTypeAdjust, req.Amount, balanceBefore, balanceAfter,
		AssetRelatedManual, desc, req.OperatorID,
	); err != nil {
		return fmt.Errorf("insert transaction failed: %w", err)
	}

	// 交易流水：调账此前只写 asset_transactions，管理端「交易流水」页（读
	// transaction_records）看不到任何一笔调账。符号按平台视角取反：
	// 给租户加余额等于平台赠予额度（负），扣款是平台收回（正）。
	if err := InsertTxRecord(ctx, tx, &TxRecord{
		TenantId:       tenantID,
		Type:           TxRecordTypeAdjust,
		Amount:         NegAmount(req.Amount),
		AssetAccountId: req.AccountId,
		RelatedType:    TxRelatedManual,
		Description:    "管理员调账: " + desc,
		OperatorId:     req.OperatorID,
	}); err != nil {
		return fmt.Errorf("insert transaction_record failed: %w", err)
	}
	return nil
}
