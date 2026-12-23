package plugin

import (
	"context"
	"errors"
	"fmt"
	"time"
)

// Renewer 是 provisioner 的可选能力：把本地续费同步到远端。
//
// 自建虚拟化（PVE / 魔方云）不需要它——机器是我们自己的，到期与否只看本地
// 计费状态机。它只对「转售上游」有意义：上游按自己的到期时间管机器，客户在
// 我们这续了费，上游那一份不续，到期照样被上游停机。
//
// billingCycle 是本地周期名（monthly / quarterly / annually …），periods 是
// 续了几个周期；插件自己换算成上游认识的周期。失败只记日志不回滚本地续费，
// 与其他生命周期动词一致（本地计费优先，远端不一致靠对账/人工兜底）。
type Renewer interface {
	Renew(ctx context.Context, ref ResourceRef, billingCycle string, periods int) error
}

// RenewerWithParams 续费时还需要**商品开通参数**的插件实现它（与 PlanChanger 同一套做法）。
//
// Renewer 只拿得到本地周期名，而转售类插件要把它翻成上游周期：跟随上游导入的商品在
// 计价方案上记了上游周期 id，商品参数里可能配了固定续费周期名——这些都在 params 里
// （即 provisionRequestOf(si).Extra，另附 upstream_cycle_id / upstream_cycle_name）。
// 派发时若插件实现了本接口就调它，否则退回 Renewer.Renew。
type RenewerWithParams interface {
	RenewWithParams(ctx context.Context, ref ResourceRef, billingCycle string, periods int, params map[string]any) error
}

// ErrNeedsManual 插件判断这件事不能自动做、要人处理（读不到上游到期日、要续的期数超上限……）。
// 平台据此不再自动重试，直接把任务转「待人工」并告警。插件返回时包一层写清原因：
// fmt.Errorf("%w：上游主机详情里没有 due_time", plugin.ErrNeedsManual)。
var ErrNeedsManual = errors.New("需要人工处理")

// RenewTarget 续费同步的目标：上游这台机器的到期时间要够到 Until（留容差，见 RenewTolerance / RenewToleranceExact）。
type RenewTarget struct {
	Until time.Time // 本地实例续费后的到期时间（执行那一刻重读，重试时也是最新的）
	// LocalFrom 本地这次续费前的到期时间（上限按它算，见 RenewLagMonthsMax）。平台总会给：调用方没记下时
	// 按「Until 往前推本地周期 × 期数」补；零值或晚于 Until 时按 Until 算（最保守）。
	LocalFrom    time.Time
	BillingCycle string         // 本地周期名（插件换算上游周期用）
	Periods      int            // 本次本地续的期数
	Params       map[string]any // 商品开通参数（同 RenewerWithParams）
	// Tolerance 判断上游「已经够了」用的容差。平台建 RenewTarget 时不设（0 = RenewTolerance，24 小时）；
	// 插件读到的上游到期时间是 Unix 秒（魔方 V10 的 due_time、老魔方财务的 nextduedate）时设成 RenewToleranceExact。
	Tolerance time.Duration
	// StillWanted 每次在上游下续费单之前问一遍还要不要接着续（可选，nil = 不问）：连着续好几期要好一会儿，中途机器可能
	// 已经终止、到期日改早了。返回非空的 why 就停下，不再续，已经续上的期数照常放进 RenewOutcome、why 放进 Stopped；
	// 返回错误（没查到）按普通失败停下，重试时先读再续。插件用 RenewOneByOne 的不用管，自己下单的用 AskStillWanted。
	StillWanted func(ctx context.Context) (why string, err error)
}

// AskStillWanted 下续费单之前调：why 非空 = 停下不再续（见 StillWanted）。
func (t RenewTarget) AskStillWanted(ctx context.Context) (why string, err error) {
	if t.StillWanted == nil {
		return "", nil
	}
	return t.StillWanted(ctx)
}

// RenewOutcome 续费同步的结果（记进任务、打日志用）。
type RenewOutcome struct {
	NoExpiry       bool      // 上游这台机器不按到期管（一次性 / 免费 / 后付费），不用续
	UpstreamBefore time.Time // 续之前读到的上游到期时间
	Periods        int       // 这次实际在上游续的期数（0 = 上游已经够了，不用续）
	UpstreamAfter  time.Time // 按续的期数推算的上游新到期时间
	Stopped        string    // 没续够就停下的原因（RenewTarget.StillWanted 给的）；空 = 没有停
}

