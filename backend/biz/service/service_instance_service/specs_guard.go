package service_instance_service

import (
	"Printf/backend_template/biz/service/specrules"
	"context"
	"fmt"
	"sort"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/errdetail"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/specrule"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"google.golang.org/protobuf/types/known/structpb"
)

// specs 白名单校验（C-02）：变配走 validateChangeSpecs，新购走 ValidatePurchaseSpecs。
//
// 升/降配接口以前把用户提交的整个 specs 直接写进 service_instances.specs：
// 用户可以塞任意键（例如 traffic_limit / bandwidth_limit 这类由计费侧读取的
// 配额键），从而绕过配额；也可以塞商品根本没有的规格。
//
// 这里的策略是白名单 fail-closed：
//   - spec_code 必须出现在**本次实际成交的那张计价方案**的 pricing_items，
//     或商品自己的 spec_templates.code 中（select 型规格如 os/image
//     在 pricing_items 里没有单价，只存在于 spec_templates）；
//   - 以 _limit 结尾的键一律拒绝（配额键只能由服务端写）；
//   - 以 _ 开头的内部键**静默丢弃**（不是拒绝，见 validateChangeSpecs）；
//   - 取不到商品的规格定义时拒绝，绝不放行。

// allowedSpecCodes 返回商品允许由用户提交的 spec_code 集合。
//
// plan 是**本次请求实际成交的那张计价方案**（ResolvePlan 的结果），由调用方传入。
//
// 为什么不能像以前那样自己 FindActivePlanByProduct：那个函数取的是"该商品
// priority 最高的在售方案"，和本次成交的方案常常不是同一张。同一个商品在不同
// 周期/计费方式下会挂不同的方案，而 pricing_items 是**挂在方案上**的：
//   - 年付方案有 cpu/mem/disk 三项，小时方案只有 cpu —— 按最高优先级的年付方案
//     算白名单，用户下小时单时能塞进 disk，落进快照后开通侧照做，白得一块盘；
//   - 反过来，priority 最高的那张方案条目更少时，用户在另一张方案上买合法规格
//     会被判"未知 spec_code"，正常下单直接失败。
//
// plan 为 nil 时退回旧行为（priority 最高的在售方案）——调用方定位不到方案的
// 情况本身就该在它那一侧拒绝，这里只是不让白名单变成空集（空集 = 全部放行的反面：
// 一律拒绝，见调用方对 len(allowed)==0 的处理）。
//
// disabled 是其中运营已经停用的（spec_code → 名称）。它们仍在白名单里，因为老机器上可能带着；
// 能不能用由调用方定：新购一律不行，变配只拦这次新加或改动的，见 refuseDisabledSpecs。
func allowedSpecCodes(ctx context.Context, productID int64, plan *entity.PricingPlan) (allowed map[string]struct{}, disabled map[string]string) {
	allowed, disabled = make(map[string]struct{}, 16), map[string]string{}
	if productID <= 0 {
		return allowed, disabled
	}

	pricingRepo := repo.NewPricingRepo()
	if plan == nil {
		plan = pricingRepo.FindActivePlanByProduct(ctx, productID)
	}
	if plan != nil {
		for _, it := range pricingRepo.ListItemsByPlan(ctx, plan.Id) {
			if it.SpecCode != "" {
				allowed[it.SpecCode] = struct{}{}
			}
		}
	}

	specRepo := repo.NewSpecRepo()
	if resp := specRepo.ListSpecTemplate(ctx, &repo.ListSpecTemplateReq{ProductId: productID}); resp != nil {
		enabled := map[string]bool{}
		for i := range resp.List {
			t := &resp.List[i]
			if t.Code == "" {
				continue
			}
			allowed[t.Code] = struct{}{}
			if t.Status == 1 {
				enabled[t.Code] = true
			} else {
				disabled[t.Code] = t.Name
			}
		}
		for c := range enabled { // 同一个编码既有停用的又有启用的，算启用
			delete(disabled, c)
		}
	}
	// 云商品的购买页还会把选中的镜像（os）和插件声明的客户参数（主机名/密码等）
	// 一并放进 specs —— 这些不是计价项也不是规格模板，但是开通时插件要读的，同样放行。
	if fields, driven := customerParamFields(ctx, productID); driven {
		allowed["os"] = struct{}{}
		delete(disabled, "os")
		for _, f := range fields {
			if f.Key != "" {
				allowed[f.Key] = struct{}{}
				delete(disabled, f.Key)
			}
		}
	}
	return allowed, disabled
}

