// Package approval_service 审批中心：退款、提现、线下入款、开票四类待办并到一组接口，
// 每类可配 1 到 3 步审核、每步指定哪些角色能审。
//
// 边界（改之前先读）：
//   - **不另写业务动作**。最后一步「通过」/ 任一步「驳回」执行的是原来那段逻辑：
//     退款 payment_service.AdminApproveRefund / AdminRejectRefund（含退款后的账实联动），
//     提现 repo.AdminApproveWithdrawal / AdminRejectWithdrawal，
//     线下入款 payment_service.ConfirmPaymentReceived（与「确认收款」同一段）/
//     order_service.ClosePendingPayment（驳回 = 关闭待支付单，与网关支付单超时关闭同一句），
//     开票 fapiao_service.AdminIssueFapiao / AdminRejectFapiao。
//     账本规则、金额、余额变动全在那些函数里，这里一行都不碰（docs/finance-ledger.md）。
//   - 单据状态以原表为准（refunds / withdrawals / payments / fapiao_requests），
//     这里只记「走到第几步」（approval_progress）和「谁审过」（approval_records）。
//   - 原有的各类审批接口保留可用，挂 LegacyGuard（方案 C）：原接口仍是「执行动作」，
//     只有前面的步骤都已通过、当前是最后一步时才放行；驳回任何一步都能用。出厂 1 步时行为与改造前一致。
//   - 系统自动退款（payment_service/auto_refund.go 直接调 repo.AdminApproveRefund）不经过这里。
//   - 版本归属统一问 edition.FinanceHas（pkg/edition/finance.go）：开票跟着电子发票只在商业版；
//     多步配置只在商业版，社区版固定 1 步、不限角色，库里留着的多步配置在社区版不生效。
package approval_service

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/jackc/pgx/v5/pgconn"
)

// 审批类型（approval_flows.biz_type / approval_records.biz_type，也是接口路径里的 :type）。
const (
	TypeRefund         = "refund"
	TypeWithdrawal     = "withdrawal"
	TypeOfflinePayment = "offline_payment"
	TypeFapiao         = "fapiao"
)

// typeOrder 列表、配置页里各类的固定顺序。
var typeOrder = []string{TypeRefund, TypeWithdrawal, TypeOfflinePayment, TypeFapiao}

// 统一状态（列表筛选与展示用；原表各自的状态码在 raw_status 里）。
const (
	StatusPending  = "pending"  // 待审核（含多步审核进行到一半）
	StatusApproved = "approved" // 已通过（原动作已执行：已退款 / 已放款 / 已到账 / 已开票）
	StatusRejected = "rejected" // 已驳回
	StatusClosed   = "closed"   // 其他结束状态（用户作废、支付单关闭 / 失败）
)

// ActionInput 审批中心「通过」「驳回」的请求体。
// comment 是这一步的意见（驳回时必填，作为驳回原因写进原单据）；其余字段只在最后一步通过时用，
// 按类型传给原来那段逻辑（见各类的 FinalFields）。
//
// step / total_steps 是调用方以为单据现在在第几步、共几步（前端打开对话框时看到的）。传了就核对：
// 和单据现在的真实步骤对不上回 73015、带上真实步骤，钱和进度都不动——免得审批人看着「这一步通过后
// 钱不动」，实际审掉的是最后一步（期间别人审过了前一步，或者管理员改了流程）。不传（0）不核对，
// 和以前一样（老前端、原接口）。单据状态不用另带：只有待审的单据能审，不是待审一律回 73003。
type ActionInput struct {
	Comment        string `json:"comment"`
	Step           int    `json:"step"`            // 可选：以为现在是第几步
	TotalSteps     int    `json:"total_steps"`     // 可选：以为一共几步
	PayoutRef      string `json:"payout_ref"`      // 提现：银行 / 渠道回执号
	TradeNo        string `json:"trade_no"`        // 线下入款：银行流水号 / 链上哈希（不填按 manual-<支付单号>）
	FileUrl        string `json:"file_url"`        // 开票：电子发票文件地址（电子票必填）
	ExpressCompany string `json:"express_company"` // 开票：快递公司（纸质票必填）
	ExpressNo      string `json:"express_no"`      // 开票：快递单号（纸质票必填）
}

// Kind 一类审批：从哪张表读、怎么判断待审、最后一步执行哪段原逻辑。
//
// 给某一类加驳回只需补上 execReject 和 RejectAuthority，结构、接口、记录都不用改
// （线下入款的驳回就是这样加的）。
type Kind struct {
	Type       string
	Title      string
	Capability string // edition.FinanceApproval*

	// ViewAuthority 能在审批中心看到这一类：沿用原列表页的权限点（现有角色看到的不多不少）。
	ViewAuthority string
	// ApproveAuthority / RejectAuthority 步骤没配角色时谁能审：沿用原「通过 / 驳回」接口的权限点。
	ApproveAuthority string
	RejectAuthority  string

	// FinalFields 最后一步通过时可以带的字段（前端按它出输入框）。
	FinalFields []string

	// listSQL 统一列：biz_type, biz_id, biz_no, tenant_id, amount, raw_status, status, created_at, summary。
	// 审批中心列表、页签待审数用它。
	listSQL string
	// scopeSQL 同样的统一列，这一类管得到的全部单据（原接口守卫、通过 / 驳回、详情用它判断「是不是这一类」）。
	// 空 = 与 listSQL 相同。只有线下入款不同：所有渠道的待支付单都归它管，列表默认只列对公转账 / USDT。
	scopeSQL string
	// detail 单据详情（按类型的原始字段）。
	detail func(ctx context.Context, id int64) (map[string]any, error)
	// execApprove 最后一步通过：调用原来那段逻辑。c 是本次请求，原逻辑从里面取操作人。
	execApprove func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail
	// execReject 驳回：调用原来那段逻辑；nil = 这一类暂不支持驳回。
	execReject func(ctx context.Context, c *app.RequestContext, id int64, in ActionInput) *Fail
	// rejectableSQL 这一类里哪些单据能驳回：一条查询，$1 是单据 id 数组（bigint[]），返回其中能驳回的 id。
	// 空 = 都能（只要 execReject 不为空）。线下入款用它把驳回限定在对公转账 / USDT。
	rejectableSQL string
	// rejectNote 单据不能驳回时 73007 后面附的说明（给审批人看为什么）。
	rejectNote string
	// notices 这张单据要管理员自己处理的事（现在只有退款有，见 payment_service.RefundNotices）：
	// 审批前在详情里预告，最后一步通过后跟结果一起回。nil = 这一类没有。
	notices func(ctx context.Context, lang string, id int64) []payment_service.RefundNotice
}

