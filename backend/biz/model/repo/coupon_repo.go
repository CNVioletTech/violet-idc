// Coupon 的自定义仓储方法
// 本文件由人工维护，代码生成时不会被覆盖

package repo

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"
	"Printf/backend_template/pkg/postgres/types"

	"github.com/henvic/pgq"
	"github.com/jackc/pgx/v5"
)

// CouponRepo 是完整的仓储接口
// 包含自动生成的基础方法和自定义方法
type CouponRepo interface {
	CouponRepoBase // 嵌入 coupon_repo.gen.go 中自动生成的 CRUD 方法

	// AdminListCouponTemplate 管理端模板列表
	AdminListCouponTemplate(ctx context.Context, req *CouponTemplateFindListReq) *CouponTemplateFindListResp
	// AdminFindCouponTemplate 查询单个模板
	AdminFindCouponTemplate(ctx context.Context, id int64) *entity.CouponTemplate
	// AdminCreateCouponTemplate 创建模板（写回 ID）
	AdminCreateCouponTemplate(ctx context.Context, t *entity.CouponTemplate) bool
	// AdminUpdateCouponTemplate 更新模板
	AdminUpdateCouponTemplate(ctx context.Context, t *entity.CouponTemplate) bool
	// AdminDeleteCouponTemplate 删除模板
	AdminDeleteCouponTemplate(ctx context.Context, id int64) bool
	// AdminGenerateCoupon 按模板批量生成优惠券实例
	AdminGenerateCoupon(ctx context.Context, t *entity.CouponTemplate, codes []string) bool
	// AdminIssueCoupon 将优惠券分配给租户
	AdminIssueCoupon(ctx context.Context, couponID int64, tenantID int64) bool
	// FindUnassignedCoupons 找模板下未归属、状态=可用、未过期的券，按 id DESC 取 limit 张
	FindUnassignedCoupons(ctx context.Context, templateID int64, limit int) []entity.Coupon
	// RedeemCoupon 兑换优惠券（未使用 → 已使用），原子更新成功才算兑换
	RedeemCoupon(ctx context.Context, couponID int64, orderID int64, discount string) bool
	// ListCoupon 当前租户的可用优惠券（自动过滤过期/已使用）
	ListCoupon(ctx context.Context, req *CouponFindListReq) *CouponFindListResp
	// IncrTemplateIssued 增加模板已发放数量
	IncrTemplateIssued(ctx context.Context, templateID int64, delta int) bool
	// IncrTemplateUsed 增加模板已使用数量
	IncrTemplateUsed(ctx context.Context, templateID int64) bool
}

// NewCouponRepo 返回默认的仓储实现
// 实现来自 coupon_repo.gen.go
func NewCouponRepo() CouponRepo {
	return &CouponRepoImpl{}
}

// 验证 CouponRepoImpl 实现了 CouponRepo 接口
var _ CouponRepo = (*CouponRepoImpl)(nil)

// ============ 自定义方法实现 ============

// AdminListCouponTemplate 管理端模板列表（委托到 CouponTemplateRepo 通用列表查询）
func (r *CouponRepoImpl) AdminListCouponTemplate(ctx context.Context, req *CouponTemplateFindListReq) *CouponTemplateFindListResp {
	tplRepo := &CouponTemplateRepoImpl{}
	return tplRepo.FindList(ctx, req)
}

// AdminFindCouponTemplate 查询单个模板
func (r *CouponRepoImpl) AdminFindCouponTemplate(ctx context.Context, id int64) *entity.CouponTemplate {
	tplRepo := &CouponTemplateRepoImpl{}
	return tplRepo.FindByID(ctx, id)
}

