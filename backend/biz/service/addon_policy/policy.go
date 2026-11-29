// Package addon_policy 是增值服务(addon)选取与计价的**唯一**判定入口。
//
// 为什么单独一个包：购物车结算（cart_service）和「立即购买」直接下单（order_service）
// 本来各算各的，结果是同一批商品换条路买价格不同：
//
//   - 直接下单路径**根本不收 addon 的钱** —— CreateOrderReq 里连 addon_ids 字段都没有，
//     但前端 market/buy 页把 addon 算进了「应付」展示价（含 required 必选项，用户
//     什么都不勾也会触发）。用户看着含 addon 的价下单，平台只收了不含 addon 的钱。
//   - 更隐蔽的是两边「按数量放大」的规则也不一致：后端购物车是 BillingType==1 才乘数量，
//     前端是 billing_type!==3 才乘。billing_type==2 的 addon 两边能算出不同的价。
//     （当前库里只有 1 和 3 两种在用，所以这条还没被触发，属于潜伏问题。）
//
// 镜像实现从来不会自己同步，所以判定只留一份，两条路径都从这里过。
// 这和 coupon_policy 是同一个教训：上一轮新购路径补了折扣封顶，变配路径漏了三个月。
//
// 本包只依赖 repo/entity/money/code，不依赖任何 service，不会成环。
package addon_policy

import (
	"context"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"

	"github.com/shopspring/decimal"
)

// addonBillingOneTime 一次性计费的 addon：不随购买数量放大，整单只收一次。
// 取值依据 BILLING_TYPE 枚举（prepaid=1 / postpaid=2 / one_time=3），
// 权威来源是 service 层 Go const，不是 API proto 注释（那边多处写反过）。
const addonBillingOneTime = 3

// ResolveReq 一次 addon 选取判定的全部输入。
type ResolveReq struct {
	ProductID int64
	AddonIDs  []int64 // 用户勾选的 addon（必选项不必出现在这里，会被强制计入）
	Quantity  int32   // 购买数量，<=0 视为 1

	// Strict 为 true 时，传入了不属于本商品/已停用的 addon ID 会直接报错；
	// 为 false 时静默忽略。
	//
	// 下单必须用 Strict=true：静默忽略等于用户以为买了、账单里却没有，
	// 或者反过来被塞进别的商品的 addon。购物车**列表展示**用 Strict=false，
	// 否则一条脏数据会让整个购物车打不开。
	Strict bool
}

// Selected 一个被计入的 addon。
//
// json tag 必须保留：这个结构会被直接写进 order_items.specs_snapshot 的 _addons。
// 不带 tag 时序列化出的是 Go 字段名（ID/Name/Price），而购物车路径写的是
// 小写的 id/name/price —— 同一个字段两条下单路径键名不同，前端读订单详情
// 会因为「用户当初是怎么下的单」而取不到值。
type Selected struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Price string `json:"price"` // 单价（原始单价，未乘数量）
}

// Result 判定结果。
type Result struct {
	Addons []Selected
	Total  string // 合计金额，已按下面的放大规则算好
}

// Resolve 选出本单实际要收费的 addon 并算出合计。
//
// 规则：
//   - status=1（启用）的才参与，停用的 addon 即使被勾选也不计费；
//   - Required 必选项**始终计入**，与用户勾没勾无关；
//   - one_time(3) 整单只收一次，其余按购买数量放大。
//
// 放大规则以「用户在页面上看到的数字」为准（前端 market/buy 用的就是这条），
// 让用户付的钱等于他看到的价；后端购物车原先那条 BillingType==1 的规则一并收敛到这里。
func Resolve(ctx context.Context, req ResolveReq) (*Result, int) {
	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}

	all := repo.NewProductAddonRepo().FindByProductIds(ctx, []int64{req.ProductID}, 1)
	return resolveWith(all[req.ProductID], req, qty)
}

// ResolveFrom 与 Resolve 同规则，但用调用方已经预取好的 addon 列表。
// 购物车整车计价时对全部商品一次批量取回（避免 N+1），所以需要这个入口。
func ResolveFrom(addons []entity.ProductAddon, req ResolveReq) (*Result, int) {
	qty := req.Quantity
	if qty <= 0 {
		qty = 1
	}
	return resolveWith(addons, req, qty)
}

func resolveWith(addons []entity.ProductAddon, req ResolveReq, qty int32) (*Result, int) {
	res := &Result{Total: "0.00"}

	// 先建一份「本商品可用 addon」的索引，用来判定勾选项是否合法。
	valid := make(map[int64]struct{}, len(addons))
	for i := range addons {
		valid[addons[i].Id] = struct{}{}
	}
	if req.Strict {
		for _, id := range req.AddonIDs {
			if _, ok := valid[id]; !ok {
				// 不属于本商品、或已停用。静默忽略会让用户付的钱和看到的价对不上，
				// 也可能被拿来引用别的商品的 addon，所以下单路径直接拒绝。
				return res, code.AddonNotFound
			}
		}
	}

	picked := make(map[int64]struct{}, len(req.AddonIDs))
	for _, id := range req.AddonIDs {
		picked[id] = struct{}{}
	}

	total := decimal.Zero
	for i := range addons {
		a := &addons[i]
		if _, ok := picked[a.Id]; !ok && !a.Required {
			continue
		}
		price := money.Parse(a.Price)
		if a.BillingType != addonBillingOneTime {
			price = price.Mul(decimal.NewFromInt(int64(qty)))
		}
		total = total.Add(price)
		res.Addons = append(res.Addons, Selected{ID: a.Id, Name: a.Name, Price: a.Price})
	}

	res.Total = money.Format(total)
	return res, code.CartSuccess
}
