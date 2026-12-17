package channel_service

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// BindResult 一次绑码的结果。
type BindResult struct {
	ChannelCodeID int64
	Code          string
	Name          string
	// CouponID / CouponCode 绑码时发的券；0 / "" = 没发（码没挂模板、模板停用或发完）
	CouponID   int64
	CouponCode string
	// CouponUsable 那张券现在就能用（status=1、已到生效时间且未过期）
	CouponUsable bool
	// Existing 租户之前就绑的是这个码（重复填同一个码是幂等的，不报错）
	Existing bool
}

// Bind 把租户绑到渠道码上，并按码上挂的模板发一张券。
//
// 规则（2026-11 定）：
//   - 一个租户只绑一个码，先填的算，绑了不能改；再填同一个码幂等成功；
//   - 只算一个来源：已有推广人（referrals）的租户不能再绑渠道码；
//   - 只限新客户：已有已支付订单的租户不能绑（不然老客户都来领首单券，
//     统计里也会混进老客户的流水）；
//   - 停用的码不能再绑新租户。
//
// 发券失败（模板停用 / 发完 / 已过期）不影响绑定本身：绑定是「这个客户从哪来」，
// 券只是顺带的福利。
func Bind(ctx context.Context, tenantID int64, raw, source string) (*BindResult, int) {
	if tenantID <= 0 {
		return nil, code.ChannelUserIdentityMissing
	}
	if !dbReady() {
		return nil, code.ChannelSaveFailed
	}
	ch, err := Find(ctx, raw)
	if err != nil {
		hlog.CtxErrorf(ctx, "channel bind: 查码失败: %v", err)
		return nil, code.ChannelSaveFailed
	}
	if ch == nil {
		return nil, code.ChannelCodeNotFound
	}

	if res, ret, done := existingBinding(ctx, tenantID, ch); done {
		return res, ret
	}
	if ch.Status != StatusEnabled {
		return nil, code.ChannelCodeDisabled
	}
	if ret := eligible(ctx, tenantID); ret != code.ChannelSuccess {
		return nil, ret
	}

	res := &BindResult{ChannelCodeID: ch.ID, Code: ch.Code, Name: ch.Name}
	err = pgx.BeginFunc(ctx, globals.DB.Pool, func(tx pgx.Tx) error {
		var bindingID int64
		err := tx.QueryRow(ctx, `
			INSERT INTO channel_bindings (tenant_id, channel_code_id, code, source)
			VALUES ($1, $2, $3, $4)
			ON CONFLICT (tenant_id) DO NOTHING RETURNING id`,
			tenantID, ch.ID, ch.Code, source).Scan(&bindingID)
		if errors.Is(err, pgx.ErrNoRows) {
			return errRaced
		}
		if err != nil {
			return err
		}
		if ch.CouponTemplateID <= 0 {
			return nil
		}
		// 发券放在子事务（savepoint）里：券发不出来只回滚券，绑定照样提交。
		sub, err := tx.Begin(ctx)
		if err != nil {
			return err
		}
		cid, ccode, cfrom, why := issueCoupon(ctx, sub, ch.CouponTemplateID, tenantID, ch.Code)
		if why != "" {
			_ = sub.Rollback(ctx)
			hlog.CtxWarnf(ctx, "channel bind: 码 %s 绑定租户 %d，但没发券：%s", ch.Code, tenantID, why)
			return nil
		}
		if err := sub.Commit(ctx); err != nil {
			return err
		}
		if _, err := tx.Exec(ctx, `UPDATE channel_bindings SET coupon_id = $2 WHERE id = $1`, bindingID, cid); err != nil {
			return err
		}
		// 模板的生效时间在将来时，券要到那天才能用：现在就当单抵扣会被优惠券判定拒单
		res.CouponID, res.CouponCode, res.CouponUsable = cid, ccode, !cfrom.After(time.Now())
		return nil
	})
	if errors.Is(err, errRaced) {
		// 同一租户的两次绑定并发撞上：以先落库的那次为准
		if r, ret, done := existingBinding(ctx, tenantID, ch); done {
			return r, ret
		}
		return nil, code.ChannelAlreadyBound
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "channel bind: 写库失败 tenant=%d code=%s: %v", tenantID, ch.Code, err)
		return nil, code.ChannelSaveFailed
	}
	hlog.CtxInfof(ctx, "channel bind: 租户 %d 绑定渠道码 %s（%s），来源 %s，券 %d",
		tenantID, ch.Code, ch.Name, source, res.CouponID)
	return res, code.ChannelSuccess
}

var errRaced = errors.New("channel binding raced")