// RenewerUntil 「先看上游到期日，不够才续」：先读上游这台机器的到期时间，已经够到 Until 就不续；
// 不够才续，并且只续差的那几期（RenewPeriods 算，只差不到容差的也算够，返回 0 期）。
//
// 平台优先调它（实现了的话），没实现的才退回 Renewer / RenewerWithParams 按期数续。好处：
//   - 上游自己续过（运营在上游开了自动续费）的不会再续一次；
//   - 续到一半失败、付款成功但回包丢了，任务重试时先读到上游已经延长的到期日，只补剩下的，不会重复续。
//
// 读到期日的调用失败（网络、鉴权）返回普通错误，平台退避重试；字段缺失、格式认不出、到期日远得不合理
// （CheckUpstreamDue）、超上限返回包着 ErrNeedsManual 的错误，平台转待人工。上游明确没有到期日时返回 NoExpiry、不续。
type RenewerUntil interface {
	RenewUntil(ctx context.Context, ref ResourceRef, target RenewTarget) (*RenewOutcome, error)
}

// 自动续的上限，超过就不自动续、转待人工（防到期日读错、单位错导致一次续很多期）。按时间算，不按期数比
// （复查 N3）：上游一期和本地一期常常不一样长——上游固定按月、本地卖年付 / 两年付很正常，拿上游期数和
// 本地期数比会把这些正常续费都判成超上限。
//
//   - RenewLagMonthsMax：上游到期比本地这次续费前的到期（RenewTarget.LocalFrom）还早超过这么多个月，不自动续。
//     正常情况下上游和本地前后脚到期；落后一年以上，多半是到期日读错了，或者上游早就停了、对不上了，按读到的
//     日期补一次就要多付上游一年多。等价于：允许在上游续的时长 = 本地这次续的时长 + 12 个月——本地一次续
//     几年（两年付、续 4 期年付）照样能自动续。
//   - RenewPeriodsMax：一次要在上游续超过这么多期，不自动续。V10 / 老财务每期单独下单付款，上游一期很短
//     （按小时、按天）而本地一次续很长时会连着下几百张单，不如人工在上游一次续好。60 期 = 按月续 5 年：
//     本地任何周期续 1 期（最长三年付 36 个月）再加 12 个月的落后，上游按月续也够。
const (
	RenewLagMonthsMax = 12
	RenewPeriodsMax   = 60
)

// RenewTolerance / RenewToleranceExact 上游到期比目标早不超过这么久（并且不超过上游半期），就算「已经够了」，
// 不为这点差多续一整期（复查 N1）。按上游到期时间的精度分两档（RenewTarget.Tolerance，插件设）：
//
//   - RenewTolerance（24 小时，默认）：到期时间是字符串的上游（通用上游的 expire_at；老魔方财务万一返回日期字符串时）。
//     读数常常比真实值早几个小时：可能只给日期（按当天 0 点算）、可能不带时区（按接入点配置的「上游时区」解析，
//     配错了差出时区差）。不留这么多容差，每台机器第一次同步都会因为这几个小时多续一整期——年付就是多付上游一年。
//     各插件解析到期日时一律取「最早可能停机的时刻」（纯日期按当天 0 点），读数只会偏早，这是唯一的一处放宽，
//     所以上游最坏比本地早停不超过 1 天（复查第三轮 S-A）。
//   - RenewToleranceExact（1 小时）：到期时间是 Unix 秒的上游——魔方 V10 的 due_time、老魔方财务的 nextduedate
//     （#40 真实站点实测：Unix 秒、带时分秒，上游比本地晚约半小时，因为上游开通在本地付款之后）。没有格式和时区误差，
//     容差只用来盖住上游开通、续费处理比本地晚几分钟到几十分钟的差。上游比本地早 1 小时以上就当成真的不够、再续一期，
//     不再让上游比本地早停最多将近 1 天。
//
// 用到容差的地方：RenewPeriods（先读上游到期日、判断要不要续、估期数——V10、老财务、通用上游都走）、
// RenewOneByOne（一期一期续时每期重读后判断够没够——V10、老财务）、RenewVerify（通用上游续完核对）。
// 上游一期很短（按小时、按天）时容差收到半期，免得续 1 天被当成「已经够了」。
const (
	RenewTolerance      = 24 * time.Hour
	RenewToleranceExact = time.Hour
)

