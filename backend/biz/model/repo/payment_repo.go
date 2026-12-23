// Payment 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"Printf/backend_template/pkg/currency"
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
	"github.com/shopspring/decimal"
)

// ============ 请求/响应类型 ============

// ListPaymentReq 用户端支付记录列表请求
type ListPaymentReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	TenantId  *int64  `db:"tenant_id" json:"tenant_id"`
	PayMethod *string `db:"pay_method" json:"pay_method"`
	Status    *int32  `db:"status" json:"status"`
	StartTime *string `db:"start_time" json:"start_time"`
	EndTime   *string `db:"end_time" json:"end_time"`
}

// ListPaymentResp 用户端支付记录列表响应
type ListPaymentResp struct {
	List  []entity.Payment `db:"list" json:"list"`
	Count int64            `db:"count" json:"count"`
}

// ListRefundReq 用户端退款记录列表请求
type ListRefundReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	TenantId  *int64  `db:"tenant_id" json:"tenant_id"`
	Status    *int32  `db:"status" json:"status"`
	RefundNo  *string `db:"refund_no" json:"refund_no"`
	StartTime *string `db:"start_time" json:"start_time"`
	EndTime   *string `db:"end_time" json:"end_time"`
}

// ListRefundResp 用户端退款记录列表响应
type ListRefundResp struct {
	List  []entity.Refund `db:"list" json:"list"`
	Count int64           `db:"count" json:"count"`
}

// ListTransactionRecordReq 用户端交易流水请求
type ListTransactionRecordReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	TenantId  *int64  `db:"tenant_id" json:"tenant_id"`
	Type      *string `db:"type" json:"type"`
	StartTime *string `db:"start_time" json:"start_time"`
	EndTime   *string `db:"end_time" json:"end_time"`
}

