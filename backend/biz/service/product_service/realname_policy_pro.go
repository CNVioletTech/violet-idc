package product_service

// 商品「实名要求」（2.6.0.0，需求表 #12 第 2 条，只商业版）：跟随（inherit）/ 必须实名（on）/ 不需要（off）。
// 存在 product_compliance（1:1，不加在 products 上，理由见 entity/realname_settings.entity.go）；
// 下单时怎么用见 zone_policy/product.go。

import (
	"context"
	"strings"

	"Printf/backend_template/biz/service/zone_policy"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// RealNamePolicyView 商品实名要求（管理端出参）。
type RealNamePolicyView struct {
	ProductId      int64  `json:"product_id"`
	RealnamePolicy string `json:"realname_policy"`
	// GlobalRequired 全站「下单必须实名」现在开没开（「跟随全站」旁边写提示用）
	GlobalRequired bool `json:"global_required"`
}

func productAlive(ctx context.Context, productID int64) bool {
	if productID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var ok bool
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT EXISTS (SELECT 1 FROM products WHERE id = $1 AND deleted_at IS NULL)`, productID).Scan(&ok); err != nil {
		hlog.CtxWarnf(ctx, "product %d: check exists: %v", productID, err)
		return false
	}
	return ok
}

// GetRealNamePolicy 读商品的实名要求；没设置过的是 inherit。
func GetRealNamePolicy(ctx context.Context, productID int64) (*RealNamePolicyView, int) {
	if !productAlive(ctx, productID) {
		return nil, code.ProductNotFound
	}
	return &RealNamePolicyView{
		ProductId:      productID,
		RealnamePolicy: zone_policy.ProductRealNamePolicy(ctx, productID),
		GlobalRequired: zone_policy.ReadGlobals(ctx).RealName,
	}, code.ProductSuccess
}

// SaveRealNamePolicy 设置商品的实名要求。
func SaveRealNamePolicy(ctx context.Context, productID int64, policy string, adminID int64) (*RealNamePolicyView, int) {
	policy = strings.TrimSpace(policy)
	if !zone_policy.ValidProductRealNamePolicy(policy) {
		return nil, code.ProductRealNamePolicyInvalid
	}
	if !productAlive(ctx, productID) {
		return nil, code.ProductNotFound
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO product_compliance (product_id, realname_policy, updated_by, created_at, updated_at)
		VALUES ($1, $2, $3, NOW(), NOW())
		ON CONFLICT (product_id) DO UPDATE
		   SET realname_policy = EXCLUDED.realname_policy, updated_by = EXCLUDED.updated_by, updated_at = NOW()`,
		productID, policy, adminID); err != nil {
		hlog.CtxErrorf(ctx, "SaveRealNamePolicy: product=%d policy=%s: %v", productID, policy, err)
		return nil, code.ProductUpdateFailed
	}
	hlog.CtxInfof(ctx, "SaveRealNamePolicy: 管理员 %d 把商品 %d 的实名要求设成 %s", adminID, productID, policy)
	return GetRealNamePolicy(ctx, productID)
}

// cloneProductCompliance 复制商品时把实名要求一起带到副本（副本漏了「必须实名」就是合规口子）。
// 失败只记日志、不回滚复制：副本默认下架，管理员上架前在编辑弹窗里能看到、能改。
func cloneProductCompliance(ctx context.Context, fromID, toID int64) {
	if globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	if _, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO product_compliance (product_id, realname_policy, updated_by, created_at, updated_at)
		SELECT $2, realname_policy, updated_by, NOW(), NOW() FROM product_compliance WHERE product_id = $1
		ON CONFLICT (product_id) DO NOTHING`, fromID, toID); err != nil {
		hlog.CtxWarnf(ctx, "clone product %d → %d: 复制实名要求失败（副本按跟随处理）: %v", fromID, toID, err)
	}
}