// RenewAheadMonthsMax 上游到期比本地新到期还晚超过这么多个月，当成读错了（复查 N4）：转待人工、告警，
// 不按「上游已经够了」悄悄不续——那样任务显示成功、没有告警，上游却按真实到期日先停机。
//
// 为什么是 36 个月：上游正当地领先本地，最多也就领先一期上游周期——运营在上游开了自动续费（提前续了一期）、
// 商品参数把上游周期配得比本地长（本地月付、上游年付）、以前多续过一期。三种转售插件里最长的上游周期是三年
// （老财务 triennially），领先超过三年就解释不了。读错的情况则都远得离谱：毫秒当成秒是几万年以后。
// 运营真在上游一次预付了三年以上的，每次本地续费都会转一条待人工，关掉即可（告警里写着原因）。
const RenewAheadMonthsMax = 36

// CheckUpstreamDue 上游到期日可不可信：比本地新到期 until 晚超过 RenewAheadMonthsMax 个月，返回包着
// ErrNeedsManual 的错误。插件读到上游到期日之后、判断「已经够了」之前调。
func CheckUpstreamDue(due, until time.Time) error {
	if limit := until.AddDate(0, RenewAheadMonthsMax, 0); due.After(limit) {
		return fmt.Errorf("%w：上游到期 %s 比本地新到期 %s 晚 %d 个月以上，不像真的（到期日的单位、格式读错了？），"+
			"不按「上游已经够了」处理，请到上游核对", ErrNeedsManual, due.Format("2006-01-02 15:04"), until.Format("2006-01-02 15:04"), RenewAheadMonthsMax)
	}
	return nil
}

// RenewPeriods 从上游到期时间 from 起要加几期才够到 target.Until；at(n) 给出 from 加 n 期后的时间
// （从 from 直接算，不逐期累加，免得月底日期逐月漂移）。返回期数和推算的新到期时间。
//
// 「够到」留容差（见 RenewTolerance / RenewToleranceExact）：不早于 Until 减容差就算够，所以 from 只比 Until 早一点点时返回 0。
// 超过上限（见 RenewLagMonthsMax / RenewPeriodsMax）返回包着 ErrNeedsManual 的错误。
func RenewPeriods(from time.Time, target RenewTarget, at func(n int) time.Time) (int, time.Time, error) {
	until := target.Until
	if !from.Before(until) {
		return 0, from, nil
	}
	step := at(1).Sub(from)
	if step <= 0 {
		return 0, from, fmt.Errorf("%w：上游一期的时长算不出来，没法按期续", ErrNeedsManual)
	}
	need := until.Add(-target.tolerance(step))
	if !from.Before(need) {
		return 0, from, nil
	}
	localFrom := target.LocalFrom
	if localFrom.IsZero() || localFrom.After(until) {
		localFrom = until
	}
	if floor := localFrom.AddDate(0, -RenewLagMonthsMax, 0); from.Before(floor) {
		return 0, from, fmt.Errorf("%w：上游到期 %s 比本地这次续费前的到期 %s 还早 %d 个月以上（本地新到期 %s），"+
			"不像正常的落后（上游到期日读错了，还是上游早就停了？），按它补要多续很多期，不自动续",
			ErrNeedsManual, from.Format("2006-01-02 15:04"), localFrom.Format("2006-01-02 15:04"),
			RenewLagMonthsMax, until.Format("2006-01-02 15:04"))
	}
	for n := 1; ; n++ {
		t := at(n)
		if !t.After(at(n - 1)) {
			return 0, from, fmt.Errorf("%w：上游一期的时长算不出来，没法按期续", ErrNeedsManual)
		}
		if !t.Before(need) {
			return n, t, nil
		}
		if n >= RenewPeriodsMax {
			return 0, from, fmt.Errorf("%w：上游到期 %s，本地新到期 %s，上游一期约 %s，要续超过 %d 期才够，"+
				"超过一次自动续的上限（每期都要单独下单），请在上游手工续",
				ErrNeedsManual, from.Format("2006-01-02 15:04"), until.Format("2006-01-02 15:04"), stepText(step), RenewPeriodsMax)
		}
	}
}

// stepText 一期多长（报错用）。
func stepText(d time.Duration) string {
	if d >= 24*time.Hour {
		return fmt.Sprintf("%d 天", int(d.Hours()/24))
	}
	if d >= time.Hour {
		return fmt.Sprintf("%d 小时", int(d.Hours()))
	}
	return d.String()
}