// ListTransactionRecordResp 用户端交易流水响应
type ListTransactionRecordResp struct {
	List  []entity.TransactionRecord `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// AdminListPaymentReq 管理端支付记录列表请求
type AdminListPaymentReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	TenantId  *int64  `db:"tenant_id" json:"tenant_id"`
	PaymentNo *string `db:"payment_no" json:"payment_no"`
	PayMethod *string `db:"pay_method" json:"pay_method"`
	Status    *int32  `db:"status" json:"status"`
	StartTime *string `db:"start_time" json:"start_time"`
	EndTime   *string `db:"end_time" json:"end_time"`
}

// AdminListPaymentResp 管理端支付记录列表响应
type AdminListPaymentResp struct {
	List  []entity.Payment `db:"list" json:"list"`
	Count int64            `db:"count" json:"count"`
}

// AdminListRefundReq 管理端退款列表请求
type AdminListRefundReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	TenantId  *int64  `db:"tenant_id" json:"tenant_id"`
	RefundNo  *string `db:"refund_no" json:"refund_no"`
	Status    *int32  `db:"status" json:"status"`
	StartTime *string `db:"start_time" json:"start_time"`
	EndTime   *string `db:"end_time" json:"end_time"`
}

// AdminListRefundResp 管理端退款列表响应
type AdminListRefundResp struct {
	List  []entity.Refund `db:"list" json:"list"`
	Count int64           `db:"count" json:"count"`
}

// AdminListTransactionRecordReq 管理端交易流水请求
type AdminListTransactionRecordReq struct {
	Page      int32   `db:"page" json:"page"`
	Limit     int32   `db:"limit" json:"limit"`
	TenantId  *int64  `db:"tenant_id" json:"tenant_id"`
	Type      *string `db:"type" json:"type"`
	StartTime *string `db:"start_time" json:"start_time"`
	EndTime   *string `db:"end_time" json:"end_time"`
}

// AdminListTransactionRecordResp 管理端交易流水响应
type AdminListTransactionRecordResp struct {
	List  []entity.TransactionRecord `db:"list" json:"list"`
	Count int64                      `db:"count" json:"count"`
}

// CreateRefundReq 创建退款申请参数
type CreateRefundReq struct {
	TenantId     int64
	PaymentId    int64
	RefundAmount string
	Reason       string
	RefundMethod string

	// 下面三项只给后台「退回多收的钱」用（2.6.3.1，payment_service.RefundDuplicatePayment），客户申请时都是零值。
	//
	// OnlyUnapplied：只退记成「没算进订单」的收款（extra.duplicate_reason 非空），这张单不能有在退的退款单（待审 / 已批准 /
	// 处理中），而且还有没退的钱；金额固定是可退余额（整张支付单减去已完成的退款，客户先部分退过也能退剩下的，第四轮复核 四-P2-2），
	// RefundAmount 不看。外币收款（IsForeignPayment）只能退到余额（RefundMethod 必须是 balance，既-1 止血）。
	// 都在锁住支付单以后判断，两个管理员同时点只建一张。
	OnlyUnapplied bool
	// AdminID 代客户发起的管理员，记进 refunds.extra.initiated_by_admin。
	AdminID int64
	// AfterInsert 退款单插进去以后、同一个事务里再做的事（写审计）；返回 error 整个撤回。
	AfterInsert func(ctx context.Context, tx pgx.Tx, refund *entity.Refund, paymentNo string) error
}

// PaymentRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type PaymentRepo interface {
	PaymentRepoBase // 嵌入 payment_repo.gen.go 中自动生成的 CRUD 方法

	// ---- 用户端 ----
	ListPayment(ctx context.Context, req *ListPaymentReq) *ListPaymentResp
	ListRefund(ctx context.Context, req *ListRefundReq) *ListRefundResp
	ListTransactionRecord(ctx context.Context, req *ListTransactionRecordReq) *ListTransactionRecordResp
	CreateRefund(ctx context.Context, req *CreateRefundReq) (*entity.Refund, int)

	// ---- 管理端 ----
	AdminListPayment(ctx context.Context, req *AdminListPaymentReq) *AdminListPaymentResp
	AdminGetPayment(ctx context.Context, id int64) *entity.Payment
	AdminListRefund(ctx context.Context, req *AdminListRefundReq) *AdminListRefundResp
	AdminGetRefund(ctx context.Context, id int64) *entity.Refund
	AdminApproveRefund(ctx context.Context, id int64, operatorId int64, remark string) int
	AdminRejectRefund(ctx context.Context, id int64, operatorId int64, rejectReason string) int
	AdminListTransactionRecord(ctx context.Context, req *AdminListTransactionRecordReq) *AdminListTransactionRecordResp
}

// NewPaymentRepo 返回默认的仓储实现
// 实现来自 payment_repo.gen.go
func NewPaymentRepo() PaymentRepo {
	return &PaymentRepoImpl{}
}

// 验证 PaymentRepoImpl 实现了 PaymentRepo 接口
var _ PaymentRepo = (*PaymentRepoImpl)(nil)

// 退款状态枚举（refunds.status）
//
//	0 待审核 / 1 已批准 / 2 处理中 / 3 已完成 / 4 已拒绝
const (
	refundStatusPending    int16 = 0
	refundStatusApproved   int16 = 1
	refundStatusProcessing int16 = 2
	refundStatusSuccess    int16 = 3
	refundStatusRejected   int16 = 4
)

// payments.type / payments.payment_method 里参与退款去向判定的取值。
// payByBalance 写的是 payment_method='balance' + payment_gateway='internal'，
// 两者都当作"没有外部渠道、只能退回资产账户"。
const (
	paymentTypeRecharge  = "recharge"
	payMethodBalance     = "balance"
	payMethodInternal    = "internal"
	refundMethodBalance  = "balance"
	refundMethodOriginal = "original"
)

// IsForeignPayment 这张支付单是不是外币收款：渠道实收币种不是本位币，或渠道实收金额（foreign_amount）和本位币记账额对不上。
// 本位币收款下单时 foreign_amount 就记成和 amount 一样（order_service.insertPayment），不算外币。
// 用在后台「退回多收的钱」：外币收款原路退回时交给渠道的是本位币金额（AdminApproveRefund），会少退，只许退到余额。
func IsForeignPayment(payCurrency, foreignAmount, amount string) bool {
	if c := strings.TrimSpace(payCurrency); c != "" && !currency.IsBase(c) {
		return true
	}
	if strings.TrimSpace(foreignAmount) == "" {
		return false
	}
	fa, err1 := decimal.NewFromString(strings.TrimSpace(foreignAmount))
	am, err2 := decimal.NewFromString(strings.TrimSpace(amount))
	return err1 == nil && err2 == nil && !fa.Equal(am)
}

// refundToBalance 判断这笔退款是否应该退回租户的资产账户。
//
// payType/payMethod 取自原支付单，refundMethod 取自 refunds.remark
// （CreateRefund 把退款方式写在那一列，默认 "original"）。
//
// 原实现是 strings.Contains(strings.ToLower(rmk+remark), "balance") —— 拿
// 退款方式和**管理员的审批备注**拼起来做子串匹配。于是余额支付的订单按
// "original" 退款时字符串里没有 "balance"，余额一分钱都不退，可 refunds.status
// 已置完成、transaction_records 已记一条 -amount：账面显示退成功，钱还在平台
// 手里。反过来管理员备注里随手写到 "balance" 又会凭空往余额里打一笔。
//
// 规则：
//   - 余额/内部支付没有外部渠道可原路退回，只能退到资产账户；
//   - 支付宝/微信由调用方的插件 Refund 原路退回，USDT/线下由财务按退款单手工打款；
//   - 充值单的退款是把充进来的钱退出去，由「充值退款扣减」分支处理，
//     再往余额里加一遍就是凭空生钱，所以一律不走这里。
func refundToBalance(payType, payMethod, refundMethod string) bool {
	if payType == paymentTypeRecharge {
		return false
	}
	if strings.EqualFold(strings.TrimSpace(refundMethod), refundMethodBalance) {
		return true
	}
	return payMethod == payMethodBalance || payMethod == payMethodInternal
}

// defaultRefundMethod 没指定退款方式时怎么退：渠道不会自动打款的（对公转账、USDT、易支付……）退到余额，
// 其余原路退回。充值单除外：充进来的钱本来就在余额里，退款只能是退出去。
func defaultRefundMethod(payType, payMethod string) string {
	if RefundNeedsManualPayout(payType, payMethod, refundMethodOriginal) && payType != paymentTypeRecharge {
		return refundMethodBalance
	}
	return refundMethodOriginal
}

// RefundNeedsManualPayout 按这个方式退，是不是要管理员自己把钱打给客户（渠道没有退款接口，系统只登记）。
func RefundNeedsManualPayout(payType, payMethod, refundMethod string) bool {
	return !refundToBalance(payType, payMethod, refundMethod) && globals.PaymentRefundIsManual(payMethod)
}

// refundMethodOf 这张退款单客户选的退款方式：先读 extra.refund_method（申请时另存的，审批 / 驳回不会动它），
// 没有（这个字段上线之前的老退款单）再退回读 remark——老单在审批之前 remark 里存的就是退款方式。
// 判断规则不变，只是换了个不会被覆盖的地方读。
func refundMethodOf(extraMethod, remark string) string {
	if m := strings.TrimSpace(extraMethod); m != "" {
		return m
	}
	return remark
}

// 支付状态枚举（payments.status）
//
//	0 待支付 / 1 成功 / 2 失败 / 3 已关闭 / 4 已退款（全额退完）
const (
	paymentStatusPending int16 = 0
	paymentStatusSuccess int16 = 1
	paymentStatusFailed  int16 = 2
	paymentStatusClosed  int16 = 3
	// paymentStatusRefunded 4 已退款：该支付单的成功退款累计 >= 支付金额时置上。
	// 部分退款不改状态（仍是"已支付"，退款金额看退款单）；置上之后再申请退款会被
	// errInvalidPaymentStatus 拦住，天然防止超退。
	paymentStatusRefunded int16 = 4
)

// 简易状态码（与 pkg/code/payment.go 数值保持同步以避免循环导入）
const (
	repoCodeSuccess                = 10000
	repoCodePaymentNotFound        = 60804
	repoCodePaymentInvalidStatus   = 60806
	repoCodeRefundCreateFailed     = 60831
	repoCodeRefundNotFound         = 60834
	repoCodeRefundInvalidStatus    = 60836
	repoCodeRefundAlreadyProcessed = 60838
	repoCodeRefundAmountExceeded   = 60839
	repoCodeRefundAmountInvalid    = 60840
	repoCodeRefundApproveFailed    = 60841
	repoCodeRefundRejectFailed     = 60842
	repoCodeRefundOrderPending     = 60844
	repoCodeRefundAlreadyExists    = 60835 // 后台「退回多收的钱」：这张单已经在退或已退
	repoCodeRefundNotUnapplied     = 60845 // 后台「退回多收的钱」：这张单不是记成「没算进订单」的收款
	repoCodeRefundForeignOriginal  = 60846 // 后台「退回多收的钱」：外币收款不能原路退回

	repoCodeRefundInstanceTransferred = 60848 // 订单的机器已经过户给别的客户
)

// ============ 用户端方法 ============

// ListPayment 用户端分页查询支付记录（强制按 tenant_id 过滤）
func (r *PaymentRepoImpl) ListPayment(ctx context.Context, req *ListPaymentReq) *ListPaymentResp {
	sb := pgq.Select("*").From("payments")
	countSb := pgq.Select("COUNT(*)").From("payments")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.PayMethod != nil && *req.PayMethod != "" {
		sb = sb.Where(pgq.Expr("payment_method = ?", *req.PayMethod))
		countSb = countSb.Where(pgq.Expr("payment_method = ?", *req.PayMethod))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	sb, countSb = applyTimeRange(sb, countSb, req.StartTime, req.EndTime)

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListPaymentResp{List: []entity.Payment{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListPaymentResp{List: []entity.Payment{}, Count: 0}
	}

	page, limit := normalizePage(req.Page, req.Limit)
	// 用 int64 算：page/limit 都是 int32，(page-1)*limit 在 int32 里可能溢出成负数，
	// 转 uint64 之后是一个天文数字的 OFFSET。ClampPage 已经卡住上界，这里再稳一道。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Payment](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListPaymentResp{List: []entity.Payment{}, Count: total}
	}
	return &ListPaymentResp{List: list, Count: total}
}

// ListRefund 用户端分页查询退款记录（强制按 tenant_id 过滤）
func (r *PaymentRepoImpl) ListRefund(ctx context.Context, req *ListRefundReq) *ListRefundResp {
	sb := pgq.Select("*").From("refunds")
	countSb := pgq.Select("COUNT(*)").From("refunds")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.RefundNo != nil && *req.RefundNo != "" {
		sb = sb.Where(pgq.Expr("refund_no = ?", *req.RefundNo))
		countSb = countSb.Where(pgq.Expr("refund_no = ?", *req.RefundNo))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	sb, countSb = applyTimeRange(sb, countSb, req.StartTime, req.EndTime)

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListRefundResp{List: []entity.Refund{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListRefundResp{List: []entity.Refund{}, Count: 0}
	}

	page, limit := normalizePage(req.Page, req.Limit)
	// 用 int64 算：page/limit 都是 int32，(page-1)*limit 在 int32 里可能溢出成负数，
	// 转 uint64 之后是一个天文数字的 OFFSET。ClampPage 已经卡住上界，这里再稳一道。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Refund](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListRefundResp{List: []entity.Refund{}, Count: total}
	}
	return &ListRefundResp{List: list, Count: total}
}

// ListTransactionRecord 用户端分页查询交易流水（强制按 tenant_id 过滤）
func (r *PaymentRepoImpl) ListTransactionRecord(ctx context.Context, req *ListTransactionRecordReq) *ListTransactionRecordResp {
	sb := pgq.Select("*").From("transaction_records")
	countSb := pgq.Select("COUNT(*)").From("transaction_records")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type = ?", *req.Type))
		countSb = countSb.Where(pgq.Expr("type = ?", *req.Type))
	}

	sb, countSb = applyTimeRange(sb, countSb, req.StartTime, req.EndTime)

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &ListTransactionRecordResp{List: []entity.TransactionRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &ListTransactionRecordResp{List: []entity.TransactionRecord{}, Count: 0}
	}

	page, limit := normalizePage(req.Page, req.Limit)
	// 用 int64 算：page/limit 都是 int32，(page-1)*limit 在 int32 里可能溢出成负数，
	// 转 uint64 之后是一个天文数字的 OFFSET。ClampPage 已经卡住上界，这里再稳一道。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.TransactionRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &ListTransactionRecordResp{List: []entity.TransactionRecord{}, Count: total}
	}
	return &ListTransactionRecordResp{List: list, Count: total}
}

// CreateRefund 在事务内创建退款申请：
//  1. 校验原支付单存在且状态=success
//  2. 校验退款金额 <= 已支付金额 - 已退款金额
//  3. 插入 refund 记录(status=pending)
//  4. 同步插入 transaction_record(type=refund) 作为待审计的退款申请流水
//
// 返回 (退款记录, code)，code != Success 时表示业务校验失败。
func (r *PaymentRepoImpl) CreateRefund(ctx context.Context, req *CreateRefundReq) (*entity.Refund, int) {
	if req == nil || req.PaymentId <= 0 {
		return nil, repoCodePaymentNotFound
	}

	var refundAmount decimal.Decimal
	if !req.OnlyUnapplied {
		amt, err := parseAmount(req.RefundAmount)
		if err != nil || !amt.IsPositive() {
			return nil, repoCodeRefundAmountInvalid
		}
		refundAmount = amt
	}

	var payment entity.Payment
	var alreadyRefunded decimal.Decimal
	var paidAmount decimal.Decimal

	// 1) 在一个事务内完成校验和插入，防止并发重复退款超额。
	var refund entity.Refund
	txErr := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		// 1.a 加锁查询支付单（避免与并发 CreateRefund 竞态）
		row := tx.QueryRow(ctx,
			`SELECT id, tenant_id, payment_no, type, amount, payment_method, status, paid_at,
			        COALESCE(related_type, ''), COALESCE(related_id, 0), COALESCE(extra, '{}'::jsonb) ? 'duplicate_of',
			        COALESCE(extra->>'duplicate_reason', '') <> '', COALESCE(currency, ''), COALESCE(foreign_amount::numeric::text, '')
			 FROM payments WHERE id = $1 FOR UPDATE`, req.PaymentId)

		var (
			paidAt        *time.Time
			paymentMethod string
			amountStr     string
			paymentNo     string
			payType       string
			relatedType   string
			relatedID     int64
			tenantId      int64
			id            int64
			status        int16
			unapplied     bool
			hasDupReason  bool
			payCurrency   string
			foreignAmount string
		)
		if err := row.Scan(&id, &tenantId, &paymentNo, &payType, &amountStr, &paymentMethod, &status, &paidAt, &relatedType, &relatedID, &unapplied, &hasDupReason, &payCurrency, &foreignAmount); err != nil {
			return fmt.Errorf("payment not found: %w", err)
		}
		payment.Id = id
		payment.TenantId = tenantId
		payment.PaymentNo = paymentNo
		payment.Type = payType
		payment.Amount = amountStr
		payment.PaymentMethod = paymentMethod
		payment.Status = status

		var unappliedDone decimal.Decimal // OnlyUnapplied：这张单已完成的退款合计
		if req.OnlyUnapplied {
			// 后台「退回多收的钱」：先看是不是多收的钱，再看是不是有在退的 / 已退完（这两种要回不同的码给管理员）
			if !hasDupReason {
				return errRefundNotUnapplied
			}
			var (
				inflight bool
				doneStr  string
			)
			if err := tx.QueryRow(ctx, `
				SELECT EXISTS (SELECT 1 FROM refunds WHERE payment_id = $1 AND status IN (0, 1, 2)),
				       COALESCE((SELECT SUM(amount) FROM refunds WHERE payment_id = $1 AND status = $2), 0)::text`,
				req.PaymentId, refundStatusSuccess).Scan(&inflight, &doneStr); err != nil {
				return fmt.Errorf("query open refunds: %w", err)
			}
			if inflight || status == paymentStatusRefunded {
				return errRefundOpenExists
			}
			done, err := parseAmount(doneStr)
			if err != nil {
				return fmt.Errorf("invalid refunded amount: %w", err)
			}
			unappliedDone = done
		}
		if status != paymentStatusSuccess {
			return errInvalidPaymentStatus
		}
		if req.TenantId > 0 && tenantId != req.TenantId {
			return errInvalidPaymentStatus
		}
		// 所属订单还在待支付（组合支付先抵扣的余额部分就是这种支付单）：
		// 这笔钱会随订单取消/超时原路退回，这里再退一次就是重复退款。
		// 标了 duplicate_of 的（收到了、没算进订单，2.6.3.1 复核 P0-1）除外：它不会随订单退回，只能在这里退。
		if relatedType == "order" && relatedID > 0 && !unapplied {
			var orderStatus int16
			if err := tx.QueryRow(ctx, `SELECT status FROM orders WHERE id = $1`, relatedID).Scan(&orderStatus); err == nil && orderStatus == 0 {
				return errRefundOrderPending
			}
			if req.TenantId > 0 { // 客户自己申请的；系统自动退款（订单里别的部分没办成）不看这条
				transferred, err := orderInstanceTransferred(ctx, tx, relatedID, tenantId)
				if err != nil {
					return fmt.Errorf("check transferred instance: %w", err)
				}
				if transferred {
					return errRefundInstanceTransferred
				}
			}
		}

		paid, err := parseAmount(amountStr)
		if err != nil {
			return fmt.Errorf("invalid payment amount: %w", err)
		}
		paidAmount = paid
		if req.RefundMethod == "" {
			req.RefundMethod = defaultRefundMethod(payType, paymentMethod)
		}
		if req.OnlyUnapplied {
			// 可退余额（整张支付单减已完成的退款），不让管理员填；退完了回「已退」
			refundAmount = paid.Sub(unappliedDone)
			if !refundAmount.IsPositive() {
				return errRefundOpenExists
			}
			req.RefundAmount = refundAmount.StringFixed(2)
			// 外币收款原路退回时交给渠道的是本位币金额，会少退（第四轮复核 既-1，原路退外币另立项修）：这个按钮只许退到余额
			if req.RefundMethod != refundMethodBalance && IsForeignPayment(payCurrency, foreignAmount, amountStr) {
				return errRefundForeignOriginal
			}
		}

		// 1.b 汇总该支付单已存在退款金额（剔除被驳回的）
		if err := tx.QueryRow(ctx,
			`SELECT COALESCE(SUM(amount), 0)::text FROM refunds
			 WHERE payment_id = $1 AND status <> $2`, req.PaymentId, refundStatusRejected).
			Scan(&amountStr); err != nil {
			return fmt.Errorf("query refund sum: %w", err)
		}
		already, err := parseAmount(amountStr)
		if err != nil {
			return fmt.Errorf("invalid refunded amount: %w", err)
		}
		alreadyRefunded = already
		if refundAmount.Add(alreadyRefunded).GreaterThan(paidAmount) {
			return errRefundAmountExceeded
		}

		// 2) 插入 refund 记录
		refundNo := generateRefundNo()
		ib := pgq.Insert("refunds").Columns(
			"tenant_id", "refund_no", "payment_id", "amount", "reason", "status", "remark",
		).Values(
			tenantId, refundNo, req.PaymentId, req.RefundAmount, req.Reason, refundStatusPending, sqlNullText(req.RefundMethod),
		).Returning("id, tenant_id, refund_no, payment_id, amount, reason, status, remark")
		sqlStr, args, sqlErr := ib.SQL()
		if sqlErr != nil {
			return sqlErr
		}
		if err := tx.QueryRow(ctx, sqlStr, args...).Scan(
			&refund.Id, &refund.TenantId, &refund.RefundNo, &refund.PaymentId, &refund.Amount,
			&refund.Reason, &refund.Status, &refund.Remark,
		); err != nil {
			return fmt.Errorf("insert refund: %w", err)
		}
		// 退款方式另存一份在 extra.refund_method：remark 会在审批 / 驳回时被管理员的备注覆盖，
		// 覆盖之后就查不到客户当初选的方式了。审批判断去向时先读这里（见 refundMethodOf）。
		if req.RefundMethod != "" {
			if _, err := tx.Exec(ctx, `
				UPDATE refunds SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('refund_method', $2::text)
				 WHERE id = $1`, refund.Id, req.RefundMethod); err != nil {
				return fmt.Errorf("save refund method: %w", err)
			}
		}
		if req.AdminID > 0 {
			// 管理员代客户发起（后台「退回多收的钱」）：记下是谁，退款列表 / 审批详情都能看出来不是客户自己申请的
			if _, err := tx.Exec(ctx, `
				UPDATE refunds SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object('initiated_by_admin', $2::bigint, 'initiated_for', 'duplicate')
				 WHERE id = $1`, refund.Id, req.AdminID); err != nil {
				return fmt.Errorf("save refund initiator: %w", err)
			}
		}
		if req.AfterInsert != nil {
			if err := req.AfterInsert(ctx, tx, &refund, paymentNo); err != nil {
				return fmt.Errorf("after insert refund: %w", err)
			}
		}

		// 这里**不写** transaction_records：退款申请只是待审批的意向，钱还没动。
		// 申请时写一条、AdminApproveRefund 完成时再写一条，两条都是 -amount，
		// 按 type 汇总就翻倍（一笔 20 元退款显示成退了 40）；
		// 而且被驳回的申请会永久留下一条虚假的退款流水。
		// 交易流水只登记已经真实发生的资金变动，退款流水统一在审批通过时写。
		return nil
	})

	if txErr != nil {
		switch txErr {
		case errInvalidPaymentStatus:
			return nil, repoCodePaymentInvalidStatus
		case errRefundAmountExceeded:
			return nil, repoCodeRefundAmountExceeded
		case errRefundOrderPending:
			return nil, repoCodeRefundOrderPending
		case errRefundInstanceTransferred:
			return nil, repoCodeRefundInstanceTransferred
		case errRefundNotUnapplied:
			return nil, repoCodeRefundNotUnapplied
		case errRefundOpenExists:
			return nil, repoCodeRefundAlreadyExists
		case errRefundForeignOriginal:
			return nil, repoCodeRefundForeignOriginal
		}
		// 找不到 payment / 其他 DB 错误
		if strings.Contains(txErr.Error(), "payment not found") {
			return nil, repoCodePaymentNotFound
		}
		return nil, repoCodeRefundCreateFailed
	}

	return &refund, repoCodeSuccess
}

// ============ 管理端方法 ============

// orderInstanceTransferred 这张订单的机器里有没有已经不在 tenantID 名下的（过户走了）。
// FOR SHARE：和正在生效的过户错开——过户那边先锁机器再查有没有在审的退款（transfer_service.eligibility），两边总有一边看得到另一边。
func orderInstanceTransferred(ctx context.Context, tx pgx.Tx, orderID, tenantID int64) (bool, error) {
	rows, err := tx.Query(ctx, `
		SELECT si.tenant_id FROM service_instances si
		 WHERE si.id IN (SELECT service_instance_id FROM order_items WHERE order_id = $1) AND si.deleted_at IS NULL
		 ORDER BY si.id FOR SHARE`, orderID)
	if err != nil {
		return false, err
	}
	owners, err := pgx.CollectRows(rows, pgx.RowTo[int64])
	if err != nil {
		return false, err
	}
	for _, o := range owners {
		if o != tenantID {
			return true, nil
		}
	}
	return false, nil
}

// AdminListPayment 管理端支付记录列表
func (r *PaymentRepoImpl) AdminListPayment(ctx context.Context, req *AdminListPaymentReq) *AdminListPaymentResp {
	sb := pgq.Select("*").From("payments")
	countSb := pgq.Select("COUNT(*)").From("payments")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.PaymentNo != nil && *req.PaymentNo != "" {
		sb = sb.Where(pgq.Expr("payment_no = ?", *req.PaymentNo))
		countSb = countSb.Where(pgq.Expr("payment_no = ?", *req.PaymentNo))
	}
	if req.PayMethod != nil && *req.PayMethod != "" {
		sb = sb.Where(pgq.Expr("payment_method = ?", *req.PayMethod))
		countSb = countSb.Where(pgq.Expr("payment_method = ?", *req.PayMethod))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	sb, countSb = applyTimeRange(sb, countSb, req.StartTime, req.EndTime)

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AdminListPaymentResp{List: []entity.Payment{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &AdminListPaymentResp{List: []entity.Payment{}, Count: 0}
	}

	page, limit := normalizePage(req.Page, req.Limit)
	// 用 int64 算：page/limit 都是 int32，(page-1)*limit 在 int32 里可能溢出成负数，
	// 转 uint64 之后是一个天文数字的 OFFSET。ClampPage 已经卡住上界，这里再稳一道。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Payment](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AdminListPaymentResp{List: []entity.Payment{}, Count: total}
	}
	return &AdminListPaymentResp{List: list, Count: total}
}

// AdminGetPayment 管理端获取支付详情
func (r *PaymentRepoImpl) AdminGetPayment(ctx context.Context, id int64) *entity.Payment {
	return r.FindByID(ctx, id)
}

// AdminListRefund 管理端退款列表
func (r *PaymentRepoImpl) AdminListRefund(ctx context.Context, req *AdminListRefundReq) *AdminListRefundResp {
	sb := pgq.Select("*").From("refunds")
	countSb := pgq.Select("COUNT(*)").From("refunds")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.RefundNo != nil && *req.RefundNo != "" {
		sb = sb.Where(pgq.Expr("refund_no = ?", *req.RefundNo))
		countSb = countSb.Where(pgq.Expr("refund_no = ?", *req.RefundNo))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	}

	sb, countSb = applyTimeRange(sb, countSb, req.StartTime, req.EndTime)

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AdminListRefundResp{List: []entity.Refund{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &AdminListRefundResp{List: []entity.Refund{}, Count: 0}
	}

	page, limit := normalizePage(req.Page, req.Limit)
	// 用 int64 算：page/limit 都是 int32，(page-1)*limit 在 int32 里可能溢出成负数，
	// 转 uint64 之后是一个天文数字的 OFFSET。ClampPage 已经卡住上界，这里再稳一道。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Refund](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AdminListRefundResp{List: []entity.Refund{}, Count: total}
	}
	return &AdminListRefundResp{List: list, Count: total}
}

// AdminGetRefund 管理端获取退款详情
func (r *PaymentRepoImpl) AdminGetRefund(ctx context.Context, id int64) *entity.Refund {
	sb := pgq.Select("*").From("refunds").Where(pgq.Expr("id = ?", id))
	result, ok := postgres.Get[entity.Refund](globals.DB.Pool, ctx, sb)
	if !ok {
		return nil
	}
	return result
}

// AdminApproveRefund 管理端审批通过退款（status: pending → success）
//
// 流程（事务）：
//  1. SELECT FOR UPDATE 退款记录（仅允许 pending/approved/processing 状态）
//  2. 按去向执行退款：退回资产账户，或经支付插件调真实网关原路退回
//     （插件失败会让整个事务回滚，不会出现「退款单已完成、钱没退出去」）
//  3. UPDATE refund.status = success, approved_by/approved_at/completed_at
//  4. 若 refund 备注/扩展指明 refund_to=balance：找到/创建租户 cash 资产账户，
//     增加 balance 并写入 asset_transaction(type=credit,related_type=refund)
func (r *PaymentRepoImpl) AdminApproveRefund(ctx context.Context, id int64, operatorId int64, remark string) int {
	if id <= 0 {
		return repoCodeRefundNotFound
	}

	txErr := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		var (
			tenantId  int64
			paymentId int64
			amountStr string
			status    int16
			refundNo  string
			rmk       string
			extMethod string
		)
		err := tx.QueryRow(ctx,
			`SELECT id, tenant_id, refund_no, payment_id, amount, status, COALESCE(remark, ''),
			        COALESCE(extra->>'refund_method', '')
			 FROM refunds WHERE id = $1 FOR UPDATE`, id).Scan(
			&id, &tenantId, &refundNo, &paymentId, &amountStr, &status, &rmk, &extMethod)
		if err != nil {
			return fmt.Errorf("refund not found: %w", err)
		}

		// 已完成/已拒绝则视为已处理
		if status == refundStatusSuccess || status == refundStatusRejected {
			return errRefundAlreadyProcessed
		}
		if status != refundStatusPending && status != refundStatusApproved && status != refundStatusProcessing {
			return errRefundInvalidStatus
		}

		now := time.Now()

		// 原支付单为支付宝/微信时走真实网关退款；余额/内部支付无需网关。
		// related_type/related_id 用于余额支付退款时按原扣款账户原路退回。
		var payNo, payMethod, payTotal, payType, payRelType string
		var payRelID int64
		if err := tx.QueryRow(ctx,
			`SELECT payment_no, payment_method, amount::numeric::text, type,
			        COALESCE(related_type,''), COALESCE(related_id,0)
			 FROM payments WHERE id = $1`, paymentId).
			Scan(&payNo, &payMethod, &payTotal, &payType, &payRelType, &payRelID); err != nil {
			return fmt.Errorf("original payment not found: %w", err)
		}

		// 充值单退款：入账过的余额必须同步扣减，否则用户拿回钱、平台余额还在（双重资金）。
		// 余额不足时拒绝审批（已被消费掉）。
		// 原来只判 alipay/wechat，漏了 USDT 与线下对公 —— 这两个渠道的退款同样真的会
		// 出款（插件只登记退款单、由财务按单手工打款），漏掉扣减就是白送一笔。
		if payType == paymentTypeRecharge {
			var acctID int64
			var balStr string
			if err := tx.QueryRow(ctx,
				`SELECT id, balance::text FROM asset_accounts
				 WHERE tenant_id = $1 AND type = 'cash' ORDER BY priority ASC, id ASC LIMIT 1 FOR UPDATE`, tenantId).
				Scan(&acctID, &balStr); err != nil {
				return fmt.Errorf("cash account not found for recharge refund: %w", err)
			}
			bal, _ := parseAmount(balStr)
			refundAmt, _ := parseAmount(amountStr)
			if bal.LessThan(refundAmt) {
				return errors.New("balance insufficient for recharge refund")
			}
			after := money.Format4(bal.Sub(refundAmt))
			if _, err := tx.Exec(ctx,
				`UPDATE asset_accounts SET balance = $1::numeric,
				    total_recharged = GREATEST(total_recharged - $2::numeric, 0), updated_at = NOW()
				 WHERE id = $3`, after, amountStr, acctID); err != nil {
				return fmt.Errorf("deduct recharge balance: %w", err)
			}
			if _, err := tx.Exec(ctx,
				`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after, related_type, related_id, description, operator_id)
				 VALUES ($1, 'debit', $2::numeric, $3::numeric, $4::numeric, 'refund', $5, $6, $7)`,
				acctID, "-"+amountStr, balStr, after, id,
				fmt.Sprintf("充值退款扣减 refund_no=%s", refundNo), nullableInt64(operatorId)); err != nil {
				return fmt.Errorf("insert refund deduct transaction: %w", err)
			}
		}
		// 退款去向是二选一：退回资产账户 或 走网关原路退回。
		// 此前两条路径不互斥——支付宝支付 + refund_method="balance" 会先网关原路退、
		// 又往余额加一笔，等于双倍退款。这里先定去向，网关退款仅在「不退余额」时执行。
		toBalance := refundToBalance(payType, payMethod, refundMethodOf(extMethod, rmk))

		reason := remark
		if reason == "" {
			reason = "refund " + refundNo
		}
		gatewayRefundID := "INTERNAL_" + refundNo
		// 网关退款走支付插件（余额/内部支付无 payMethod 匹配，保持 INTERNAL_ 标记）
		manualPayout := !toBalance && globals.PaymentRefundIsManual(payMethod)
		if manualPayout {
			// 渠道没有退款接口：只登记，钱要管理员自己打。渠道退款号带渠道名前缀，对账时按前缀筛；
			// extra.manual_payout 给接口、页面和运营提醒认（见 payment_service 的 refund_notice.go）
			gatewayRefundID = payMethod + "-" + refundNo
			hlog.CtxWarnf(ctx, "[MANUAL-REFUND] %s 渠道不会自动打款，退款单 %s（原交易 %s，金额 %s）只登记，要管理员自己打款",
				payMethod, refundNo, payNo, amountStr)
		} else if !toBalance {
			pp, ok := globals.PaymentPluginForSettle(payMethod)
			if !ok {
				// 原支付走的是网关，但对应插件现在停用或没配 —— 这时若静默跳过，
				// 退款单会被标成"已完成"，可实际上一分钱都没退出去，
				// 而客户那边等着到账。宁可让审批失败，让运营先去把插件恢复。
				return fmt.Errorf(
					"退款需要经 %q 渠道原路退回，但该支付插件当前不可用（未启用或未配置）；"+
						"请先恢复该插件再审批，或让客户改为退回账户余额", payMethod)
			}
			rid, err := pp.Refund(ctx, plugin.RefundRequest{
				OutTradeNo:  payNo,
				RefundNo:    refundNo,
				Amount:      money.Normalize(amountStr),
				TotalAmount: money.Normalize(payTotal),
				Reason:      reason,
			})
			if err != nil {
				return fmt.Errorf("%s gateway refund failed: %w", payMethod, err)
			}
			gatewayRefundID = rid
		}

		// UPDATE refund
		ub := pgq.Update("refunds").
			Set("status", refundStatusSuccess).
			Set("gateway_refund_id", gatewayRefundID).
			Set("approved_by", nullableInt64(operatorId)).
			Set("approved_at", now).
			Set("completed_at", now).
			Set("updated_at", pgq.Expr("NOW()")).
			Where(pgq.Expr("id = ?", id))
		if remark != "" {
			ub = ub.Set("remark", remark)
		}
		if manualPayout {
			ub = ub.Set("extra", pgq.Expr(`COALESCE(extra, '{}'::jsonb) || '{"manual_payout": true}'::jsonb`))
		}
		sqlStr, args, sqlErr := ub.SQL()
		if sqlErr != nil {
			return sqlErr
		}
		if _, err := tx.Exec(ctx, sqlStr, args...); err != nil {
			return fmt.Errorf("update refund: %w", err)
		}

		// 退款的唯一一条交易流水：钱确实退出去了才记（申请态不记，见 CreateRefund）
		if err := InsertTxRecord(ctx, tx, &TxRecord{
			TenantId:    tenantId,
			Type:        TxRecordTypeRefund,
			Amount:      NegAmount(amountStr), // 平台出款为负
			PaymentId:   paymentId,
			RelatedType: TxRelatedRefund,
			RelatedId:   id,
			Description: fmt.Sprintf("退款完成: refund_no=%s", refundNo),
			OperatorId:  operatorId,
		}); err != nil {
			return fmt.Errorf("insert tr_refund_completed: %w", err)
		}

		// 全额退完 → 支付单标"已退款"。累计口径：同一支付单下所有已完成退款之和
		// （本条已在上面置成功，算在内）。用 numeric 比较，不在 Go 里算浮点。
		if _, err := tx.Exec(ctx,
			`UPDATE payments SET status = $1, updated_at = NOW()
			  WHERE id = $2 AND status = $3
			    AND (SELECT COALESCE(SUM(amount), 0) FROM refunds WHERE payment_id = $2 AND status = $4) >= amount`,
			paymentStatusRefunded, paymentId, paymentStatusSuccess, refundStatusSuccess); err != nil {
			return fmt.Errorf("mark payment refunded: %w", err)
		}

		if toBalance {
			// 余额/内部支付：按原始扣款账户原路退回，保住 gift/credit/cash 区分。
			// 否则一律退到 cash，会把平台赠送金(gift)/授信(credit)洗成可提现现金——
			// 即使已堵掉「直接提现 gift」，「gift→下单→退款→cash→提现」这条链仍成立。
			// 订单支付与**账单支付**都要走原路退回。此前这里只认 order，
			// 而 PayInvoice 写的 payments.related_type 是 'invoice'
			// （billing_aggregate_repo）——账单支付的退款于是落进下面的 cash 分支。
			// 那就把「赠送余额 → 付账单 → 退款」变成了一条完整的洗现金链路：
			// gift 扣出去、cash 退回来，再走提现就是真金白银。
			if (payMethod == payMethodBalance || payMethod == payMethodInternal) &&
				(payRelType == string(TxRelatedOrder) || payRelType == string(TxRelatedInvoice)) && payRelID > 0 {
				unsure, err := refundToOriginalAccounts(ctx, tx, balanceRefund{
					tenantID: tenantId, relType: payRelType, relID: payRelID, paymentID: paymentId, paymentNo: payNo, paymentAmt: payTotal,
					amount: amountStr, refundID: id, refundNo: refundNo, operatorID: operatorId})
				if err != nil {
					return err
				}
				if unsure { // 退到了哪里、为什么，由 payment_service 提示管理员（refund_notice.go）
					if _, err := tx.Exec(ctx, `UPDATE refunds SET extra = COALESCE(extra, '{}'::jsonb) || jsonb_build_object($2::text, true) WHERE id = $1`,
						id, RefundExtraBalanceUnsure); err != nil {
						return fmt.Errorf("mark balance_unsure: %w", err)
					}
				}
			} else {
				// 网关支付经用户选择退成余额（真金白银），或无法定位原扣款账户时：入 cash。
				if err := creditRefundToCash(ctx, tx, tenantId, amountStr, id, refundNo, operatorId); err != nil {
					return err
				}
			}
		}

		return nil
	})

	if txErr != nil {
		switch txErr {
		case errRefundAlreadyProcessed:
			return repoCodeRefundAlreadyProcessed
		case errRefundInvalidStatus:
			return repoCodeRefundInvalidStatus
		}
		if strings.Contains(txErr.Error(), "refund not found") {
			return repoCodeRefundNotFound
		}
		return repoCodeRefundApproveFailed
	}
	return repoCodeSuccess
}

// creditRefundAccount 把退款金额贷记到指定资产账户，作为原始消费(debit)的反向记账：
// balance += amt、total_consumed 相应回冲，并写一条 credit 明细（balance_before/after
// 取自 RETURNING，与本条 UPDATE 效果严格一致）。
func creditRefundAccount(ctx context.Context, tx pgx.Tx, acctID int64, amtStr string, refundID int64, refundNo string, operatorId int64, desc string) error {
	var before, after string
	if err := tx.QueryRow(ctx,
		`UPDATE asset_accounts
		 SET balance = balance + $1::numeric,
		     total_consumed = GREATEST(total_consumed - $1::numeric, 0),
		     updated_at = NOW()
		 WHERE id = $2
		 RETURNING (balance - $1::numeric)::text, balance::text`,
		amtStr, acctID).Scan(&before, &after); err != nil {
		return fmt.Errorf("credit refund to account %d: %w", acctID, err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after,
		    related_type, related_id, description, operator_id)
		 VALUES ($1, 'credit', $2::numeric, $3::numeric, $4::numeric, 'refund', $5, $6, $7)`,
		acctID, amtStr, before, after, refundID, desc, nullableInt64(operatorId)); err != nil {
		return fmt.Errorf("insert refund credit transaction: %w", err)
	}
	return nil
}