// AdminCreateCouponTemplate 创建模板，写回 Id
func (r *CouponRepoImpl) AdminCreateCouponTemplate(ctx context.Context, t *entity.CouponTemplate) bool {
	if t == nil {
		return false
	}
	ib := pgq.Insert("coupon_templates").Columns(
		"name", "type", "value", "min_order_amount",
		"applicable_products", "applicable_categories",
		"max_uses_total", "max_uses_per_user",
		"used_count", "issued_count",
		"stackable", "valid_days", "valid_from", "valid_to",
		"status", "extra",
	).Values(
		t.Name, t.Type, t.Value, t.MinOrderAmount,
		t.ApplicableProducts, t.ApplicableCategories,
		t.MaxUsesTotal, t.MaxUsesPerUser,
		t.UsedCount, t.IssuedCount,
		t.Stackable, t.ValidDays, t.ValidFrom, t.ValidTo,
		t.Status, t.Extra,
	).Returning("*")

	sqlStr, args, err := ib.SQL()
	if err != nil {
		return false
	}
	rows, err := globals.DB.Pool.Query(ctx, sqlStr, args...)
	if err != nil {
		postgres.ExecErr(err, "coupon_templates", "Create")
		return false
	}
	created, err := pgx.CollectOneRow(rows, postgres.RowToStructByNameLax[entity.CouponTemplate])
	if err != nil {
		postgres.ExecErr(err, "coupon_templates", "Create.Scan")
		return false
	}
	t.Id = created.Id
	return true
}

// AdminUpdateCouponTemplate 更新模板（委托到生成的 Update）
func (r *CouponRepoImpl) AdminUpdateCouponTemplate(ctx context.Context, t *entity.CouponTemplate) bool {
	tplRepo := &CouponTemplateRepoImpl{}
	return tplRepo.Update(ctx, t)
}

// AdminDeleteCouponTemplate 删除模板
func (r *CouponRepoImpl) AdminDeleteCouponTemplate(ctx context.Context, id int64) bool {
	tplRepo := &CouponTemplateRepoImpl{}
	return tplRepo.Delete(ctx, id)
}

// AdminGenerateCoupon 按模板在事务内批量生成优惠券实例
//   - 校验模板的 max_uses_total（已发放 + 待生成 ≤ 上限；0 表示不限）
//   - 模板的 issued_count 累加
func (r *CouponRepoImpl) AdminGenerateCoupon(ctx context.Context, t *entity.CouponTemplate, codes []string) bool {
	if t == nil || len(codes) == 0 {
		return false
	}
	now := time.Now()
	validFrom := now
	validTo := now.AddDate(10, 0, 0)
	if t.ValidFrom.ToTime().Year() > 1970 {
		validFrom = t.ValidFrom.ToTime()
	}
	if t.ValidTo.ToTime().Year() > 1970 {
		validTo = t.ValidTo.ToTime()
	}
	if int(t.ValidDays) > 0 {
		validTo = validFrom.AddDate(0, 0, int(t.ValidDays))
	}

	return postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
		// 校验上限：max_uses_total 为 0 表示无限制
		if t.MaxUsesTotal > 0 {
			if t.IssuedCount+len(codes) > t.MaxUsesTotal {
				return errCouponLimit
			}
		}

		ib := pgq.Insert("coupons").Columns(
			"template_id", "code", "status", "valid_from", "valid_to",
		)
		for _, c := range codes {
			ib = ib.Values(t.Id, c, int16(1), types.JsonTime(validFrom), types.JsonTime(validTo))
		}
		sqlStr, args, err := ib.SQL()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sqlStr, args...); err != nil {
			return err
		}

		// 累加 issued_count
		ub := pgq.Update("coupon_templates").
			Set("issued_count", pgq.Expr("issued_count + ?", len(codes))).
			Set("updated_at", pgq.Expr("NOW()")).
			Where(pgq.Expr("id = ?", t.Id))
		sqlStr, args, err = ub.SQL()
		if err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, sqlStr, args...); err != nil {
			return err
		}
		return nil
	}) == nil
}

// errCouponLimit 内部哨兵错误，用于 Tx 内部上限校验失败时回滚
var errCouponLimit = &couponLimitErr{}

type couponLimitErr struct{}

func (*couponLimitErr) Error() string { return "coupon: max uses limit reached" }