func (k *Kind) scope() string {
	if k.scopeSQL != "" {
		return k.scopeSQL
	}
	return k.listSQL
}

// RejectSupported 这一类能不能驳回（类别层面；具体某张单据还要看 rejectableIDs）。
func (k *Kind) RejectSupported() bool { return k != nil && k.execReject != nil }

// rejectableIDs ids 里哪些单据能驳回。这一类不支持驳回时全都不能；没有 rejectableSQL 时全都能。
func (k *Kind) rejectableIDs(ctx context.Context, ids []int64) (map[int64]bool, error) {
	out := make(map[int64]bool, len(ids))
	if !k.RejectSupported() || len(ids) == 0 {
		return out, nil
	}
	if k.rejectableSQL == "" {
		for _, id := range ids {
			out[id] = true
		}
		return out, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, k.rejectableSQL, ids)
	if err != nil {
		return out, err
	}
	defer rows.Close()
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			return out, err
		}
		out[id] = true
	}
	return out, rows.Err()
}

var kinds = map[string]*Kind{}

func register(k *Kind) { kinds[k.Type] = k }

// kindFor 本构建里有、且版本表登记为有的那一类；没有返回 nil。
func kindFor(t string) *Kind {
	k := kinds[strings.TrimSpace(t)]
	if k == nil || !edition.FinanceHas(k.Capability) {
		return nil
	}
	return k
}

// availableKinds 本构建里有的全部类型（固定顺序）。
func availableKinds() []*Kind {
	out := make([]*Kind, 0, len(typeOrder))
	for _, t := range typeOrder {
		if k := kindFor(t); k != nil {
			out = append(out, k)
		}
	}
	return out
}

// ViewAuthorities 本构建里各类的原列表权限点。有其中任意一个就能进审批中心的列表、详情、审批记录
// （internal/app/finance_module.go 把它们登记为那三个接口的替代权限点），进去后按类过滤。
func ViewAuthorities() []string {
	out := []string{}
	for _, k := range availableKinds() {
		out = append(out, k.ViewAuthority)
	}
	return out
}

// ApproveAuthorities / RejectAuthorities 本构建里各类原来的「通过 / 驳回」权限点（去重）。
// 有其中任意一个就能调审批中心的通过 / 驳回接口（internal/app/finance_module.go 登记为替代权限点），
// 进去后由 centerGate 按类把关：只能审它原本就能审的那一类。
func ApproveAuthorities() []string { return actionAuthorities(false) }

// RejectAuthorities 见 ApproveAuthorities。
func RejectAuthorities() []string { return actionAuthorities(true) }

func actionAuthorities(reject bool) []string {
	seen := map[string]bool{}
	out := []string{}
	for _, k := range availableKinds() {
		a := k.ApproveAuthority
		if reject {
			a = k.RejectAuthority
		}
		if a != "" && !seen[a] {
			seen[a] = true
			out = append(out, a)
		}
	}
	return out
}

// 审批中心「通过」「驳回」接口自己的权限点。
const (
	centerApproveAuthority = "admin:approvals:::approve:post"
	centerRejectAuthority  = "admin:approvals:::reject:post"
)

// Fail 业务失败：错误码 + 可选的具体原因。
type Fail struct {
	Code   int
	Detail string
	Data   any // 非空时随错误一起回给前端（data 字段），例如 73015 带上单据现在的真实步骤
}

func (f *Fail) Error() string { return f.Detail }

func fail(c int) *Fail { return &Fail{Code: c} }

// clip 按字符截断。
func clip(s string, max int) string {
	s = strings.TrimSpace(s)
	if utf8.RuneCountInString(s) <= max {
		return s
	}
	return string([]rune(s)[:max])
}

// isUndefinedTable 表还没建（APP_DATABASE_AUTO_MIGRATE=false 的环境升级后没跑迁移）。
func isUndefinedTable(err error) bool {
	var pe *pgconn.PgError
	return errors.As(err, &pe) && pe.Code == "42P01"
}

const timeLayout = "2006-01-02 15:04:05"

func fmtTime(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.Local().Format(timeLayout)
}

// sqlTime SQL 里把时间格式化成 YYYY-MM-DD HH:mm:ss（空值为空串）。
func sqlTime(col string) string {
	return "COALESCE(to_char(" + col + ", 'YYYY-MM-DD HH24:MI:SS'), '')"
}