// creditRefundToCash 把退款金额入到租户 cash 资产账户（无则创建），用于网关支付
// 经用户选择退成余额（真金白银）或无法定位原扣款账户的兜底。保留原有 total_recharged
// 口径，与历史行为一致。
func creditRefundToCash(ctx context.Context, tx pgx.Tx, tenantId int64, amountStr string, refundID int64, refundNo string, operatorId int64) error {
	var acctID int64
	var balanceBefore string
	err := tx.QueryRow(ctx,
		`SELECT id, balance::text FROM asset_accounts
		 WHERE tenant_id = $1 AND type = 'cash' ORDER BY priority ASC, id ASC LIMIT 1 FOR UPDATE`, tenantId).
		Scan(&acctID, &balanceBefore)
	if err != nil {
		if err := tx.QueryRow(ctx,
			`INSERT INTO asset_accounts (tenant_id, type, currency, name, balance, frozen_amount,
			    total_recharged, total_consumed, credit_limit, priority, status)
			 VALUES ($1, 'cash', $2, '现金账户', 0, 0, 0, 0, 0, 0, 1) RETURNING id, balance::text`,
			tenantId, currency.Base()).Scan(&acctID, &balanceBefore); err != nil {
			return fmt.Errorf("create asset_account: %w", err)
		}
	}
	before, _ := parseAmount(balanceBefore)
	delta, _ := parseAmount(amountStr)
	afterStr := money.Format4(before.Add(delta))
	if _, err := tx.Exec(ctx,
		`UPDATE asset_accounts SET balance = $1, total_recharged = total_recharged + $2,
		 updated_at = NOW() WHERE id = $3`, afterStr, amountStr, acctID); err != nil {
		return fmt.Errorf("update asset_account balance: %w", err)
	}
	if _, err := tx.Exec(ctx,
		`INSERT INTO asset_transactions (account_id, type, amount, balance_before, balance_after,
		    related_type, related_id, description, operator_id)
		 VALUES ($1, 'credit', $2, $3, $4, 'refund', $5, $6, $7)`,
		acctID, amountStr, balanceBefore, afterStr, refundID,
		fmt.Sprintf("退款完成: refund_no=%s", refundNo), nullableInt64(operatorId)); err != nil {
		return fmt.Errorf("insert asset_transaction: %w", err)
	}
	return nil
}