// RefuseDisabledSpecs 问价用：specs 里有已停用的规格就拒，和随后下单同一个判定。填 0 的就地删掉。
func RefuseDisabledSpecs(ctx context.Context, productID int64, specs map[string]any) int {
	_, disabled := allowedSpecCodes(ctx, productID, nil)
	return refuseDisabledSpecs(ctx, productID, disabled, nil,
		func(k string) (any, bool) { v, ok := specs[k]; return v, ok }, func(k string) { delete(specs, k) })
}

// refuseDisabledSpecs 拦下客户提交的已停用规格。停用的规格不查取值、方案里多半也没有它的价，
// 放过去就是不收钱、还原样发给上游。current 是机器现在的规格（新购传 nil），和它一样的不算改动。
//
// 填 0 等于没选，**就地删掉**不拒：没重新同步过的下级、开着的老页面会原样带上「不加」。
func refuseDisabledSpecs(ctx context.Context, productID int64, disabled map[string]string, current map[string]any, get func(key string) (any, bool), drop func(key string)) int {
	had := specrule.SelectionOf(current)
	var names []string
	for key, name := range disabled {
		v, ok := get(key)
		if !ok {
			continue
		}
		s := specrule.Str(v)
		old, has := had[key]
		if has && specrule.SameValue(old, s) {
			continue
		}
		if s == "" || specrule.SameValue(s, "0") {
			if !has { // 机器上原来有的，填 0 是退掉它，照常往下走
				drop(key)
			}
			continue
		}
		if name == "" {
			name = key
		}
		names = append(names, "「"+name+"」")
	}
	if len(names) == 0 {
		return code.Success
	}
	sort.Strings(names)
	hlog.CtxWarnf(ctx, "specs rejected: disabled spec %v (product_id=%d)", names, productID)
	errdetail.Set(ctx, strings.Join(names, "、")+"已经停售，请刷新页面重新选择配置")
	return code.InvalidSpecs
}

// customerParamFields 商品的开通插件声明的客户级参数（下单时由客户填写，如 SSL 的证书域名）。
// driven 表示商品挂了开通驱动（非手动开通）；插件没注册时 fields 为空但 driven 仍为真。
func customerParamFields(ctx context.Context, productID int64) (fields []plugin.ConfigField, driven bool) {
	// 含已删除的商品：变配校验给已有实例用，商品删了也要认得镜像（os）和客户参数，否则正常的变配被当成非法规格拒掉
	product := repo.NewProductRepo().FindByIDIncludingDeleted(ctx, productID)
	if product == nil || product.ResourceTypeId <= 0 {
		return nil, false
	}
	rt := repo.NewCloudResourceTypeRepo().FindByID(ctx, product.ResourceTypeId)
	if rt == nil || rt.ProvisionerType == "" || rt.ProvisionerType == "manual" {
		return nil, false
	}
	if p, ok := plugin.Get(rt.ProvisionerType); ok {
		fields = p.Manifest().CustomerParamSchema
	}
	return fields, true
}

// missingRequiredParams 返回必填却没填（缺键、nil、去掉首尾空白后为空）的客户级参数的显示名。
func missingRequiredParams(fields []plugin.ConfigField, specs map[string]any) []string {
	var missing []string
	for _, f := range fields {
		if !f.Required || f.Key == "" {
			continue
		}
		v, ok := specs[f.Key]
		if ok && v != nil && strings.TrimSpace(fmt.Sprint(v)) != "" {
			continue
		}
		label := f.Label
		if label == "" {
			label = f.Key
		}
		missing = append(missing, label)
	}
	return missing
}