// RenewSettleDelays 续完重读上游到期日、还没往后走时，隔多久再读一次（复查第四轮 N-1）。
//
// 上游可能是异步处理续费的：本平台作为上游开了消息队列时，付完款由后台消费者去延长到期时间，下游马上读常常还是
// 旧值。没往后走就先隔一两秒再读，读到往后走了就算续上；这几次都还没变，才按「到期日没往后走」转待人工。
// 一次续费同步里所有这类等待加起来不超过这些间隔之和（10 秒），不会让续费任务卡很久。测试会改短。
var RenewSettleDelays = []time.Duration{time.Second, 2 * time.Second, 2 * time.Second, 2 * time.Second, 3 * time.Second}

// settleBudget 一次续费同步里「等到期日往后走」还能等多久。
type settleBudget struct{ left time.Duration }

func newSettleBudget() *settleBudget {
	var sum time.Duration
	for _, d := range RenewSettleDelays {
		sum += d
	}
	return &settleBudget{left: sum}
}

// ReadAdvanced 续完以后重读上游到期日：马上读一次，没往后走（不晚于 before）就按 RenewSettleDelays 隔一会儿再读，
// 往后走了就返回；等满上限还没变，返回最后读到的值（调用方判成「没往后走」）。读失败马上返回错误，ctx 结束返回 ctx 的错误。
func ReadAdvanced(ctx context.Context, before time.Time, read func() (time.Time, error)) (time.Time, error) {
	return readAdvanced(ctx, before, read, newSettleBudget())
}

func readAdvanced(ctx context.Context, before time.Time, read func() (time.Time, error), budget *settleBudget) (time.Time, error) {
	got, err := read()
	for i := 0; err == nil && !got.After(before) && i < len(RenewSettleDelays); i++ {
		d := RenewSettleDelays[i]
		if d > budget.left {
			d = budget.left
		}
		if d <= 0 {
			break
		}
		budget.left -= d
		timer := time.NewTimer(d)
		select {
		case <-ctx.Done():
			timer.Stop()
			return got, ctx.Err()
		case <-timer.C:
		}
		got, err = read()
	}
	return got, err
}

// RenewOneByOne 一期一期续（复查第三轮 S-B）：每在上游续一期，就重读一次上游到期日，够了就停，不够再续下一期。
//
// 不按「一期多长」推算好 n 期一口气续完：推算的一期和上游实际续的一期不一定一样长。V10 续费价目里的时长是按上游
// 当前到期时间的日历算的下一期长度（strtotime('+N month', due_time) - due_time），只对第一期准，第二期起月底天数就变了；
// 上游机器过期或暂停后续费又从当前时间起算（#40 调研，开源 V10 10.4.6）。老财务按日历月估，上游实际怎么加没有文档。
// 按推算续可能多续一整期，续到一半失败后重试也可能白多续一期。每期重读以后，上游怎么算一期都不要紧，续的期数正好够。
// 一次只能续一期的插件（V10、老财务）用它。
//
//   - from：续之前读到的上游到期日（调用方已经做过 CheckUpstreamDue、判断过不是「明显已经够了」）；
//   - at：按价目推算的一期，只用来定容差、事先估期数（估出来超上限的一期都不续，见 RenewPeriods），不决定续几期；
//   - read：重读上游到期日；renewOne：在上游续一期（下单 + 付款）。续完的重读走 ReadAdvanced 的等待：
//     上游异步处理续费时隔一两秒再读，整个同步合计最多等 10 秒（复查第四轮 N-1）。
//
// 次数上限：估的期数 + 1，且不超过 RenewPeriodsMax。估的一期和上游实际的一期（日历月长短不一，或者上游真按固定天数）
// 在 60 期以内差不到一期，续到上限还不够，说明上游没按预期延期，转待人工，不接着续。续完一期后重读失败：停下返回错误（任务重试时先读再续，不会重复续）。
// 等过之后到期日仍没往后走：转待人工——付款可能没生效、或者上游迟迟不更新到期日，接着续会白续。
// target.StillWanted 说不用再续了：停下，返回已经续上的期数和原因（RenewOutcome.Stopped），不算错误。
func RenewOneByOne(ctx context.Context, from time.Time, target RenewTarget, at func(n int) time.Time,
	read func() (time.Time, error), renewOne func() error) (*RenewOutcome, error) {
	est, _, err := RenewPeriods(from, target, at)
	if err != nil {
		return nil, err
	}
	if est == 0 {
		return &RenewOutcome{UpstreamBefore: from, UpstreamAfter: from}, nil
	}
	need := target.Until.Add(-target.tolerance(at(1).Sub(from)))
	limit := est + 1
	if limit > RenewPeriodsMax {
		limit = RenewPeriodsMax
	}
	due := from
	budget := newSettleBudget()
	for n := 1; n <= limit; n++ {
		why, err := target.AskStillWanted(ctx)
		if err != nil {
			return nil, fmt.Errorf("在上游续第 %d 期之前没查到本地现在的状态，停下不再续（重试时先读再续）: %w", n, err)
		}
		if why != "" {
			return &RenewOutcome{UpstreamBefore: from, Periods: n - 1, UpstreamAfter: due, Stopped: why}, nil
		}
		if err := renewOne(); err != nil {
			return nil, fmt.Errorf("在上游续第 %d 期失败（前 %d 期已续上，重试时先读到期日再续）: %w", n, n-1, err)
		}
		next, err := readAdvanced(ctx, due, read, budget)
		if err != nil {
			return nil, fmt.Errorf("在上游续完第 %d 期后重读到期日失败，停下不再续（重试时先读再续）: %w", n, err)
		}
		if !next.After(due) {
			return nil, fmt.Errorf("%w：在上游续了第 %d 期，等了一会儿上游到期日仍没往后走（续之前 %s，现在 %s），确认不了续上没有，不再接着续",
				ErrNeedsManual, n, due.Format("2006-01-02 15:04"), next.Format("2006-01-02 15:04"))
		}
		if err := CheckUpstreamDue(next, target.Until); err != nil {
			return nil, err
		}
		due = next
		if !due.Before(need) {
			return &RenewOutcome{UpstreamBefore: from, Periods: n, UpstreamAfter: due}, nil
		}
	}
	return nil, fmt.Errorf("%w：上游到期原来 %s，在上游续了 %d 期到 %s，还不够本地新到期 %s（上游一期比价目短？），不再接着续",
		ErrNeedsManual, from.Format("2006-01-02 15:04"), limit, due.Format("2006-01-02 15:04"), target.Until.Format("2006-01-02 15:04"))
}

