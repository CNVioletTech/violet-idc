package user_service

import (
	"context"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5/pgtype"
)

// Me 当前登录用户的轻量信息。
//
// 这个结构体是**手写白名单**，不是从 entity.User 拷出来的，这一点是有意的：
// entity.User 里有 password（bcrypt 哈希）、real_name、phone、email、
// wechat_openid、org_info 这些字段，utils.Copy 一把梭或者直接把实体
// 序列化出去，泄露的就是全套账号信息。而这个接口的调用方是**营销官网** ——
// 一堆纯静态页跨页面 fetch 它来判断登录态、渲染右上角的昵称/头像/余额，
// 响应会落进浏览器缓存、可能被第三方统计脚本读到。
//
// 加字段之前先问一句：官网页面渲染真的需要它吗？不需要就别加。
// 证件号、密码哈希、令牌、密钥类字段一律不允许出现在这里。
type Me struct {
	UserId   int64  `json:"user_id"`
	Username string `json:"username"`
	Nickname string `json:"nickname"`
	Avatar   string `json:"avatar"`
	// Email / Phone 已绑定的联系方式（个人中心「账号绑定」页只展示"绑定了哪个"，
	// 未绑定为空串）。**脱敏后**才出去：这个响应会落进官网静态页（site-bind.js），
	// 可能被缓存、被第三方脚本读到，完整邮箱/手机号不该在那里出现。
	Email string `json:"email"`
	Phone string `json:"phone"`
	// HasPassword 账号有没有登录密码。验证码登录自动注册、第三方首次登录建的号没有，
	// 个人中心据此把「修改密码」换成「设置登录密码」。只是个布尔，不涉及哈希本身。
	HasPassword bool `json:"has_password"`
	// TenantId 由 TenantResolver 解析（含子账号成员），0 表示未解析出租户。
	TenantId int64 `json:"tenant_id"`
	// RealNameStatus 实名状态：0未认证 1已认证 2审核中 3认证失败（见 tenants 表）。
	// 只回状态码，**不回实名信息本身**。
	RealNameStatus int16 `json:"real_name_status"`
	// Balance 现金账户余额概要。取不到（没有租户 / 没开过账户 / 查询失败）
	// 就整个省掉，前端按"没有这个字段"处理即可 —— 回一个 "0" 会被当成
	// "余额是 0"，那是另一回事。
	Balance *MeBalance `json:"balance,omitempty"`
}

// MeBalance 现金账户余额概要。只给可用余额与币种，冻结金额、信用额度、
// 累计充值这些对账口径的数字留给 /api/v1/asset-accounts。
type MeBalance struct {
	Cash     string `json:"cash"`
	Currency string `json:"currency"`
}

// Me 组装当前登录用户的轻量信息。
//
// tenantID 由调用方（handler）从 TenantResolver 注入的上下文里取，不在这里
// 按 tenants.user_id 直查 —— 直查只认所有者，子账号成员会被误判成"无租户"。
//
// 一共两次查询：用户行走已有的 userRepo（多半命中缓存/连接池，与改密、
// 鉴权走的是同一条路），租户与余额合成一条 LATERAL 查询。不引入新的重查询。
func (s *UserService) Me(ctx context.Context, userID, tenantID int64) (*Me, int) {
	u := s.userRepo.FindByID(ctx, userID)
	if u == nil {
		// 令牌还没过期但账号已被删/软删。让它显式 404，前端据此清掉本地登录态，
		// 否则官网会一直顶着一个查不到人的"已登录"状态。
		hlog.CtxWarnf(ctx, "[USER] /user/me 查不到用户 id=%d", userID)
		return nil, code.UserNotFound
	}

	me := newMe(u, tenantID)
	if tenantID > 0 {
		fillTenantSummary(ctx, me, tenantID)
	}
	return me, code.Success
}

// newMe 把用户实体收敛成对外字段。单独拆出来是为了能脱库测：
// "有没有把敏感字段带出去"这件事必须有用例守着。
func newMe(u *entity.User, tenantID int64) *Me {
	return &Me{
		UserId:   u.Id,
		Username: u.Username,
		Nickname: string(u.Nickname),
		Avatar:   string(u.Avatar),
		Email:    maskEmail(string(u.Email)),
		Phone:    maskPhone(string(u.Phone)),
		// 空串 = 无密码账号；迁移来的账号即使带着旧系统哈希，password 列也是一个随机 bcrypt，算有
		HasPassword: u.Password != "",
		TenantId:    tenantID,
	}
}

// maskPhone 13800000000 → 138****0000；太短的号码整体打星。
func maskPhone(p string) string {
	r := []rune(strings.TrimSpace(p))
	if len(r) == 0 {
		return ""
	}
	if len(r) < 7 {
		return strings.Repeat("*", len(r))
	}
	return string(r[:3]) + "****" + string(r[len(r)-4:])
}

// maskEmail alice@example.com → al***@example.com；本地部分不足 2 字符只留 1 个。
func maskEmail(e string) string {
	e = strings.TrimSpace(e)
	if e == "" {
		return ""
	}
	at := strings.LastIndex(e, "@")
	if at <= 0 {
		return "***"
	}
	local := []rune(e[:at])
	keep := 2
	if len(local) < 3 {
		keep = 1
	}
	return string(local[:keep]) + "***" + e[at:]
}

// fillTenantSummary 补上实名状态与现金余额。
//
// 查询失败不算错误：官网页面少一个余额数字可以接受，让整个 /user/me 挂掉
// （于是登录态判断也跟着挂）不可以。失败只记日志。
//
// LEFT JOIN LATERAL 而不是两条 SQL：现金账户按 priority/id 取第一个，
// 与扣费路径（payment_repo、order_service/pay_order）的选账户顺序保持一致，
// 免得页面上显示的余额和实际扣的那个账户不是同一个。
func fillTenantSummary(ctx context.Context, me *Me, tenantID int64) {
	var (
		status   int16
		balance  pgtype.Text
		currency pgtype.Text
	)
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT t.real_name_status, a.balance::text, a.currency
		FROM tenants t
		LEFT JOIN LATERAL (
			SELECT balance, currency FROM asset_accounts
			WHERE tenant_id = t.id AND type = 'cash' AND status = 1
			ORDER BY priority ASC, id ASC LIMIT 1
		) a ON TRUE
		WHERE t.id = $1 AND t.deleted_at IS NULL`, tenantID).
		Scan(&status, &balance, &currency)
	if err != nil {
		hlog.CtxWarnf(ctx, "[USER] /user/me 取租户概要失败 tenant=%d: %v", tenantID, err)
		return
	}
	me.RealNameStatus = status
	if balance.Valid {
		me.Balance = &MeBalance{Cash: balance.String, Currency: currency.String}
	}
}
