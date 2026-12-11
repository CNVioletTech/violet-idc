package product_service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// CloneProduct 复制商品：商品本体 + 开通参数 + 全部定价方案（含规格计价与阶梯）+
// 全部规格模板（含选项）。副本默认**下架**（status=2），名称加「（副本）」，
// 编码加 `_copy_<时间戳>` 保证唯一，其余字段原样。
//
// 不放在一个数据库事务里：定价/规格各自的仓储方法自带事务，跨仓储串成一个大事务
// 要改所有仓储签名。折中：任一步失败就把已建的副本商品软删掉（其下方案/规格随之不可见），
// 不留半成品。
func (s *ProductService) CloneProduct(ctx context.Context, sourceID int64) (int64, int) {
	src := s.productRepo.FindByID(ctx, sourceID)
	if src == nil {
		return 0, code.ProductNotFound
	}
	stamp := time.Now().Format("0102150405")
	dup := *src
	dup.Id = 0
	dup.Name = strings.TrimSpace(src.Name) + "（副本）"
	dup.Code = fmt.Sprintf("%s_copy_%s", src.Code, stamp)
	dup.Status = 2 // 副本默认下架（products.status: 1上架 2下架 3草稿），改完名字价格再上架
	dup.CreatedAt = entity.Product{}.CreatedAt
	dup.UpdatedAt = entity.Product{}.UpdatedAt
	if !s.productRepo.Create(ctx, &dup) {
		hlog.CtxErrorf(ctx, "clone product %d: create copy failed", sourceID)
		return 0, code.ProductCreateFailed
	}
	newID := dup.Id
	rollback := func(step string, err any) (int64, int) {
		hlog.CtxErrorf(ctx, "clone product %d → %d: %s failed: %v，回滚删除副本", sourceID, newID, step, err)
		s.productRepo.Delete(ctx, newID)
		return 0, code.ProductCreateFailed
	}

	pricing := repo.NewPricingRepo()
	for _, plan := range s.productRepo.ListPricingPlansByProduct(ctx, sourceID) {
		np := plan
		np.Id = 0
		np.ProductId = newID
		if !pricing.CreatePricingPlan(ctx, &np) {
			return rollback("pricing plan "+plan.Name, "create")
		}
		items := pricing.ListItemsByPlan(ctx, plan.Id)
		if len(items) == 0 {
			continue
		}
		itemIDs := make([]int64, 0, len(items))
		for _, it := range items {
			itemIDs = append(itemIDs, it.Id)
		}
		tiersByItem := pricing.ListTiersByItems(ctx, itemIDs)
		copies := make([]*entity.PricingItem, 0, len(items))
		for i := range items {
			ni := items[i]
			ni.Id = 0
			ni.PlanId = np.Id
			copies = append(copies, &ni)
		}
		if !pricing.BatchSavePricingItem(ctx, np.Id, copies) {
			return rollback("pricing items of "+plan.Name, "batch save")
		}
		// 阶梯要挂到新 item 上：BatchSave 后按 spec_code 回查新 item id
		newItems := pricing.ListItemsByPlan(ctx, np.Id)
		bySpec := map[string]int64{}
		for _, ni := range newItems {
			bySpec[ni.SpecCode+"\x00"+ni.SpecValue] = ni.Id
		}
		for _, it := range items {
			nid := bySpec[it.SpecCode+"\x00"+it.SpecValue]
			// 元数据一并带上（BatchSave 不写它）：按上游生成的计价项靠 metadata.source=upstream 和运营手工加的区分，
			// 丢了的话副本的自动项以后同步上游时会被当成手工项留着，不再跟上游变价
			if nid != 0 && it.Metadata != nil {
				if _, err := globals.DB.Pool.Exec(ctx, `UPDATE pricing_items n SET metadata = o.metadata FROM pricing_items o
					WHERE n.id = $1 AND o.id = $2`, nid, it.Id); err != nil {
					return rollback("pricing item metadata of "+it.SpecCode, err)
				}
			}
			tiers := tiersByItem[it.Id]
			if len(tiers) == 0 {
				continue
			}
			if nid == 0 {
				continue
			}
			tc := make([]*entity.PricingTier, 0, len(tiers))
			for i := range tiers {
				nt := tiers[i]
				nt.Id = 0
				nt.PricingItemId = nid
				tc = append(tc, &nt)
			}
			if !pricing.BatchSavePricingTier(ctx, nid, tc) {
				return rollback("pricing tiers of "+it.SpecCode, "batch save")
			}
		}
	}

	specs := repo.NewSpecRepo()
	tpls := s.productRepo.ListSpecTemplatesByProduct(ctx, sourceID)
	if len(tpls) > 0 {
		ids := make([]int64, 0, len(tpls))
		for _, t := range tpls {
			ids = append(ids, t.Id)
		}
		optsByTpl := s.productRepo.ListSpecOptionsByTemplates(ctx, ids)
		for _, t := range tpls {
			nt := t
			nt.Id = 0
			nt.ProductId = newID
			if !specs.CreateSpecTemplate(ctx, &nt) {
				return rollback("spec template "+t.Code, "create")
			}
			opts := optsByTpl[t.Id]
			if len(opts) == 0 {
				continue
			}
			oc := make([]*entity.SpecOption, 0, len(opts))
			for i := range opts {
				no := opts[i]
				no.Id = 0
				no.TemplateId = nt.Id
				oc = append(oc, &no)
			}
			if !specs.BatchSaveSpecOption(ctx, nt.Id, oc) {
				return rollback("spec options of "+t.Code, "batch save")
			}
		}
	}
	// 实名要求（商业版）一起带到副本，社区版什么都不做
	cloneProductCompliance(ctx, sourceID, newID)
	hlog.CtxInfof(ctx, "clone product %d → %d ok", sourceID, newID)
	return newID, code.ProductSuccess
}
