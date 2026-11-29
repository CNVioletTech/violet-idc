package coupon_service

import (
	"context"
	"errors"
	"time"

	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/postgres"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// ClaimResult 客户自助领券的结果。
type ClaimResult int

const (
	ClaimOK          ClaimResult = iota // 领到了
	ClaimAlready                        // 已经领过（达到每人限领张数）
	ClaimSoldOut                        // 发完了（达到模板的发放上限）
	ClaimUnavailable                    // 这张券现在领不了（模板不存在 / 停用 / 已过有效期）
	ClaimFailed                         // 数据库出错
)

// ClaimForTenant 客户在官网活动页自己领一张券（2.5.0.0）。
//
// 哪些模板可以被自助领取不归这里管——由调用方（官网活动页）按后台「最新活动」里
// 勾选的优惠券来限定。这里只保证「领」这个动作本身是对的：
//
//   - 每人限领：按模板的「每人限用张数」（max_uses_per_user，没填按 1 张）。
//   - 总量：券池里有现成没发出去的就用现成的；没有就现场生成一张，生成受模板
//     「发放上限」约束——超了就是「发完了」。
//   - 并发：同一个客户连点两下、或开两个标签页同时点，只能领到一张。用事务级
//     咨询锁（模板 + 租户）把「数已领张数 → 分配」这两步串起来；不同客户抢同一张
//     券池里的券用 FOR UPDATE SKIP LOCKED 错开。
func (s *CouponService) ClaimForTenant(ctx context.Context, tenantID, templateID int64) ClaimResult {
	if tenantID <= 0 || templateID <= 0 {
		return ClaimUnavailable
	}
	tpl := s.couponRepo.AdminFindCouponTemplate(ctx, templateID)
	if tpl == nil || tpl.Status != couponTemplateStatusEnabled {
		return ClaimUnavailable
	}
	if to := tpl.ValidTo.ToTime(); to.Year() > 1970 && to.Before(time.Now()) {
		return ClaimUnavailable
	}
	perUser := tpl.MaxUsesPerUser
	if perUser <= 0 {
		perUser = 1
	}

	// 最多两轮：第一轮券池空了就补生成一张，再来一轮
	for attempt := 0; attempt < 2; attempt++ {
		result := ClaimFailed
		// 券池空了不算出错：事务照常结束（什么都没改），出去补生成一张再来。
		// 不能用返回错误来表达——postgres.Tx 会把每个错误连同调用栈打成一条异常日志。
		noSpare := false
		err := postgres.Tx(globals.DB.Pool, ctx, func(tx pgx.Tx) error {
			if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1::int, $2::int)`,
				int32(templateID&0x7fffffff), int32(tenantID&0x7fffffff)); err != nil {
				return err
			}
			var have int
			if err := tx.QueryRow(ctx, `SELECT COUNT(*) FROM coupons WHERE template_id = $1 AND tenant_id = $2`,
				templateID, tenantID).Scan(&have); err != nil {
				return err
			}
			if have >= perUser {
				result = ClaimAlready
				return nil
			}
			var couponID int64
			err := tx.QueryRow(ctx, `
				SELECT id FROM coupons
				WHERE template_id = $1 AND tenant_id IS NULL AND status = 1 AND valid_to > NOW()
				ORDER BY id LIMIT 1 FOR UPDATE SKIP LOCKED`, templateID).Scan(&couponID)
			if errors.Is(err, pgx.ErrNoRows) {
				noSpare = true
				return nil
			}
			if err != nil {
				return err
			}
			if _, err := tx.Exec(ctx, `UPDATE coupons SET tenant_id = $2 WHERE id = $1 AND tenant_id IS NULL`, couponID, tenantID); err != nil {
				return err
			}
			result = ClaimOK
			return nil
		})
		switch {
		case err != nil:
			hlog.CtxErrorf(ctx, "ClaimForTenant: template_id=%d tenant_id=%d: %v", templateID, tenantID, err)
			return ClaimFailed
		case !noSpare:
			return result
		case attempt > 0:
			// 补生成成功了却还是捞不到：多半是模板有效期已过，新券一落库就是过期的
			return ClaimUnavailable
		}
		// 券池空了：现场生成一张。模板要重新读——发放数可能刚被别人改过
		tpl = s.couponRepo.AdminFindCouponTemplate(ctx, templateID)
		if tpl == nil {
			return ClaimUnavailable
		}
		if tpl.MaxUsesTotal > 0 && tpl.IssuedCount+1 > tpl.MaxUsesTotal {
			return ClaimSoldOut
		}
		if !s.couponRepo.AdminGenerateCoupon(ctx, tpl, []string{generateCouponCode("")}) {
			return ClaimSoldOut
		}
	}
	return ClaimFailed
}