// existingBinding 租户已经绑过码时的处理：同一个码 → 幂等成功；别的码 → 拒绝。
// done=false 表示还没绑过。
func existingBinding(ctx context.Context, tenantID int64, ch *Code) (*BindResult, int, bool) {
	var (
		boundID  int64
		couponID int64
	)
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT channel_code_id, coupon_id FROM channel_bindings WHERE tenant_id = $1`, tenantID).
		Scan(&boundID, &couponID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, 0, false
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "channel bind: 查已有绑定失败 tenant=%d: %v", tenantID, err)
		return nil, code.ChannelSaveFailed, true
	}
	if boundID != ch.ID {
		return nil, code.ChannelAlreadyBound, true
	}
	res := &BindResult{ChannelCodeID: ch.ID, Code: ch.Code, Name: ch.Name, CouponID: couponID, Existing: true}
	if couponID > 0 {
		var (
			cc     string
			status int16
			vf     *time.Time
			vt     time.Time
		)
		if globals.DB.Pool.QueryRow(ctx,
			`SELECT code, status, valid_from, valid_to FROM coupons WHERE id = $1`, couponID).Scan(&cc, &status, &vf, &vt) == nil {
			now := time.Now()
			res.CouponCode = cc
			res.CouponUsable = status == 1 && (vf == nil || !vf.After(now)) && vt.After(now)
		}
	}
	return res, code.ChannelSuccess, true
}

// eligible 先到先得只算一个来源 + 只限新客户。
func eligible(ctx context.Context, tenantID int64) int {
	var hasReferrer, hasPaid bool
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT EXISTS(SELECT 1 FROM tenants t JOIN referrals r ON r.referee_user_id = t.user_id WHERE t.id = $1),
		       EXISTS(SELECT 1 FROM orders o WHERE o.tenant_id = $1 AND o.status IN (1, 3))`, tenantID).
		Scan(&hasReferrer, &hasPaid)
	if err != nil {
		hlog.CtxErrorf(ctx, "channel bind: 资格检查失败 tenant=%d: %v", tenantID, err)
		return code.ChannelSaveFailed
	}
	if hasReferrer {
		return code.ChannelHasReferrer
	}
	if hasPaid {
		return code.ChannelNewCustomerOnly
	}
	return code.ChannelSuccess
}

// issueCoupon 按模板给租户发一张归属于他的券。why 非空 = 没发出去（原因写日志）。
//
// 有效期与后台「批量发券」同口径，只有一处不同：valid_days（领取后有效天数）
// 从发券这一刻起算——渠道券就是在绑码那一刻「领取」的。
func issueCoupon(ctx context.Context, tx pgx.Tx, templateID, tenantID int64, prefix string) (int64, string, time.Time, string) {
	var (
		status    int16
		maxTotal  int
		issued    int
		validDays *int32
		tplFrom   *time.Time
		tplTo     *time.Time
	)
	err := tx.QueryRow(ctx, `
		SELECT status, COALESCE(max_uses_total, 0), COALESCE(issued_count, 0), valid_days, valid_from, valid_to
		  FROM coupon_templates WHERE id = $1 FOR UPDATE`, templateID).
		Scan(&status, &maxTotal, &issued, &validDays, &tplFrom, &tplTo)
	if err != nil {
		return 0, "", time.Time{}, "模板不存在"
	}
	if status != 1 {
		return 0, "", time.Time{}, "模板已停用"
	}
	if maxTotal > 0 && issued >= maxTotal {
		return 0, "", time.Time{}, "模板已发完"
	}
	now := time.Now()
	from, to := couponWindow(now, validDays, tplFrom, tplTo)
	if !to.After(now) {
		return 0, "", time.Time{}, "模板已过期"
	}
	for attempt := 0; attempt < 3; attempt++ {
		cc := couponCodeFor(prefix)
		var id int64
		sp, err := tx.Begin(ctx)
		if err != nil {
			return 0, "", time.Time{}, err.Error()
		}
		err = sp.QueryRow(ctx, `
			INSERT INTO coupons (template_id, tenant_id, code, status, valid_from, valid_to)
			VALUES ($1, $2, $3, 1, $4, $5) RETURNING id`, templateID, tenantID, cc, from, to).Scan(&id)
		if err != nil {
			_ = sp.Rollback(ctx)
			if isUniqueViolation(err) {
				continue // 随机码撞了，换一个
			}
			return 0, "", time.Time{}, err.Error()
		}
		if err := sp.Commit(ctx); err != nil {
			return 0, "", time.Time{}, err.Error()
		}
		if _, err := tx.Exec(ctx,
			`UPDATE coupon_templates SET issued_count = issued_count + 1, updated_at = NOW() WHERE id = $1`,
			templateID); err != nil {
			return 0, "", time.Time{}, err.Error()
		}
		return id, cc, from, ""
	}
	return 0, "", time.Time{}, "券码连续重复"
}

