// Package zone_policy 可用区的合规要求（强制实名 / 需要备案 / IP 白名单）怎么算。
//
// 每一项取值：可用区单独设置（zone_settings.*_policy = on / off）优先，否则（inherit）跟随全站开关：
//
//	compliance.realname_required  强制实名（全站默认），出厂为关
//	compliance.icp_required       需要备案（全站默认），出厂为关
//	compliance.ip_whitelist       IP 白名单（全站默认），出厂为关
//
// 全站开关放在站点配置（site_configs，分组 features），与 features.realname 无关：
// features.realname 只管「实名认证入口显示不显示」，出厂为开。如果「跟随全局」跟它，
// 升级后所有老地域都会立刻开始拦未实名客户——那就改了老站点的下单行为。
//
// 这一步只有实名会拦下单（客户自助下单那一条路径，且只在商业版生效，见 edition.DeliveryRealNameGate）；
// 备案、白名单只存储并在选购页接口里返回要求。
//
// 单独成包而不放在 delivery_service：订单服务要调它，这个包只依赖 globals / entity / edition，
// 不会把交付模块的其它依赖带进下单链路。
package zone_policy

import (
	"context"
	"errors"
	"strings"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/edition"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 全站开关（site_configs.config_key）。
const (
	SiteKeyRealName    = "compliance.realname_required"
	SiteKeyICP         = "compliance.icp_required"
	SiteKeyIPWhitelist = "compliance.ip_whitelist"
)

// 实名状态（tenants.real_name_status）：1 = 已实名。
const realNameVerified int16 = 1

// Item 一项要求的计算结果。
type Item struct {
	Required bool `json:"required"`
	// Policy 可用区上的设置：inherit / on / off
	Policy string `json:"policy"`
	// Source 结论来自哪：zone（可用区单独设置）/ global（跟随全站）
	Source string `json:"source"`
}

// Requirements 一个可用区的三项要求。
type Requirements struct {
	ZoneID      int64 `json:"zone_id"`
	RealName    Item  `json:"realname"`
	ICP         Item  `json:"icp"`
	IPWhitelist Item  `json:"ip_whitelist"`
}

// Globals 三个全站开关的当前值。
type Globals struct {
	RealName    bool `json:"realname_required"`
	ICP         bool `json:"icp_required"`
	IPWhitelist bool `json:"ip_whitelist"`
}

// ReadGlobals 读全站开关；读不到（没有这一行 / 库不可用）一律按关。
func ReadGlobals(ctx context.Context) Globals {
	var g Globals
	if globals.DB == nil || globals.DB.Pool == nil {
		return g
	}
	rows, err := globals.DB.Pool.Query(ctx, `SELECT config_key, config_value FROM site_configs WHERE config_key = ANY($1)`,
		[]string{SiteKeyRealName, SiteKeyICP, SiteKeyIPWhitelist})
	if err != nil {
		hlog.CtxWarnf(ctx, "zone_policy: 读全站合规开关失败，按关处理: %v", err)
		return g
	}
	defer rows.Close()
	for rows.Next() {
		var k, v string
		if rows.Scan(&k, &v) != nil {
			continue
		}
		on := isTrue(v)
		switch k {
		case SiteKeyRealName:
			g.RealName = on
		case SiteKeyICP:
			g.ICP = on
		case SiteKeyIPWhitelist:
			g.IPWhitelist = on
		}
	}
	return g
}

func isTrue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "true", "1", "on", "yes":
		return true
	}
	return false
}

// Resolve 一项要求：可用区 on/off 优先，其余跟随全站。
func Resolve(policy string, global bool) Item {
	switch policy {
	case entity.ZonePolicyOn:
		return Item{Required: true, Policy: policy, Source: "zone"}
	case entity.ZonePolicyOff:
		return Item{Required: false, Policy: policy, Source: "zone"}
	}
	return Item{Required: global, Policy: entity.ZonePolicyInherit, Source: "global"}
}

// zonePolicies 读一个可用区的三项设置；没有设置行 / 表还没建 → 全部 inherit。
//
// 读失败一律按「没有单独设置」处理并记日志，不拦单：zone_settings 是新表，
// 关了自动迁移的环境升级后可能还没建，这时如果按失败拦截，所有带地域的订单都下不了。
func zonePolicies(ctx context.Context, zoneID int64) (realname, icp, ipwl string) {
	realname, icp, ipwl = entity.ZonePolicyInherit, entity.ZonePolicyInherit, entity.ZonePolicyInherit
	if zoneID <= 0 || globals.DB == nil || globals.DB.Pool == nil {
		return
	}
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT realname_policy, icp_policy, ip_whitelist_policy FROM zone_settings WHERE zone_id = $1`, zoneID).
		Scan(&realname, &icp, &ipwl)
	if err != nil {
		var pe *pgconn.PgError
		if !errors.Is(err, pgx.ErrNoRows) && !(errors.As(err, &pe) && pe.Code == "42P01") {
			hlog.CtxWarnf(ctx, "zone_policy: 读可用区 %d 设置失败，按跟随全局处理: %v", zoneID, err)
		}
		return entity.ZonePolicyInherit, entity.ZonePolicyInherit, entity.ZonePolicyInherit
	}
	return
}

// ForZone 一个可用区的三项要求（g 为 nil 时现读全站开关）。
func ForZone(ctx context.Context, zoneID int64, g *Globals) Requirements {
	if g == nil {
		gg := ReadGlobals(ctx)
		g = &gg
	}
	rn, icp, ipwl := zonePolicies(ctx, zoneID)
	return Requirements{
		ZoneID:      zoneID,
		RealName:    Resolve(rn, g.RealName),
		ICP:         Resolve(icp, g.ICP),
		IPWhitelist: Resolve(ipwl, g.IPWhitelist),
	}
}

// RealNameGateEnabled 下单实名检查在本构建里是否生效（社区版没有实名功能，不拦）。
func RealNameGateEnabled() bool { return edition.DeliveryHas(edition.DeliveryRealNameGate) }

// RealNameBlocked 客户自助下单是否要被实名拦下（检查在本构建生效、客户还没通过实名时才可能拦）：
//   - 订单带了可用区：按这个可用区的设置——单独设成「开」/「关」的以它为准，跟随全局的看全站开关；
//   - 没带可用区（不选可用区下单、购物车结算）：看全站开关。以前这里直接放行，全站「强制实名」
//     打开后不选可用区照样能下单（复查 S5）。
//
// 已知的口子（第三步做完之前堵不严，对接说明里写明了）：全站关、某个可用区单独设成「开」时，
// 客户不选这个可用区（或选别的区）就绕过去了——这一步开通还不看可用区，开出来的机器一样。
//
// 不看商品的「实名要求」；下单路径用 RealNameBlockFor（商品 → 可用区 → 全站，见 product.go）。
func RealNameBlocked(ctx context.Context, zoneID int64, realNameStatus int16) bool {
	return RealNameBlockFor(ctx, 0, zoneID, realNameStatus) != RealNameNotBlocked
}

// RealNameVerified 是否已实名。
func RealNameVerified(status int16) bool { return status == realNameVerified }