// validateChangeSpecs 校验用户提交的变配 specs，非法时返回错误码。
//
// **就地修改 specs**：以 _ 开头的内部键会被删掉。调用方后续用的就是这份
// 清洗过的 specs（计价、落库、快照都基于它），所以清洗必须发生在这里，
// 而不是各调用点各洗一遍。
//
// current 是实例当前的规格：显示条件与组合规则都要按「当前 ∪ 提交」的完整配置判断。
// 以前显示条件只看提交的那几个键——只改带宽时请求里没有 line_id，按线路出的带宽档
// （bw_l2 的条件是 line_id=2）被判成「条件不满足」当没提交，用户怎么改都没反应。
func validateChangeSpecs(ctx context.Context, productID int64, plan *entity.PricingPlan, current any, specs *structpb.Struct) int {
	if specs == nil || len(specs.GetFields()) == 0 {
		return code.InvalidSpecs
	}
	allowed, disabled := allowedSpecCodes(ctx, productID, plan)
	if len(allowed) == 0 {
		// 商品既没有计价条目也没有规格模板 = 运营根本没给它配可变更的规格。
		// 这跟"用户填了个不存在的 spec_code"是两回事：前者是配置缺失，
		// 用户怎么改都不会对，提示必须指向"联系客服/该商品不支持变配"，
		// 而不是"规格配置非法"那种让用户回去反复试的文案。
		hlog.CtxWarnf(ctx, "change specs rejected: no spec definition for product_id=%d", productID)
		return code.VMSpecsNotConfigurable
	}
	existing, _ := current.(map[string]any)
	planID := int64(0)
	if plan != nil {
		planID = plan.Id
	}
	// 显示条件不满足的规格当没提交（与新购同一裁决），条件按合并后的完整配置算
	if _, vc := specrules.ArrangeChange(ctx, productID, planID, existing, specs); vc != code.Success {
		return vc
	}
	for key := range specs.GetFields() {
		// _ 前缀是服务端自用的内部键（开通渠道回写的中间态等）。
		// 用户端提交上来的对象常常是"把详情接口拿到的 specs 原样回传 + 改两个值"，
		// 里面自然带着这些键 —— 拒绝的话正常的变配会全军覆没。
		// 但也不能让用户改：静默丢弃，以库里那份为准。
		if strings.HasPrefix(key, "_") {
			delete(specs.GetFields(), key)
			continue
		}
		// 配额键（*_limit）只由服务端写入，用户提交一律拒绝
		if strings.HasSuffix(key, "_limit") {
			hlog.CtxWarnf(ctx, "change specs rejected: quota key %q not writable by user (product_id=%d)", key, productID)
			return code.InvalidSpecs
		}
		if _, ok := allowed[key]; !ok {
			hlog.CtxWarnf(ctx, "change specs rejected: unknown spec_code %q (product_id=%d)", key, productID)
			return code.InvalidSpecs
		}
	}
	if vc := refuseDisabledSpecs(ctx, productID, disabled, existing,
		func(k string) (any, bool) { v, ok := specs.GetFields()[k]; return v.AsInterface(), ok },
		func(k string) { delete(specs.GetFields(), k) }); vc != code.Success {
		return vc
	}
	// 剔掉内部键之后什么都不剩 = 这次请求没有任何实际变更
	if len(specs.GetFields()) == 0 {
		return code.InvalidSpecs
	}
	// 取值本身与组合规则（只追究本次改动的规格，见 specrules.CheckChange）
	return specrules.CheckChange(ctx, productID, existing, specs.AsMap())
}

