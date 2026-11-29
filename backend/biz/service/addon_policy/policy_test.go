package addon_policy

import (
	"testing"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/pkg/code"
)

// 两个 addon：周期型 ¥20（随数量放大）、一次性 ¥50（整单只收一次）。
func fixture() []entity.ProductAddon {
	return []entity.ProductAddon{
		{Id: 1, ProductId: 140, Name: "数据盘 100G", Price: "20.00", BillingType: 1, Status: 1},
		{Id: 2, ProductId: 140, Name: "一次性初始化", Price: "50.00", BillingType: 3, Status: 1},
	}
}

func TestResolve_QuantityScaling(t *testing.T) {
	// 买 2 份且两个都选：20×2 + 50×1 = 90。
	// 这条是「立即购买」与购物车必须算出同一个数的关键：一次性项不能跟着数量翻倍。
	res, c := ResolveFrom(fixture(), ResolveReq{ProductID: 140, AddonIDs: []int64{1, 2}, Quantity: 2})
	if c != code.CartSuccess {
		t.Fatalf("code = %d, want CartSuccess", c)
	}
	if res.Total != "90.00" {
		t.Errorf("Total = %s, want 90.00", res.Total)
	}
}

func TestResolve_RequiredAlwaysCharged(t *testing.T) {
	// 必选项即使一个都没勾也要收钱 —— 前端展示价里本来就含它，
	// 不收就是少收（这正是「立即购买」原先的病）。
	addons := fixture()
	addons[0].Required = true
	res, _ := ResolveFrom(addons, ResolveReq{ProductID: 140, AddonIDs: nil, Quantity: 3})
	if res.Total != "60.00" {
		t.Errorf("Total = %s, want 60.00 (20×3)", res.Total)
	}
	if len(res.Addons) != 1 || res.Addons[0].ID != 1 {
		t.Errorf("Addons = %+v, want 只含必选的 id=1", res.Addons)
	}
}

func TestResolve_ZeroQuantityTreatedAsOne(t *testing.T) {
	res, _ := ResolveFrom(fixture(), ResolveReq{ProductID: 140, AddonIDs: []int64{1}, Quantity: 0})
	if res.Total != "20.00" {
		t.Errorf("Total = %s, want 20.00", res.Total)
	}
}

func TestResolve_ForeignAddonRejectedInStrict(t *testing.T) {
	// 下单路径必须拒绝：静默忽略会让用户付的钱和看到的价对不上，
	// 也可能被拿来引用别的商品的 addon。
	_, c := ResolveFrom(fixture(), ResolveReq{ProductID: 140, AddonIDs: []int64{99999}, Quantity: 1, Strict: true})
	if c != code.AddonNotFound {
		t.Errorf("code = %d, want AddonNotFound", c)
	}
}

func TestResolve_ForeignAddonIgnoredWhenLenient(t *testing.T) {
	// 购物车列表展示用宽松模式：一条脏 addon_ids 不该让整车打不开。
	res, c := ResolveFrom(fixture(), ResolveReq{ProductID: 140, AddonIDs: []int64{1, 99999}, Quantity: 1})
	if c != code.CartSuccess {
		t.Fatalf("code = %d, want CartSuccess", c)
	}
	if res.Total != "20.00" {
		t.Errorf("Total = %s, want 20.00（脏 id 被忽略，合法的照收）", res.Total)
	}
}

func TestResolve_NoneSelected(t *testing.T) {
	res, c := ResolveFrom(fixture(), ResolveReq{ProductID: 140, Quantity: 1})
	if c != code.CartSuccess || res.Total != "0.00" {
		t.Errorf("Total = %s (code=%d), want 0.00", res.Total, c)
	}
}