// AdminRejectRefund 管理端驳回退款（status → rejected/failed）
func (r *PaymentRepoImpl) AdminRejectRefund(ctx context.Context, id int64, operatorId int64, rejectReason string) int {
	if id <= 0 {
		return repoCodeRefundNotFound
	}
	if rejectReason == "" {
		return repoCodeRefundInvalidStatus
	}

	txErr := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		var (
			tenantId int64
			status   int16
		)
		err := tx.QueryRow(ctx,
			`SELECT tenant_id, status FROM refunds WHERE id = $1 FOR UPDATE`, id).
			Scan(&tenantId, &status)
		if err != nil {
			return fmt.Errorf("refund not found: %w", err)
		}
		if status == refundStatusSuccess || status == refundStatusRejected {
			return errRefundAlreadyProcessed
		}

		now := time.Now()
		ub := pgq.Update("refunds").
			Set("status", refundStatusRejected).
			Set("approved_by", nullableInt64(operatorId)).
			Set("approved_at", now).
			Set("remark", rejectReason).
			Set("updated_at", pgq.Expr("NOW()")).
			Where(pgq.Expr("id = ?", id))
		sqlStr, args, sqlErr := ub.SQL()
		if sqlErr != nil {
			return sqlErr
		}
		if _, err := tx.Exec(ctx, sqlStr, args...); err != nil {
			return fmt.Errorf("update refund: %w", err)
		}
		return nil
	})

	if txErr != nil {
		switch txErr {
		case errRefundAlreadyProcessed:
			return repoCodeRefundAlreadyProcessed
		}
		if strings.Contains(txErr.Error(), "refund not found") {
			return repoCodeRefundNotFound
		}
		return repoCodeRefundRejectFailed
	}
	return repoCodeSuccess
}

