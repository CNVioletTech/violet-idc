package payment_service

import (
	"sync"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/hertz/payment"
	"Printf/backend_template/biz/model/repo"

	"github.com/cloudwego/hertz/pkg/app"
)

var (
	svc  *PaymentService
	once sync.Once
)

type PaymentService struct {
	paymentRepo repo.PaymentRepo
}

func Get() *PaymentService {
	once.Do(func() {
		svc = &PaymentService{
			paymentRepo: repo.NewPaymentRepo(),
		}
	})
	return svc
}

// ============ 内部辅助 ============

// currentTenantID 从 RequestContext 中读取租户 ID。
//
// JWT 中间件挂载键约定：
//   - "tenant_id" → int64
//
// 未挂载时返回 0，表示未登录场景；调用方应据此决定是否拒绝。
func currentTenantID(c *app.RequestContext) int64 {
	if c == nil {
		return 0
	}
	if v, exists := c.Get("tenant_id"); exists {
		if id, ok := v.(int64); ok {
			return id
		}
		if id, ok := v.(int); ok {
			return int64(id)
		}
	}
	return 0
}

// ptrIfSet 把可能为空的 *string 在空值时归一为 nil。
func ptrIfSet(p *string) *string {
	if p == nil || *p == "" {
		return nil
	}
	return p
}

// transactionTypeMax 是下面枚举的最大取值，仅供反查循环收敛用
const transactionTypeMax = 7

// transactionTypeName 把 HTTP 层的 transaction_type 数值枚举映射到
// transaction_records.type 实际存的字符串。两边类型不一致（HTTP int32 / DB varchar），
// 不显式转换就只能被 utils.Copy 按字段名静默丢掉。
//
//	1 支付 → payment
//	2 退款 → refund
//	3 充值 → recharge
//	4 扣款 → deduct
//	5 调整 → adjust
//	6 提现 → withdraw
//	7 佣金 → commission
//
// proto 注释只列到 5，但 asset_service/withdraw.go 会实际写入 'withdraw'、
// referral_service 会写入 'commission'，不补这两项管理端就筛不出对应流水，
// 列表里的类型列也会显示成"-"（transactionTypeCode 反查不到就是 0）。
// 未知取值返回 false，让调用方返回空集而不是退化成全量 —— 静默返回全量正是本次要修的 bug。
func transactionTypeName(t int32) (string, bool) {
	switch t {
	case 1:
		return "payment", true
	case 2:
		return "refund", true
	case 3:
		return "recharge", true
	case 4:
		return "deduct", true
	case 5:
		return "adjust", true
	case 6:
		return "withdraw", true
	case 7:
		return "commission", true
	}
	return "", false
}

// fillTransactionTypes 回填响应里的 transaction_type。
//
// entity.TransactionRecord.Type 与 TransactionRecordInfo.TransactionType 名字对不上，
// utils.Copy 会静默丢弃，导致该字段恒为 0 —— 和筛选缺口是同一个根因。
// 不回填的话按类型筛出来的结果在列表上显示不出类型，筛选等于没法用。
func fillTransactionTypes(list []*payment.TransactionRecordInfo, src []entity.TransactionRecord) {
	if len(list) != len(src) {
		return
	}
	for i, info := range list {
		info.TransactionType = transactionTypeCode(src[i].Type)
	}
}

// transactionTypeCode 是 transactionTypeName 的反查，未收录的类型返回 0（未知）。
// 反查而不是再维护一张表，是为了让映射只有一份定义、不会两边漂移。
func transactionTypeCode(name string) int32 {
	for t := int32(1); t <= transactionTypeMax; t++ {
		if n, ok := transactionTypeName(t); ok && n == name {
			return t
		}
	}
	return 0
}

// mapRepoCode 将 repo 层返回的内部数字码映射到 pkg/code 公共错误码。
//
// repo 层内的 repoCodeXxx 数值与 pkg/code 中的常量一致，因此可直接透传；
// 留此函数是为了未来在 repo 与 service 间引入语义层时收敛改动。
func mapRepoCode(c int) int {
	return c
}