// couponWindow 渠道券的生效 / 失效时间。
func couponWindow(now time.Time, validDays *int32, tplFrom, tplTo *time.Time) (time.Time, time.Time) {
	from := now
	if tplFrom != nil && tplFrom.After(now) {
		from = *tplFrom
	}
	to := now.AddDate(10, 0, 0)
	if tplTo != nil && !tplTo.IsZero() {
		to = *tplTo
	}
	if validDays != nil && *validDays > 0 {
		byDays := from.AddDate(0, 0, int(*validDays))
		if tplTo == nil || tplTo.IsZero() || byDays.Before(to) {
			to = byDays
		}
	}
	return from, to
}

// couponCodeFor 渠道券的券码：<渠道码>-<16 位随机十六进制>，客户在「我的优惠券」里一眼能认出来。
func couponCodeFor(prefix string) string {
	buf := make([]byte, 8)
	_, _ = rand.Read(buf)
	return prefix + "-" + strings.ToUpper(hex.EncodeToString(buf))
}

func isUniqueViolation(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505"
}

// ==================== 三个填码入口 ====================

// BindOnRegister 注册时 ?ref= 带的码。返回 true 表示这是个渠道码（不论绑没绑成），
// 调用方不要再拿它去绑推广人——先到先得只算一个来源，而且渠道码解成 36 进制
// 会得到一个随便什么用户 ID，拿去绑推广人只会绑错人。
//
// 注册时租户还没建（平时是第一次请求时由 TenantResolver 惰性建），这里先建出来再绑。
// 注册链路上绑不成只记日志，不影响注册。
func BindOnRegister(ctx context.Context, userID int64, ref string) bool {
	if userID <= 0 || strings.TrimSpace(ref) == "" || !dbReady() {
		return false
	}
	ch, err := Find(ctx, ref)
	if err != nil || ch == nil {
		return false
	}
	if ch.Status != StatusEnabled {
		hlog.CtxInfof(ctx, "channel register: 用户 %d 注册带的渠道码 %s 已停用，不绑定", userID, ch.Code)
		return true
	}
	// 租户名与平时惰性建租户（TenantResolver 传的是用户名）保持一致
	var username string
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT username FROM users WHERE id = $1`, userID).Scan(&username)
	tenantID := middleware.EnsureTenantForUser(ctx, userID, username)
	if tenantID <= 0 {
		hlog.CtxWarnf(ctx, "channel register: 用户 %d 建租户失败，渠道码 %s 没绑上", userID, ch.Code)
		return true
	}
	if _, ret := Bind(ctx, tenantID, ch.Code, SourceRegister); ret != code.ChannelSuccess {
		hlog.CtxWarnf(ctx, "channel register: 用户 %d 绑定渠道码 %s 失败 ret=%d", userID, ch.Code, ret)
	}
	return true
}

// ResolveCheckoutCode 下单 / 购物车结算时优惠券码框里填的东西。
//
//   - 不是渠道码：原样返回，交给优惠券判定；
//   - 是渠道码：绑定（或确认已绑的就是它）→ 返回绑码时发的那张券的券码，当单抵扣；
//     没券可用（码没挂模板、券已用过）返回空串 = 这一单不抵扣，但不报错；
//   - 绑不上（已绑别的码 / 有推广人 / 老客户 / 码已停用）：返回对应错误码，下单失败，
//     客户看到原因后去掉这个码再下单即可。
func ResolveCheckoutCode(ctx context.Context, tenantID int64, raw string) (string, int) {
	ch, err := Find(ctx, raw)
	if err != nil {
		hlog.CtxErrorf(ctx, "channel checkout: 查码失败: %v", err)
		return raw, code.Success // 查不出来就当普通券码，由优惠券判定兜底
	}
	if ch == nil {
		return raw, code.Success
	}
	res, ret := Bind(ctx, tenantID, ch.Code, SourceOrder)
	if ret != code.ChannelSuccess {
		return "", ret
	}
	if res.CouponID > 0 && res.CouponUsable {
		return res.CouponCode, code.Success
	}
	return "", code.Success
}

// IsChannelCode 码是否为渠道码（含停用的）。
func IsChannelCode(ctx context.Context, raw string) bool {
	ch, err := Find(ctx, raw)
	return err == nil && ch != nil
}