// AdminListTransactionRecord 管理端交易流水
func (r *PaymentRepoImpl) AdminListTransactionRecord(ctx context.Context, req *AdminListTransactionRecordReq) *AdminListTransactionRecordResp {
	sb := pgq.Select("*").From("transaction_records")
	countSb := pgq.Select("COUNT(*)").From("transaction_records")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.Type != nil && *req.Type != "" {
		sb = sb.Where(pgq.Expr("type = ?", *req.Type))
		countSb = countSb.Where(pgq.Expr("type = ?", *req.Type))
	}

	sb, countSb = applyTimeRange(sb, countSb, req.StartTime, req.EndTime)

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &AdminListTransactionRecordResp{List: []entity.TransactionRecord{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &AdminListTransactionRecordResp{List: []entity.TransactionRecord{}, Count: 0}
	}

	page, limit := normalizePage(req.Page, req.Limit)
	// 用 int64 算：page/limit 都是 int32，(page-1)*limit 在 int32 里可能溢出成负数，
	// 转 uint64 之后是一个天文数字的 OFFSET。ClampPage 已经卡住上界，这里再稳一道。
	offset := int64(page-1) * int64(limit)
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.TransactionRecord](ctx, globals.DB.Pool, sb)
	if !ok {
		return &AdminListTransactionRecordResp{List: []entity.TransactionRecord{}, Count: total}
	}
	return &AdminListTransactionRecordResp{List: list, Count: total}
}

