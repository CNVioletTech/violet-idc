package repo

// 欠费的起因（2.6.3.1 第二轮复核 R2c）。
//
// 欠费（billing_status overdue / grace_period）有三个来源，以前不记是哪个：
//   - renew：这台到期没续上（自动续费扣不上，billing_cycle_check 的 markAutoRenewOverdue）；
//   - invoice：租户有账单逾期（overdue_check 第 1 步，把租户名下运行中、账单正常的机器全标上）；
//   - usage：按量 / 按小时扣不上（metered_billing、hourly_billing 的 markInstanceOverdue）。
//
// 清欠费要和起因对上：付了这台的续费（续费单、后台续费、自动续费扣上）只清 renew 引起的；付清账单（租户名下没有
// 待付 / 逾期账单）、按量扣上只清 invoice / usage 引起的。对不上的话，账单逾期停的机器客户付个续费单就恢复了、
// 账单再也没人催；到期没续上的机器客户付清别的账单就恢复了，到期日还在过去。
//
// 记在 extra.overdue_causes（jsonb 对象，键是起因、值 true），不加列。标欠费时同一句并入（OverdueCauseSetSQL），
// 清欠费时同一句删掉。升级前标的欠费没有这个键，按 unknown（起因不明）处理：记不清的宁可不清、发提醒人工核对，
// 也不能停掉催收。

import (
	"context"
	"sort"
	"strings"

	"Printf/backend_template/pkg/suspendreason"

	"github.com/jackc/pgx/v5"
)

// extra 里的键和起因。
const (
	OverdueCausesKey    = "overdue_causes"
	OverdueCauseRenew   = "renew"   // 这台到期没续上
	OverdueCauseInvoice = "invoice" // 租户的账单逾期
	OverdueCauseUsage   = "usage"   // 按量 / 按小时扣不上
	OverdueCauseUnknown = "unknown" // 升级前标的欠费，没记起因
)

// extra 里另外两个计费内部键（2.6.3.1 第三轮复核 R3-3、R3-4），都不给客户端出口：
//   - LegacySuspendKey：没有暂停标记的老暂停（2.6.0.0 以前停的）又欠着费，到期那一步（billing_cycle_check）记下，值 true。
//     到期时暂停标记会被清掉（客户看到「已过期」），过期以后再续费靠它认出是老暂停：回到已暂停、不自动解封、发提醒（同 R2j）。
//     离开「已过期」（续费）时删掉，下次到期按那时的状态重记。
//   - OverdueRetainFromKey：欠费终止的保留期最早从哪一刻算（RFC 3339）。已过期、欠费没清的机器续费后回到已暂停时记下
//     「这一刻」：过期期间不进欠费检查第 3 步，回来以后不能按早就过去的暂停时间、欠费时间算，第二天就被终止。清欠费时删掉。
const (
	LegacySuspendKey     = "legacy_suspend"
	OverdueRetainFromKey = "overdue_retain_from"
)

// OverdueRetainFromSQL 欠费终止的保留期从哪一刻算（a 是 service_instances 的别名，grace 是宽限天数的 SQL 表达式，
// 如 "$3::int"；2.6.3.1 第三轮复核 R3-4）。出账引擎第 3 步（billing_engine queryOverdueTerminate）和线路影响面的
// 预估（route_service willTerminate、迁移工具的预览）都用这一个，改口径只改这里。
//
// 以前一律按 suspended_at：管理员（违规 / 风控）、流量超额暂停的机器一欠费，第二天 06:00 就按当初暂停的时间算满了
// 保留期，当场终止、去上游删机，没有宽限期、也没有欠费暂停期。现在一律从欠费开始算，不看别的原因的暂停时间，
// 从欠费到终止的总时长和正常机器一样是「宽限 + 保留」：
//   - 欠费暂停的（暂停标记 overdue）：从欠费暂停那一刻（suspended_at，本身就是欠费 + 宽限期），和以前一样；
//   - 别的原因暂停的（管理员、流量、下游、迁移来的）：从标欠费那一刻（extra.overdue_since）加宽限期；没记欠费时间的不终止；
//   - 没有暂停标记的老暂停（2.6.0.0 以前停的，分不清原因）：取暂停时间、标欠费时间加宽限期里晚的那个；
//   - 已过期、欠费没清的机器续费后回到已暂停的（extra.overdue_retain_from，见 renewExtend）：不早于回来的那一刻。
func OverdueRetainFromSQL(a, grace string) string {
	since := `((` + a + `.extra->>'overdue_since')::timestamptz + make_interval(days => ` + grace + `))`
	return `GREATEST(CASE COALESCE(` + a + `.extra->'` + suspendreason.ExtraKey + `'->>'code', '')
	            WHEN '` + suspendreason.CodeOverdue + `' THEN ` + a + `.suspended_at
	            WHEN '' THEN GREATEST(` + a + `.suspended_at, ` + since + `)
	            ELSE ` + since + ` END,
	        (` + a + `.extra->>'` + OverdueRetainFromKey + `')::timestamptz)`
}