// ValidatePurchaseSpecs 新购路径（order_service.CreateOrder / cart_service.Checkout）
// 落 order_items.specs_snapshot 前的白名单校验，规则与变配同源。
//
// 变配早就有这道闸（C-02），新购一直没有 —— 而 specs_snapshot 正是开通时原样
// 写进 service_instances.specs 的那份数据，等于用户在下单接口上就能塞任意键：
//   - `*_limit` 配额键（traffic_limit / bandwidth_limit / ip_limit）由计费与
//     进阶运维接口直接读取，下单时塞一个 ip_limit=100 就白得 100 个附加 IP 配额，
//     而变配接口上同一个键是被明确拒绝的 —— 拦了后门没拦正门；
//   - 商品根本没有的规格键会一路带进实例快照，把对账/退款时"当时买了什么"污染掉。
//
// **就地清洗**：以 _ 开头的内部键（_addons 增值服务明细、_domain_id 部署区域）
// 一律删除，与 validateChangeSpecs 同一处置。这两个键由 CreateOrder / Checkout
// 在本函数之后自己写进快照，用户传的那份必须先被剔掉，否则伪造的 _addons
// 会让订单里凭空多出增值服务（开通时照发货、但一分钱没收），
// 伪造的 _domain_id 能把机器开到没买的资源域上。
//
// 与变配的差别是没提交的规格：新购允许什么都不选（纯基础价方案的商品本来就没有可选项），
// 但要收费的、必填的规格没交时要补上默认值，补不了就拒（specrules.PreparePurchase）；
// 一旦提交了任何业务键，就必须全部落在白名单里，取不到规格定义时一律拒绝。
//
// 返回 Success 时 specs 已经是规范写法，**调用方必须拿这一份去计价和落快照**。
func ValidatePurchaseSpecs(ctx context.Context, productID int64, plan *entity.PricingPlan, specs map[string]any) int {
	for key := range specs {
		if strings.HasPrefix(key, "_") {
			hlog.CtxWarnf(ctx, "purchase specs: drop internal key %q (product_id=%d)", key, productID)
			delete(specs, key)
		}
	}
	// 插件声明为必填的客户级参数（如 SSL 的证书域名）必须在下单时就有值。
	// 以前只有购买页前端拦，接口直接下单（开放 API、兼容接口、管理端代客下单）
	// 漏填也能建单收款，到开通那一步才失败。放在「空 specs 放行」之前：
	// 什么都没提交正是最该拦的情况。
	if fields, _ := customerParamFields(ctx, productID); len(fields) > 0 {
		if missing := missingRequiredParams(fields, specs); len(missing) > 0 {
			hlog.CtxWarnf(ctx, "purchase specs rejected: required customer params missing %v (product_id=%d)", missing, productID)
			errdetail.Set(ctx, "请填写"+strings.Join(missing, "、"))
			return code.InvalidSpecs
		}
	}
	// 要收费的、必填的规格没交：补上默认值再往下走（补不了的拒单）。同样要放在「空 specs 放行」之前，
	// 整个不带规格的单子也按默认值计价。
	// 显示条件不满足的规格（比如没选中的线路对应的带宽档）也在这里当没提交：
	// 不然算价重复收费、开通时几份带宽随机发一份给上游。
	planID := int64(0)
	if plan != nil {
		planID = plan.Id
	}
	if vc := specrules.PreparePurchase(ctx, productID, planID, specs); vc != code.Success {
		return vc
	}
	if len(specs) == 0 {
		return code.Success
	}
	allowed, disabled := allowedSpecCodes(ctx, productID, plan)
	if len(allowed) == 0 {
		hlog.CtxWarnf(ctx, "purchase specs rejected: no spec definition for product_id=%d", productID)
		return code.InvalidSpecs
	}
	for key := range specs {
		if strings.HasSuffix(key, "_limit") {
			hlog.CtxWarnf(ctx, "purchase specs rejected: quota key %q not writable by user (product_id=%d)", key, productID)
			return code.InvalidSpecs
		}
		if _, ok := allowed[key]; !ok {
			hlog.CtxWarnf(ctx, "purchase specs rejected: unknown spec_code %q (product_id=%d)", key, productID)
			return code.InvalidSpecs
		}
	}
	if vc := refuseDisabledSpecs(ctx, productID, disabled, nil,
		func(k string) (any, bool) { v, ok := specs[k]; return v, ok }, func(k string) { delete(specs, k) }); vc != code.Success {
		return vc
	}
	// 键都合法之后再看值：是不是可选档位、在不在范围里，以及商品的组合规则
	// （「CPU 为 4核 时内存只能选 4GB、8GB」）。具体哪里不对记进 errdetail，客户能直接看到。
	if vc := specrules.CheckPurchase(ctx, productID, specs); vc != code.Success {
		return vc
	}
	// 校验认数字比较宽（带一点误差、认 6.4e1 这种写法），放行以后统一成规范写法，
	// 计价、快照、开通都用这一份，免得几处各读各的。
	return specrules.NormalizeValues(ctx, productID, planID, specs)
}