// ============ 内部辅助 ============

var (
	errInvalidPaymentStatus = fmt.Errorf("payment not in success status")
	errRefundAmountExceeded = fmt.Errorf("refund amount exceeds available")
	errRefundOrderPending   = fmt.Errorf("order of payment is still pending")
	errRefundNotUnapplied   = fmt.Errorf("payment is not recorded as unapplied money")

	errRefundInstanceTransferred = fmt.Errorf("instance of the order has been transferred to another tenant")
	errRefundOpenExists          = fmt.Errorf("payment already has an open refund or is fully refunded")
	errRefundForeignOriginal     = fmt.Errorf("foreign-currency payment can only be refunded to balance here")
	errRefundAlreadyProcessed    = fmt.Errorf("refund already processed")
	errRefundInvalidStatus       = fmt.Errorf("refund status invalid for this operation")
)

func parseAmount(s string) (decimal.Decimal, error) {
	if s == "" {
		return decimal.Zero, nil
	}
	return money.ParseStrict(s)
}

// applyTimeRange 按 created_at 施加 [start, end] 过滤到查询与计数两个 builder。
// 各 List* 方法接收 StartTime/EndTime 但此前从不拼进 WHERE，时间筛选形同虚设。
func applyTimeRange(sb, countSb pgq.SelectBuilder, start, end *string) (pgq.SelectBuilder, pgq.SelectBuilder) {
	if start != nil && *start != "" {
		sb = sb.Where(pgq.Expr("created_at >= ?", *start))
		countSb = countSb.Where(pgq.Expr("created_at >= ?", *start))
	}
	if end != nil && *end != "" {
		sb = sb.Where(pgq.Expr("created_at <= ?", *end))
		countSb = countSb.Where(pgq.Expr("created_at <= ?", *end))
	}
	return sb, countSb
}

// normalizePage 走 postgres.ClampPage 的统一口径。
//
// 自己写一份的问题不在重复，而在**漏了 page 的上界**：page 没有上限时
// (page-1)*limit 在 int32 里会溢出成负数，转 uint64 之后变成一个天文数字的
// OFFSET，查询直接报错；而 limit 上界（这里 500，ClampPage 是 MaxPageLimit）
// 各处不一致，同一个 limit=500 在支付列表能过、在别处被截断，分页行为对不上。
func normalizePage(page, limit int32) (int32, int32) {
	return postgres.ClampPage(page, limit)
}

func generateRefundNo() string {
	return fmt.Sprintf("RF%d", time.Now().UnixNano())
}

// nullableInt64 为可空 int64 返回 nil 或值（用于 INSERT/UPDATE 表达式参数）
func nullableInt64(v int64) any {
	if v <= 0 {
		return nil
	}
	return v
}

// sqlNullText 空字符串作为 NULL 写入。
func sqlNullText(s string) any {
	if s == "" {
		return nil
	}
	return s
}
