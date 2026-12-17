// Package channel_service 渠道码：后台建码 → 客户在注册 / 下单结算 / 兑换优惠券时填 →
// 租户归到这个渠道（一个租户只绑一个码，先到先得）→ 可顺带发一张券 → 按渠道统计
// 绑定数、下单数、实付流水。
//
// 和推广返佣（referral_service）的分工：返佣是「用户推广用户」，产生佣金；
// 渠道码是「平台的某个推广渠道」，不产生返佣、不建推广人关系。两者只算一个来源：
// 已有推广人的租户不能再绑渠道码；注册链接 ?ref= 命中渠道码时不再绑推广人
// （见 BindOnRegister）。
//
// 这是通用功能：任何 IDC 都可以按自己的推广渠道建码，不是给某个对接方写的专用接口。
package channel_service

import (
	"context"
	"errors"
	"regexp"
	"strings"

	"Printf/backend_template/biz/service/referral_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 渠道码状态
const (
	StatusEnabled  int16 = 1
	StatusDisabled int16 = 2
)

// 填码位置（channel_bindings.source）
const (
	SourceRegister = "register"
	SourceOrder    = "order"
	SourceRedeem   = "redeem"
)

// codePattern 4-32 位字母、数字、短横线、下划线。
//
// 只收这几种字符，是因为码会出现在 URL 路径（/channel-codes/{code}/stats）和
// 注册链接的 ?ref= 里：不需要任何转义，签名串里的 path 就是调用方写的那串。
var codePattern = regexp.MustCompile(`^[A-Z0-9_-]{4,32}$`)

// Normalize 渠道码一律按大写存、按大写比：私信里口头告诉客户的码，
// 客户手输成小写是常态，不能因此「码不存在」。
func Normalize(s string) string { return strings.ToUpper(strings.TrimSpace(s)) }

// ValidFormat 码格式是否合法（入参应已 Normalize）。
func ValidFormat(c string) bool { return codePattern.MatchString(c) }

// Code 一条渠道码（后台列表 / 开放接口共用的读模型）。
type Code struct {
	ID               int64  `json:"id"`
	Code             string `json:"code"`
	Name             string `json:"name"`
	Status           int16  `json:"status"`
	CouponTemplateID int64  `json:"coupon_template_id"`
	CouponTemplate   string `json:"coupon_template_name,omitempty"`
	Remark           string `json:"remark"`
	CreatedAt        string `json:"created_at"`
}

func dbReady() bool { return globals.DB != nil && globals.DB.Pool != nil }

// Find 按码查（不分大小写，含停用的）；不存在返回 nil。
func Find(ctx context.Context, raw string) (*Code, error) {
	c := Normalize(raw)
	if c == "" || !ValidFormat(c) || !dbReady() {
		return nil, nil
	}
	var r Code
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT id, code, name, status, coupon_template_id, remark,
		       to_char(created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD"T"HH24:MI:SS"+08:00"')
		  FROM channel_codes WHERE code = $1`, c).
		Scan(&r.ID, &r.Code, &r.Name, &r.Status, &r.CouponTemplateID, &r.Remark, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// List 全部渠道码（按创建倒序）。码的数量是「推广渠道」量级（几个到几十个），不分页。
func List(ctx context.Context) ([]Code, error) {
	out := []Code{}
	if !dbReady() {
		return out, nil
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT c.id, c.code, c.name, c.status, c.coupon_template_id, COALESCE(t.name, ''), c.remark,
		       to_char(c.created_at AT TIME ZONE 'Asia/Shanghai', 'YYYY-MM-DD"T"HH24:MI:SS"+08:00"')
		  FROM channel_codes c
		  LEFT JOIN coupon_templates t ON t.id = c.coupon_template_id
		 ORDER BY c.id DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r Code
		if err := rows.Scan(&r.ID, &r.Code, &r.Name, &r.Status, &r.CouponTemplateID, &r.CouponTemplate,
			&r.Remark, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SaveInput 后台新建 / 修改渠道码。
type SaveInput struct {
	Code             string `json:"code"` // 只在新建时生效：建好后不能改
	Name             string `json:"name"`
	Status           int16  `json:"status"`
	CouponTemplateID int64  `json:"coupon_template_id"`
	Remark           string `json:"remark"`
}

// Create 新建渠道码。码不能和现有优惠券码、推广码重名（三种码会填进同一个输入框）。
func Create(ctx context.Context, in SaveInput, adminID int64) (int64, int) {
	c := Normalize(in.Code)
	if !ValidFormat(c) {
		return 0, code.ChannelCodeInvalid
	}
	if ret := validateSave(ctx, &in, 0); ret != code.ChannelSuccess {
		return 0, ret
	}
	if !dbReady() {
		return 0, code.ChannelSaveFailed
	}
	if ex, err := Find(ctx, c); err != nil {
		return 0, code.ChannelSaveFailed
	} else if ex != nil {
		return 0, code.ChannelCodeExists
	}
	if conflict, err := clashesWithOtherCodes(ctx, c); err != nil {
		hlog.CtxErrorf(ctx, "channel: 重名检查失败 code=%s: %v", c, err)
		return 0, code.ChannelSaveFailed
	} else if conflict {
		return 0, code.ChannelCodeConflict
	}
	if in.Status == 0 {
		in.Status = StatusEnabled
	}
	var id int64
	err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO channel_codes (code, name, status, coupon_template_id, remark, created_by)
		VALUES ($1, $2, $3, $4, $5, $6) RETURNING id`,
		c, in.Name, in.Status, in.CouponTemplateID, in.Remark, adminID).Scan(&id)
	if err != nil {
		// 并发建同一个码：唯一索引兜住
		if isUniqueViolation(err) {
			return 0, code.ChannelCodeExists
		}
		hlog.CtxErrorf(ctx, "channel: 新建失败 code=%s: %v", c, err)
		return 0, code.ChannelSaveFailed
	}
	return id, code.ChannelSuccess
}

// Update 改名称 / 状态 / 发券模板 / 备注。码本身不能改：
// 改了码，私信里已经发出去的旧码就失效了，统计口径也会前后对不上。
func Update(ctx context.Context, id int64, in SaveInput) int {
	if id <= 0 {
		return code.ChannelCodeNotFound
	}
	if !dbReady() {
		return code.ChannelSaveFailed
	}
	// 原来挂的模板后来被停用了，也要能改名 / 停用这个码：模板没换就不再查它的状态。
	var curTpl int64
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COALESCE(coupon_template_id, 0) FROM channel_codes WHERE id = $1`, id).Scan(&curTpl)
	if errors.Is(err, pgx.ErrNoRows) {
		return code.ChannelCodeNotFound
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "channel: 读取渠道码失败 id=%d: %v", id, err)
		return code.ChannelSaveFailed
	}
	if ret := validateSave(ctx, &in, curTpl); ret != code.ChannelSuccess {
		return ret
	}
	if in.Status == 0 {
		in.Status = StatusEnabled
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		UPDATE channel_codes SET name = $2, status = $3, coupon_template_id = $4, remark = $5, updated_at = NOW()
		 WHERE id = $1`, id, in.Name, in.Status, in.CouponTemplateID, in.Remark)
	if err != nil {
		hlog.CtxErrorf(ctx, "channel: 修改失败 id=%d: %v", id, err)
		return code.ChannelSaveFailed
	}
	if tag.RowsAffected() == 0 {
		return code.ChannelCodeNotFound
	}
	return code.ChannelSuccess
}