// HourlyResumeBillingAtSQL 欠费停机的机器恢复运行时 next_billing_at 的新值（a 是 service_instances 的别名或表名，
// 要和清 suspended_at 写在同一句里：读到的是改之前的暂停时间）。只动按小时计费的（后付费 + hourly），别的原样。
//
// 按小时的扣费游标停在停机以前，恢复以后会从那里一小时一小时补扣到现在，把停机那几天也收了（exec-10）。所以：
//   - 停机以前的都扣过了：挪到现在；
//   - 停机以前还有没扣上的（付清账单、管理员恢复的，没先补扣）：整段往后平移停机的时长，欠几小时还是几小时，
//     停机那几天不收。
func HourlyResumeBillingAtSQL(a string) string {
	return `(CASE WHEN ` + a + `.billing_type = 'postpaid' AND ` + a + `.billing_cycle = 'hourly'
	                AND ` + a + `.next_billing_at IS NOT NULL AND ` + a + `.suspended_at IS NOT NULL
	          THEN CASE WHEN ` + a + `.next_billing_at >= ` + a + `.suspended_at THEN GREATEST(` + a + `.next_billing_at, NOW())
	                    ELSE ` + a + `.next_billing_at + (NOW() - ` + a + `.suspended_at) END
	          ELSE ` + a + `.next_billing_at END)`
}

// OverdueCauseSetSQL 标欠费那一句（UPDATE service_instances … SET extra = 这个）里 extra 的新值：在 base（extra 的表达式）
// 上并入起因 cause。本来不欠费的从这个起因记起；已经欠着费、却没记过起因的（升级前标的）先补一个 unknown。
// SET 里读到的是改之前的 billing_status、extra，所以和 billing_status = 'overdue' 写在同一句里没问题。
// cause 只能是上面的常量（拼进 SQL，不接外部输入）。
func OverdueCauseSetSQL(base, cause string) string {
	return `jsonb_set(` + base + `, '{` + OverdueCausesKey + `}',
	        (CASE WHEN COALESCE(billing_status, 'normal') IN ('overdue', 'grace_period')
	              THEN COALESCE(extra->'` + OverdueCausesKey + `', '{"` + OverdueCauseUnknown + `": true}'::jsonb)
	              ELSE '{}'::jsonb END) || '{"` + cause + `": true}'::jsonb)`
}

// RelatedOverdueInvoiceSQL 租户（tenant 是占位符或列）有和这台（si）有关的逾期账单：明细里有这台、有不关联实例的明细
// （整租户的费用）、或者没有明细（看不出是哪台的，按有关算）。别的机器的逾期账单不算。
func RelatedOverdueInvoiceSQL(tenant, si string) string {
	return `EXISTS (SELECT 1 FROM invoices inv WHERE inv.tenant_id = ` + tenant + ` AND inv.status = 2
	          AND (NOT EXISTS (SELECT 1 FROM invoice_items it WHERE it.invoice_id = inv.id)
	               OR EXISTS (SELECT 1 FROM invoice_items it WHERE it.invoice_id = inv.id
	                           AND (it.service_instance_id IS NULL OR it.service_instance_id = ` + si + `))))`
}

// unpaidInvoiceSQL 租户有待付 / 逾期的账单（和付清账单恢复的前提同一口径，见 billing_engine restoreTenant）。
func unpaidInvoiceSQL(tenant string) string {
	return `EXISTS (SELECT 1 FROM invoices WHERE tenant_id = ` + tenant + ` AND status IN (0, 2))`
}

// unbilledUsageSQL 这台有还没出账 / 扣费的用量。
func unbilledUsageSQL(si string) string {
	return `EXISTS (SELECT 1 FROM usage_records WHERE service_instance_id = ` + si + ` AND NOT billed)`
}

// rowQuerier 连接池和事务都满足（自动续费在扣款的事务里判断）。
type rowQuerier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// OverdueOnRenew 付了这台的续费以后，这台的欠费怎么处理（DecideOverdueOnRenew）。
type OverdueOnRenew struct {
	// Clear 清欠费（billing_status 回 normal，去掉 overdue_since、overdue_causes）
	Clear bool
	// Causes 不清时写回的起因（已去掉 renew：这台续上了）
	Causes map[string]bool
	// Why 不清的原因（日志、提醒、后台续费回包里用）
	Why string
	// Alert 起因不明、没清，要发提醒人工核对
	Alert bool
	// byExclusion 起因不明、按排除法判成「到期没续上」清的：写库时再核对一次租户没有没付的账单、这台没有没扣的用量
	byExclusion bool
	// byRelatedInvoice 只因为「租户还有和这台有关的逾期账单」不清的：写库时再核对一次那张账单还在（R3-1）
	byRelatedInvoice bool
}