// AdminIssueCoupon 将一张已存在但未归属租户的优惠券分配给租户
//   - 仅当 status=1 (可用) 且 tenant_id 为空时才允许分配，避免重复发放
func (r *CouponRepoImpl) AdminIssueCoupon(ctx context.Context, couponID int64, tenantID int64) bool {
	if couponID <= 0 || tenantID <= 0 {
		return false
	}
	ub := pgq.Update("coupons").
		Set("tenant_id", tenantID).
		Where(pgq.Expr("id = ?", couponID)).
		Where(pgq.Expr("status = ?", int16(1))).
		Where(pgq.Expr("tenant_id IS NULL"))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// FindUnassignedCoupons 查询模板下未归属/可用/未过期的券（按 id DESC）
func (r *CouponRepoImpl) FindUnassignedCoupons(ctx context.Context, templateID int64, limit int) []entity.Coupon {
	if templateID <= 0 || limit <= 0 {
		return []entity.Coupon{}
	}
	sb := pgq.Select("*").From("coupons").
		Where(pgq.Expr("template_id = ?", templateID)).
		Where(pgq.Expr("tenant_id IS NULL")).
		Where(pgq.Expr("status = ?", int16(1))).
		Where(pgq.Expr("valid_to > NOW()")).
		OrderBy("id DESC").
		Limit(uint64(limit))
	list, ok := postgres.Select[entity.Coupon](ctx, globals.DB.Pool, sb)
	if !ok {
		return []entity.Coupon{}
	}
	return list
}

// RedeemCoupon 兑换优惠券：原子更新 1→2，并写入 used_at/order_id/discount_amount
//
// **必须按受影响行数判定成败**：postgres.Update 只看 SQL 有没有报错，
// 更新到 0 行（券已被别的订单核销 / 已过期）照样返回 true。调用方拿这个
// 返回值当"券已归本单所有"，于是同一张券可以在多张订单上重复抵扣，
// 而且并发时两笔都以为自己抢到了。这里直接看 RowsAffected：
// 条件 UPDATE 命中 1 行才算认领成功，0 行即失败。
//
// 认领条件是 `status=1 且未过期` **或** `status=2 且 order_id 就是本单`：
// 后半段是**同单幂等**。只留前半段的话，凡是会重放的路径（网关重复回调、
// AdminSyncPayment 补单、MQ 重投、人工确认后网关又推一次）第二次都会拿到
// false —— 而调用方把 false 当成「券被别人占了」，于是订单卡在待支付、
// 钱已收进来却永远不置为已支付，只能人工捞。同单重放本来就该成功。
//
// 过期判定只加在 status=1 那一支：券已经核销给本单之后又过了有效期，
// 重放时不能因为"过期"把一笔已完成的支付判死。
func (r *CouponRepoImpl) RedeemCoupon(ctx context.Context, couponID int64, orderID int64, discount string) bool {
	if couponID <= 0 {
		return false
	}
	tag, err := globals.DB.Pool.Exec(ctx, RedeemCouponSQL, couponID, orderID, discount)
	if err != nil {
		postgres.ExecErr(err, "", "coupon.RedeemCoupon")
		return false
	}
	return tag.RowsAffected() == 1
}

// RedeemCouponSQL 是券核销的**唯一**一条 SQL，供需要把核销并进自己事务的
// 调用方（order_service 的余额支付 / 网关支付完成）直接用 tx.Exec 执行。
//
// 参数：$1 coupon_id、$2 order_id、$3 discount_amount（空串表示不覆盖）。
// 复制一份到调用方最容易出的事：两边条件写岔（一边带 valid_to、一边不带），
// 同一张券在两条支付路径上表现不同。
//
// 还有一种算没过期（pay-17）：客户传过付款凭证、过了付款时限还留着等财务确认的订单，下单时券是有效的，
// 只是等确认这几天里到期了——客户早就按券后价转了账，不能因为财务确认得晚就说券过期、把这笔钱记成没算进订单。
var RedeemCouponSQL = `
		UPDATE coupons
		SET status = 2, used_at = NOW(), order_id = $2,
		    discount_amount = COALESCE(NULLIF($3::text, '')::numeric, discount_amount)
		WHERE id = $1
		  AND ((status = 1 AND (valid_to > NOW() OR EXISTS (
		          SELECT 1 FROM orders ho JOIN payments hp ON hp.related_type = 'order' AND hp.related_id = ho.id
		          WHERE ho.id = $2 AND ho.status = 0 AND ho.coupon_id = coupons.id AND ho.created_at < coupons.valid_to
		            AND ho.expires_at > NOW() - interval '` + strconv.Itoa(VoucherHoldDays) + ` days'
		            AND ` + VoucherWaitingPaymentSQL("hp") + `)))
		    OR (status = 2 AND order_id = $2))`

// ListCoupon 在通用列表上叠加“可用且未过期”过滤
func (r *CouponRepoImpl) ListCoupon(ctx context.Context, req *CouponFindListReq) *CouponFindListResp {
	if req == nil {
		return &CouponFindListResp{List: []entity.Coupon{}, Count: 0}
	}

	sb := pgq.Select("*").From("coupons")
	countSb := pgq.Select("COUNT(*)").From("coupons")
	if req.TenantId != nil {
		sb = sb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
		countSb = countSb.Where(pgq.Expr("tenant_id = ?", *req.TenantId))
	}
	if req.TemplateId != nil {
		sb = sb.Where(pgq.Expr("template_id = ?", *req.TemplateId))
		countSb = countSb.Where(pgq.Expr("template_id = ?", *req.TemplateId))
	}
	if req.Status != nil {
		sb = sb.Where(pgq.Expr("status = ?", *req.Status))
		countSb = countSb.Where(pgq.Expr("status = ?", *req.Status))
	} else {
		// 默认仅展示可用且未过期
		sb = sb.Where(pgq.Expr("status = ?", int16(1)))
		sb = sb.Where(pgq.Expr("valid_to > NOW()"))
		countSb = countSb.Where(pgq.Expr("status = ?", int16(1)))
		countSb = countSb.Where(pgq.Expr("valid_to > NOW()"))
	}

	var total int64
	sqlStr, args, err := countSb.SQL()
	if err != nil {
		return &CouponFindListResp{List: []entity.Coupon{}, Count: 0}
	}
	if err := globals.DB.Pool.QueryRow(ctx, sqlStr, args...).Scan(&total); err != nil {
		return &CouponFindListResp{List: []entity.Coupon{}, Count: 0}
	}

	page, limit := postgres.ClampPage(req.Page, req.Limit)
	offset := (page - 1) * limit
	sb = sb.OrderBy("id DESC").Limit(uint64(limit)).Offset(uint64(offset))

	list, ok := postgres.Select[entity.Coupon](ctx, globals.DB.Pool, sb)
	if !ok {
		return &CouponFindListResp{List: []entity.Coupon{}, Count: total}
	}
	return &CouponFindListResp{List: list, Count: total}
}

// IncrTemplateIssued 累加模板的 issued_count
func (r *CouponRepoImpl) IncrTemplateIssued(ctx context.Context, templateID int64, delta int) bool {
	if templateID <= 0 || delta <= 0 {
		return false
	}
	ub := pgq.Update("coupon_templates").
		Set("issued_count", pgq.Expr("issued_count + ?", delta)).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", templateID))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}

// IncrTemplateUsed 累加模板的 used_count
func (r *CouponRepoImpl) IncrTemplateUsed(ctx context.Context, templateID int64) bool {
	if templateID <= 0 {
		return false
	}
	ub := pgq.Update("coupon_templates").
		Set("used_count", pgq.Expr("used_count + 1")).
		Set("updated_at", pgq.Expr("NOW()")).
		Where(pgq.Expr("id = ?", templateID))
	return postgres.Update(globals.DB.Pool, ctx, ub)
}
