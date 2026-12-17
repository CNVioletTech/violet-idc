package referral_service

// 推广返佣出厂默认关（2.6.3.0 复查 smart-1，主人 12-15 定 Q78）。
//
// loadConfig 在 config 表里没有 referral.enabled 时按「开着、10%、7 天」算——这是原商业版一贯的默认值。
// 2.6.3.0 只剩一个版本以后，两种库会碰上这个默认值、而站长从没见过返佣：
//   - 原社区版站点升上来：社区版里注册绑推荐人、付款记佣都是空函数，返佣两张表一直是空的，
//     升级当天起就按 10% 对外返现（客户开个小号带自己的推广码就能拿）；
//   - 全新安装：同样没有这一行。
//
// 所以启动时补一次：config 里没有 referral.enabled、referrals 和 referral_commissions 都是空的（从没人用过返佣），
// 就写 referral.enabled=false。在用返佣的老站（有推荐关系或佣金记录，或者站长存过返佣配置）一律不动。
// 判错了也只是关着（没人会少拿钱），站长到「财务 › 分析 › 返佣结算 › 返佣配置」里打开就行。
//
// 只做一次：判过就在 migrations 表记一行 data_2630_referral_default_off（照 data_2621_migrated_renewal_price 的写法），
// 之后站长自己打开、或者把这行配置删掉，都不会再被改回去。
//
// 不挂在自动迁移里：返佣两张表在原社区版的库里本来就有，关了自动迁移的站（主人 Q72）换上新程序、
// 还没跑 smart migrate 就启动，返佣已经生效了。所以服务启动时（不看 APP_DATABASE_AUTO_MIGRATE）
// 和 smart migrate 里各调一次。

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"
)

// defaultOffMarker 做过一次的标记（migrations.version）。
const defaultOffMarker = "data_2630_referral_default_off"

type defaultOffDB interface {
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
}

// EnsureDefaultOff 从没用过返佣的库写 referral.enabled=false（只做一次，见文件头）。
// 返回这次做了什么，给启动日志看；之前做过、或者表还没建时返回空串。出错不影响启动，下次启动再试。
func EnsureDefaultOff(ctx context.Context, pool *pgxpool.Pool) (string, error) {
	if pool == nil {
		return "", nil
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return "", err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	did, err := ensureDefaultOff(ctx, tx)
	if err != nil {
		return "", err
	}
	if err := tx.Commit(ctx); err != nil {
		return "", err
	}
	return did, nil
}

func ensureDefaultOff(ctx context.Context, db defaultOffDB) (string, error) {
	// 表名不带 schema：按连接的 search_path 找（生产就是 public）
	var ready bool
	if err := db.QueryRow(ctx, `SELECT to_regclass('config') IS NOT NULL AND to_regclass('migrations') IS NOT NULL
		AND to_regclass('referrals') IS NOT NULL AND to_regclass('referral_commissions') IS NOT NULL`).Scan(&ready); err != nil {
		return "", err
	}
	if !ready {
		// 全新安装关了自动迁移、还没跑 smart migrate：等建了表的那次（smart migrate 或下次启动）再判
		return "", nil
	}
	var done, configured, used bool
	if err := db.QueryRow(ctx, `SELECT
		EXISTS (SELECT 1 FROM migrations WHERE version = $1),
		EXISTS (SELECT 1 FROM config WHERE key = 'referral.enabled'),
		EXISTS (SELECT 1 FROM referrals) OR EXISTS (SELECT 1 FROM referral_commissions)`, defaultOffMarker).
		Scan(&done, &configured, &used); err != nil {
		return "", err
	}
	if done {
		return "", nil
	}
	var did string
	switch {
	case configured:
		did = "推广返佣：站长存过返佣配置，不动"
	case used:
		did = "推广返佣：已经在用（有推荐关系或佣金记录），保持开着"
	default:
		// 和后台「返佣配置」保存时写的是同一种行（biz/handler/referral AdminSetConfig）
		if _, err := db.Exec(ctx, `INSERT INTO config (key, value, title, description, config_group, user_visible, type)
			VALUES ('referral.enabled', 'false', '推广返佣', '推广返佣配置', 'referral', false, 'string')
			ON CONFLICT (key) DO NOTHING`); err != nil {
			return "", err
		}
		did = "推广返佣：从没用过，默认关闭（referral.enabled=false；要用到 财务 › 分析 › 返佣结算 › 返佣配置 里打开）"
	}
	if _, err := db.Exec(ctx, `INSERT INTO migrations (version, name, checksum) VALUES ($1, $2, '2630')
		ON CONFLICT (version) DO NOTHING`, defaultOffMarker, fmt.Sprintf("2.6.3.0 %s", did)); err != nil {
		return "", err
	}
	return did, nil
}

// Enabled 推广返佣现在开着没有（config 表 referral.enabled，没有这一行时按开着算，见 loadConfig）。
// 客户中心的「推广返佣」入口、推广码都看它（站点信息接口带 features.referral）。
func Enabled(ctx context.Context) bool { return loadConfig(ctx).Enabled }