// DecideOverdueOnRenew 这台（欠着费）付了续费以后清不清欠费（R2c）。extra 是这一次读到的整份 extra。
//
//   - 起因去掉 renew（续上了）以后还剩 invoice / usage 的：不清，付清账单 / 扣上用量才清；
//   - 没记起因的（升级前标的，unknown）：用排除法——预付费、租户名下没有待付 / 逾期账单、这台也没有没扣的用量，
//     那只可能是到期没续上，清；否则分不清，不清，发提醒人工核对；
//   - 只剩 renew 的，租户还有和这台有关的逾期账单（RelatedOverdueInvoiceSQL）也不清，起因改记 invoice：
//     账单逾期那一刻这台已经欠着费，overdue_check 第 1 步不会再给它记 invoice；
//   - 其余清。
//
// 读库出错按「有」处理（不清）：宁可不解封，也不能停掉催收。
func DecideOverdueOnRenew(ctx context.Context, q rowQuerier, siID, tenantID int64, billingType string, extra map[string]any) OverdueOnRenew {
	causes := OverdueCauses(extra)
	if causes == nil {
		causes = map[string]bool{OverdueCauseUnknown: true}
	}
	delete(causes, OverdueCauseRenew)
	exists := func(cond string, args ...any) bool {
		var ok bool
		if err := q.QueryRow(ctx, `SELECT `+cond, args...).Scan(&ok); err != nil {
			return true
		}
		return ok
	}
	out := OverdueOnRenew{}
	if causes[OverdueCauseUnknown] && len(causes) == 1 && billingType == "prepaid" &&
		!exists(unpaidInvoiceSQL("$1"), tenantID) && !exists(unbilledUsageSQL("$1"), siID) {
		delete(causes, OverdueCauseUnknown)
		out.byExclusion = true
	}
	if len(causes) == 0 {
		if exists(RelatedOverdueInvoiceSQL("$1", "$2"), tenantID, siID) {
			causes[OverdueCauseInvoice] = true
			out.Causes, out.Why, out.byRelatedInvoice = causes, overdueKeptRelatedInvoice, true
			return out
		}
		out.Clear = true
		return out
	}
	out.Causes, out.Why = causes, overdueKeptWhy(causes)
	out.Alert = causes[OverdueCauseUnknown]
	return out
}

// OverdueCauses extra.overdue_causes 里记着的起因；没有这个键返回 nil（升级前标的欠费）。
func OverdueCauses(extra map[string]any) map[string]bool {
	m, ok := extra[OverdueCausesKey].(map[string]any)
	if !ok {
		return nil
	}
	out := make(map[string]bool, len(m))
	for k, v := range m {
		if v == true {
			out[k] = true
		}
	}
	return out
}

// overdueKeptRelatedInvoice 起因只剩 renew、但租户还有和这台有关的逾期账单，不清的原因。
const overdueKeptRelatedInvoice = "租户还有与该实例相关的逾期账单，付清账单后才恢复"

// overdueKeptWhy 欠费没清的原因（按剩下的起因拼）。
func overdueKeptWhy(causes map[string]bool) string {
	texts := map[string]string{
		OverdueCauseInvoice: "欠费是租户的逾期账单引起的，付清账单后才恢复",
		OverdueCauseUsage:   "欠费是按量或按小时扣费失败引起的，扣费成功后才恢复",
		OverdueCauseRenew:   "欠费是该实例到期未续费引起的，续费后才恢复",
		OverdueCauseUnknown: "欠费是升级前标记的，没记录原因；租户还有未付账单或该实例还有未扣费的用量，无法确认是不是这些引起的，没有自动清除",
	}
	keys := make([]string, 0, len(causes))
	for k := range causes {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var parts []string
	for _, k := range keys {
		if t := texts[k]; t != "" {
			parts = append(parts, t)
		}
	}
	return strings.Join(parts, "；")
}

// guardSQL 写库那一句还要再核对的条件（pgq 的 ? 占位）；不用核对的返回空串。判断和写库之间情况变了的，改不到、重读重算：
//   - 决定清的：账单刚逾期（有了和这台有关的逾期账单；排除法清的还要没有没付的账单、没有没扣的用量）；
//   - 只因为「有和这台有关的逾期账单」不清的：那张账单刚付清（R3-1）。
//
// 其余不清的（起因里还有 invoice / usage / unknown）不用核对：付清账单、扣上用量的恢复会改起因，写库时比对得出来。
func (d OverdueOnRenew) guardSQL(tenantID, siID int64) (string, []any) {
	switch {
	case d.Clear:
		cond := `NOT ` + RelatedOverdueInvoiceSQL("?", "?")
		args := []any{tenantID, siID}
		if d.byExclusion {
			cond += ` AND NOT ` + unpaidInvoiceSQL("?") + ` AND NOT ` + unbilledUsageSQL("?")
			args = append(args, tenantID, siID)
		}
		return cond, args
	case d.byRelatedInvoice:
		return RelatedOverdueInvoiceSQL("?", "?"), []any{tenantID, siID}
	}
	return "", nil
}
