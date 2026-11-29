package pricing_service

import (
	"context"
	"sort"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// 计费周期枚举的**唯一定义**。
//
// 在此之前同一个整型在三处有三套含义：cycleDiscount 认 1..6（5=biennially
// 0.80 / 6=triennially 0.75），order_service.mapBillingCycle 认 1..5（5=hourly），
// cart_service.billingCycleName 只认 1..4、其余一律回落 "monthly"。
// 于是购物车里一条 billing_cycle=5 的明细：计价按 0.80 打折，落库写成
// "monthly" —— 用户按八折买到了一个月的服务。
//
// 现在整型口径以本表为准：只有下面这些值合法，别的一律拒绝，
// 不再有"落回月付"的静默降级。biennially / triennially 这两个方案侧存在的
// 周期没有对应整型（HTTP 契约从来没给过它们编号），因此下单/购物车路径
// 走不到它们，也就不会出现"按两年折扣买一个月"。
var cycleNames = map[int32]string{
	1: "monthly",
	2: "quarterly",
	3: "semi_annually",
	4: "annually",
	5: "hourly", // 小时计费：价格取方案 base_price，不进周期折扣表
}

// knownCycles 合法的计费周期整型集合。
//
// **这里刻意没有折扣系数表。** 方案的 base_price 语义是「该周期的成交价」：
// 库里 billing_cycle='annually' 的方案 base_price 就是整年价（1200.00），
// 'monthly' 的是月价，'hourly' 的是每小时价。再乘一个「年付 0.85」的周期折扣，
// 等于把运营在填 1200 时已经算进去的长周期优惠又打了一遍 —— 客户实付 1020，
// 长周期商品长期少收钱。2026-08-24 按产品决策去掉该系数（P-01 方案 A）。
//
// 「买得多再便宜」这个维度仍然存在，但由**续费周期数**折扣表达
// （renewal_preview.go 的 periodsDiscount / service_instance_service.applyCycleDiscount），
// 作用对象是「买 N 个周期」而不是「周期本身有多长」，两者不重复。
//
// hourly 也必须在集合里：缺席会让 isKnownCycle 返回 false，
// 于是 hourly 实例的升配预览、hourly 商品的试算全部报 InvalidBillingCycle。
var knownCycles = map[int32]struct{}{
	1: {}, // monthly
	2: {}, // quarterly
	3: {}, // semi_annually
	4: {}, // annually
	5: {}, // hourly
}

// CycleName 周期整型 → 落库字符串。0（未指定）与未知值返回 false。
func CycleName(c int32) (string, bool) {
	n, ok := cycleNames[c]
	return n, ok
}

// CycleCode 落库字符串 → 周期整型；未知（含空串、biennially/triennially）返回 0。
func CycleCode(name string) int32 {
	for c, n := range cycleNames {
		if n == name {
			return c
		}
	}
	return 0
}

// cycleAliases 历史/展示写法 → 规范值。
//
// 库里落的一直是 cycleNames 那几个规范值，但周期字符串还从三个地方流进来：
// 运营在官网模板里手填的 "月"/"年"、service_instance 早期写入的 half_yearly/6m、
// 以及出账引擎认的 yearly/year。各处此前各带一张别名表且互不相同
// （service_instance_service/mapper.go 认 1m/3m/6m/1y，billing_engine 认 yearly/year，
// sitecms 认中文），同一个 "6m" 在一处是半年、在另一处回落成月付。
// 别名一律在这里收口，新增写法只改这一张表。
var cycleAliases = map[string]string{
	"month": "monthly", "1m": "monthly", "月": "monthly", "monthly": "monthly",
	"quarter": "quarterly", "3m": "quarterly", "季": "quarterly", "季度": "quarterly", "quarterly": "quarterly",
	"half_yearly": "semi_annually", "halfyearly": "semi_annually", "semiannually": "semi_annually",
	"6m": "semi_annually", "半年": "semi_annually", "semi_annually": "semi_annually",
	"yearly": "annually", "year": "annually", "annual": "annually", "1y": "annually",
	"年": "annually", "annually": "annually",
	"hour": "hourly", "1h": "hourly", "小时": "hourly", "hourly": "hourly",
}

// NormalizeCycle 把任意历史写法归一到 cycleNames 的规范值；认不出返回空串。
func NormalizeCycle(name string) string {
	return cycleAliases[strings.ToLower(strings.TrimSpace(name))]
}

// CycleCodeLoose 同 CycleCode，但先过一遍别名表（"月"/"6m"/"yearly"…）。
// 面向用户输入/历史数据的入口用它；库里已经是规范值的地方用 CycleCode 即可。
func CycleCodeLoose(name string) int32 {
	return CycleCode(NormalizeCycle(name))
}

// isKnownCycle 周期是否合法。
// cycle=0 表示调用方没指定周期，视为合法（由 ResolvePlan 去挑方案）；
// 不在集合内的周期返回 false，由调用方拒绝，不再静默放行。
func isKnownCycle(cycle int32) bool {
	if cycle == 0 {
		return true
	}
	_, ok := knownCycles[cycle]
	return ok
}

// PlanResolution 一次「商品 + 用户选的周期 + 计费方式」定位到的计价方案。
//
// BillingType / BillingCycle 一律取自方案本身，**不接受用户输入**：
// 这两个字段决定服务实例怎么续费、出账引擎怎么收钱，让请求方指定
// 等于让用户自选计费方式（把 prepaid 商品下成 postpaid = 先用后付且永不出账）。
type PlanResolution struct {
	Plan         *entity.PricingPlan
	BillingType  string // 落 order_item.billing_type
	BillingCycle string // 落 order_item.billing_cycle
	CycleCode    int32  // 传给 CalculatePrice 的周期整型（0=不打折）
}

// ResolvePlan 校验用户选的计费周期与计费方式，并定位该商品对应的计价方案。
//
// 规则：
//   - 周期整型必须是 cycleNames 里的合法值（0 = 未指定）；
//   - 用户选的周期必须真的有对应方案，命中不了就是「这个商品不卖这个周期」，
//     直接拒绝。此前的实现是层层回退（先去掉 cycle 过滤、再去掉 billing_type
//     过滤），结果拿月付方案的价配上年付的 0.85 折扣 —— 卖出一年的服务
//     只收 0.85 个月的钱；
//   - billing_cycle 为空的方案视为**隐式月付**（下游一律
//     COALESCE(billing_cycle,'monthly')），因此只有 monthly 能落到它上面，
//     季付/半年/年付/小时必须有各自声明周期的方案。
//
// requestedBillingType（1 prepaid / 2 postpaid / 3 one_time，0=未指定）怎么用：
//
//   - **没选周期时是硬过滤**。这一步不能省：一个商品常常既有 postpaid 的小时
//     方案、又有 prepaid 的包周期方案，只按 priority 挑的话「按量付费 + 不选周期」
//     会落到 priority 更高的那张 prepaid 月付方案上 —— 用户按小时价下的单，
//     落库成包月，出账引擎再也不会按小时扣（实测商品 1：prepaid monthly 99.00
//     priority 10，postpaid hourly 0.50 priority 5，不过滤时按量付费拿到的是
//     那张 99 元的月付方案）。指定了计费方式却一张方案都没有，直接拒绝，
//     绝不换一种计费方式成交。
//   - **选了周期时只作同周期内的择优**。周期是更强的信号：用户点的就是商品
//     详情页上列出来的那一档。同一周期下有多张方案时优先取计费方式匹配的那张，
//     没有匹配的就用该周期 priority 最高的那张 —— 而不是把整个请求打回。
//     把它也做成硬过滤会误伤所有「调用方自己猜 billing_type」的入口
//     （官网试算按最低价那张方案猜、升降配预览写死 prepaid），
//     那些地方猜错时用户看到的是"周期非法"，而商品明明在卖这个周期。
//
// 无论走哪条分支，**落库的 billing_type / billing_cycle 一律取自选中的方案**
// （见 resolutionOf），从不采信请求里的值。
func (s *PricingService) ResolvePlan(ctx context.Context, productID int64, requestedCycle, requestedBillingType int32) (*PlanResolution, int) {
	if productID <= 0 {
		return nil, code.InvalidProductId
	}
	cycleName := ""
	if requestedCycle != 0 {
		n, ok := CycleName(requestedCycle)
		if !ok {
			hlog.CtxWarnf(ctx, "ResolvePlan: 非法计费周期 %d product_id=%d", requestedCycle, productID)
			return nil, code.InvalidBillingCycle
		}
		cycleName = n
	}
	typeName := ""
	if requestedBillingType != 0 {
		if typeName = billingTypeIntToStr(requestedBillingType); typeName == "" {
			hlog.CtxWarnf(ctx, "ResolvePlan: 未知计费方式 %d product_id=%d", requestedBillingType, productID)
			return nil, code.PricingPlanNotFound
		}
	}

	statusEnabled := int32(1)
	resp := s.pricingRepo.ListPricingPlan(ctx, &repo.ListPricingPlanReq{
		ProductId: productID,
		Status:    &statusEnabled,
	})
	if resp == nil || len(resp.List) == 0 {
		return nil, code.PricingPlanNotFound
	}

	// 方案已按 priority DESC, id ASC 排好；下面每个分桶都保序，取首个即最优。
	var (
		byCycle     = map[string][]*entity.PricingPlan{}
		genericPlan []*entity.PricingPlan // 没声明周期的方案 = 隐式月付
		all         = make([]*entity.PricingPlan, 0, len(resp.List))
	)
	for i := range resp.List {
		p := &resp.List[i]
		all = append(all, p)
		if c := string(p.BillingCycle); c == "" {
			genericPlan = append(genericPlan, p)
		} else {
			byCycle[c] = append(byCycle[c], p)
		}
	}

	// 没选周期：按计费方式硬过滤，周期取选中方案自己的。
	if cycleName == "" {
		if typeName == "" {
			return resolutionOf(all[0]), code.PricingSuccess
		}
		if p := firstOfType(all, typeName); p != nil {
			return resolutionOf(p), code.PricingSuccess
		}
		hlog.CtxWarnf(ctx, "ResolvePlan: product_id=%d 不提供 %s 计费方式（在售方案 %d 张）",
			productID, typeName, len(all))
		return nil, code.PricingPlanNotFound
	}

	candidates := byCycle[cycleName]
	if cycleName == "monthly" && len(genericPlan) > 0 {
		// 两个分桶各自有序，直接拼接出来的整体**不再有序**：
		// 结果是「声明了 monthly 的方案（按 priority 降序）」后面接
		// 「未声明周期的隐式月付方案（按 priority 降序）」，
		// 于是一张 priority=1 的 monthly 方案会排在 priority=100 的隐式月付方案前面。
		// 下面 candidates[0] 取的就不是最优方案 —— 运营调高 priority 想让某张方案生效，
		// 月付这一档却纹丝不动，用户按另一张方案的价成交。
		//
		// 另外必须拷贝再拼：append 到 byCycle[cycleName] 上有可能就地写进
		// 那个切片的底层数组，把分桶本身弄脏。
		merged := make([]*entity.PricingPlan, 0, len(candidates)+len(genericPlan))
		merged = append(merged, candidates...)
		merged = append(merged, genericPlan...)
		sort.SliceStable(merged, func(i, j int) bool {
			if merged[i].Priority != merged[j].Priority {
				return merged[i].Priority > merged[j].Priority
			}
			return merged[i].Id < merged[j].Id
		})
		candidates = merged
	}
	if len(candidates) == 0 {
		hlog.CtxWarnf(ctx, "ResolvePlan: product_id=%d 不提供 %s 周期（在售周期 %v，另有未声明周期的方案 %d 张）",
			productID, cycleName, cycleKeys(byCycle), len(genericPlan))
		return nil, code.InvalidBillingCycle
	}
	// 同周期内优先取计费方式匹配的那张，没有就用 priority 最高的。
	if typeName != "" {
		if p := firstOfType(candidates, typeName); p != nil {
			return resolutionOf(p), code.PricingSuccess
		}
		hlog.CtxInfof(ctx, "ResolvePlan: product_id=%d %s 周期下没有 %s 方案，按该周期 priority 最高的 %s 方案计价",
			productID, cycleName, typeName, candidates[0].BillingType)
	}
	return resolutionOf(candidates[0]), code.PricingSuccess
}

// firstOfType 返回首个 billing_type 匹配的方案（入参已按 priority 排序）。
func firstOfType(plans []*entity.PricingPlan, billingType string) *entity.PricingPlan {
	for _, p := range plans {
		if p.BillingType == billingType {
			return p
		}
	}
	return nil
}

// resolutionOf 按方案自身的口径组装结果（周期整型认不出来时按 0 = 不打折）。
func resolutionOf(plan *entity.PricingPlan) *PlanResolution {
	cycle := string(plan.BillingCycle)
	return &PlanResolution{
		Plan:         plan,
		BillingType:  plan.BillingType,
		BillingCycle: cycle,
		CycleCode:    CycleCode(cycle),
	}
}

func cycleKeys(m map[string][]*entity.PricingPlan) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}