// RenewVerify 一次调用就续好几期的插件（通用上游）续完后重读上游到期日核对（复查第三轮 S-B；got 用 ReadAdvanced 读，
// 上游异步处理续费时会等一会儿再判，复查第四轮 N-1）：
// 到期日没往后走、或者续完还不够（够不够的口径同 RenewPeriods，含容差），返回包着 ErrNeedsManual 的错误——
// 付款可能没生效、上游没按期数续、或者不马上更新到期日，自动再续可能白续，交给人核对。
// 比预计的还晚（上游机器已过期、从今天起续）不算对不上。
func RenewVerify(before, got time.Time, periods int, target RenewTarget, at func(n int) time.Time) error {
	if !got.After(before) {
		return fmt.Errorf("%w：在上游续了 %d 期，等了一会儿重读上游到期日仍没往后走（续之前 %s，现在 %s），确认不了续上没有",
			ErrNeedsManual, periods, before.Format("2006-01-02 15:04"), got.Format("2006-01-02 15:04"))
	}
	if got.Before(target.Until.Add(-target.tolerance(at(1).Sub(before)))) {
		return fmt.Errorf("%w：在上游续了 %d 期，重读上游到期 %s，还不够本地新到期 %s（上游没按期数续上？），没再自动续",
			ErrNeedsManual, periods, got.Format("2006-01-02 15:04"), target.Until.Format("2006-01-02 15:04"))
	}
	return CheckUpstreamDue(got, target.Until)
}

// tolerance 一期时长为 step 时的容差：这个目标的容差（没设按 RenewTolerance）和半期取小的。
func (t RenewTarget) tolerance(step time.Duration) time.Duration {
	base := t.Tolerance
	if base <= 0 {
		base = RenewTolerance
	}
	if half := step / 2; half < base {
		return half
	}
	return base
}

// MonthsStep 按月数算一期（上游周期是 m 个月）。
func MonthsStep(from time.Time, months int) func(int) time.Time {
	return func(n int) time.Time { return from.AddDate(0, n*months, 0) }
}

// DurationStep 按固定时长算一期（上游价目给的是秒数）。
func DurationStep(from time.Time, d time.Duration) func(int) time.Time {
	return func(n int) time.Time { return from.Add(time.Duration(n) * d) }
}