// Delete 删除渠道码。已有租户绑定的不能删（统计要靠它），只能停用。
func Delete(ctx context.Context, id int64) int {
	if !dbReady() {
		return code.ChannelSaveFailed
	}
	tag, err := globals.DB.Pool.Exec(ctx, `
		DELETE FROM channel_codes c WHERE c.id = $1
		   AND NOT EXISTS (SELECT 1 FROM channel_bindings b WHERE b.channel_code_id = c.id)`, id)
	if err != nil {
		hlog.CtxErrorf(ctx, "channel: 删除失败 id=%d: %v", id, err)
		return code.ChannelSaveFailed
	}
	if tag.RowsAffected() == 1 {
		return code.ChannelSuccess
	}
	var exists bool
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT EXISTS(SELECT 1 FROM channel_codes WHERE id = $1)`, id).Scan(&exists)
	if exists {
		return code.ChannelCodeInUse
	}
	return code.ChannelCodeNotFound
}

// validateSave 名称 / 状态 / 备注 / 发券模板的公共校验，顺手裁剪长度。
// keepTplID 是这个码现在挂的模板（新建传 0）：提交的还是它就不查启用状态。
func validateSave(ctx context.Context, in *SaveInput, keepTplID int64) int {
	in.Name = truncRunes(strings.TrimSpace(in.Name), 64)
	in.Remark = truncRunes(strings.TrimSpace(in.Remark), 500)
	if in.Name == "" {
		return code.ChannelSaveFailed
	}
	if in.Status != 0 && in.Status != StatusEnabled && in.Status != StatusDisabled {
		return code.ChannelSaveFailed
	}
	if in.CouponTemplateID < 0 {
		return code.ChannelCouponTemplateBad
	}
	if in.CouponTemplateID > 0 && in.CouponTemplateID != keepTplID && dbReady() {
		var st int16
		err := globals.DB.Pool.QueryRow(ctx,
			`SELECT status FROM coupon_templates WHERE id = $1`, in.CouponTemplateID).Scan(&st)
		if err != nil || st != 1 {
			return code.ChannelCouponTemplateBad
		}
	}
	return code.ChannelSuccess
}

// clashesWithOtherCodes 码是否和现有优惠券码 / 推广码撞了。
//
// 推广码不落库：它就是用户 ID 的大写 36 进制（referral_service.EncodeCode），
// 任何纯字母数字串都能解出一个 ID。所以只能判「解出来的 ID 现在有没有这个用户」。
// 以后注册的用户正好撞上的话，渠道码优先（BindOnRegister 先认渠道码），
// 那位推广人的这一个码会失效——ID 要涨到几千万才可能撞上 6 位以上的码，可以接受。
func clashesWithOtherCodes(ctx context.Context, c string) (bool, error) {
	var hit bool
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT EXISTS(SELECT 1 FROM coupons WHERE upper(code) = $1)`, c).Scan(&hit); err != nil {
		return false, err
	}
	if hit {
		return true, nil
	}
	if uid := referral_service.DecodeCode(c); uid > 0 {
		if err := globals.DB.Pool.QueryRow(ctx,
			`SELECT EXISTS(SELECT 1 FROM users WHERE id = $1)`, uid).Scan(&hit); err != nil {
			return false, err
		}
	}
	return hit, nil
}

func truncRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}
