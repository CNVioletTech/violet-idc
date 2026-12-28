// Package transfer_service 客户自助实例过户（商业版）。
//
// 流程：A 发起（按 B 的账号 / 手机 / 邮箱定位 B）→ B 在控制台看到待接受的过户，
// 接受前展示续费价和到期时间 → B 接受才生效；A 在 B 处理前可撤回；72 小时没人
// 处理自动失效；管理端可强制取消；站点开关 features.instance_transfer 可整体关掉。
//
// 生效时一个事务里做完：作废 A 名下这台实例未付的续费账单 → 实例（连同挂在实例上的
// 附加资源、自动续费设置）改归 B → 过户单置为已接受。哪些情况不能过户见 eligibility.go。
// 第一版不收转让费，所以全程不碰 transaction_records / asset_transactions / 余额。
package transfer_service

import (
	"context"
	"crypto/rand"
	"fmt"
	"math/big"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/biz/service/service_instance_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/money"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
)

// 站点开关（site_configs，后台「站点信息 › 功能开关」；前端从 /api/v1/site/bootstrap 读同一个键）。
const (
	SiteKeyEnabled = "features.instance_transfer"
	// PendingTTL 待处理的过户多久没人管就失效。
	PendingTTL = 72 * time.Hour
	// maxRemarkRunes 发起方留言上限。
	maxRemarkRunes = 200
)

// Actor 客户侧操作人。
type Actor struct {
	TenantID int64
	UserID   int64
	Role     string
	Name     string
	IP       string
}

// AdminActor 管理端操作人。
type AdminActor struct {
	AdminID int64
	Name    string
	IP      string
}

// querier 事务与连接池共用的那几个方法。
type querier interface {
	QueryRow(ctx context.Context, sql string, args ...any) pgx.Row
	Query(ctx context.Context, sql string, args ...any) (pgx.Rows, error)
	Exec(ctx context.Context, sql string, args ...any) (pgconn.CommandTag, error)
}

// Enabled 站点开关：没配或配成 true 都算开；只有显式 "false" 才关。
func Enabled(ctx context.Context) bool {
	if globals.DB == nil || globals.DB.Pool == nil {
		return false
	}
	var v string
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT config_value FROM site_configs WHERE config_key = $1`, SiteKeyEnabled).Scan(&v); err != nil {
		return true
	}
	return strings.TrimSpace(strings.ToLower(v)) != "false"
}

// SetEnabled 写站点开关。
func SetEnabled(ctx context.Context, on bool) error {
	v := "false"
	if on {
		v = "true"
	}
	_, err := globals.DB.Pool.Exec(ctx, `
		INSERT INTO site_configs (config_key, config_value, value_type, config_group, label, sort, created_at, updated_at)
		VALUES ($1, $2, 'bool', 'features', '实例过户', 60, NOW(), NOW())
		ON CONFLICT (config_key) DO UPDATE SET config_value = EXCLUDED.config_value, updated_at = NOW()`,
		SiteKeyEnabled, v)
	return err
}

// instRow 过户关心的实例字段。
type instRow struct {
	ID             int64
	TenantID       int64
	ProductID      int64
	Name           string
	Identifier     string
	Status         int16
	BillingType    string
	BillingCycle   string
	CurrentPrice   string
	BillingStatus  string
	ExpiresAt      *time.Time
	AutoRenew      bool
	PendingSpecs   bool
	ProductName    string
	ResourceTypeID int64
}

func loadInstance(ctx context.Context, q querier, id int64, lock bool) (*instRow, error) {
	sql := `
		SELECT si.id, si.tenant_id, si.product_id, si.name, COALESCE(si.identifier, ''), si.status,
		       si.billing_type, COALESCE(si.billing_cycle, ''), si.current_price::text,
		       COALESCE(si.billing_status, 'normal'), si.expires_at, COALESCE(si.auto_renew, false),
		       COALESCE(si.extra ? 'pending_specs', false), COALESCE(p.name, ''), COALESCE(p.resource_type_id, 0)
		  FROM service_instances si
		  LEFT JOIN products p ON p.id = si.product_id
		 WHERE si.id = $1 AND si.deleted_at IS NULL`
	if lock {
		sql += ` FOR UPDATE OF si`
	}
	var r instRow
	if err := q.QueryRow(ctx, sql, id).Scan(&r.ID, &r.TenantID, &r.ProductID, &r.Name, &r.Identifier, &r.Status,
		&r.BillingType, &r.BillingCycle, &r.CurrentPrice, &r.BillingStatus, &r.ExpiresAt, &r.AutoRenew,
		&r.PendingSpecs, &r.ProductName, &r.ResourceTypeID); err != nil {
		return nil, err
	}
	return &r, nil
}

// instanceNo 与 service_instance_service.InstanceNoOf 同一口径。
func (r *instRow) instanceNo() string {
	return service_instance_service.InstanceNoOf(&entity.ServiceInstance{Name: r.Name, Identifier: toText(r.Identifier)})
}

// renewalPrice 续费单周期价（与手工续费 / 自动续费同一入口）。事务里传 tx。
func (r *instRow) renewalPrice(ctx context.Context, q querier) string {
	return money.Normalize(renewal_policy.ResolvePerCycleIn(ctx, q, renewal_policy.Input{
		ProductID: r.ProductID, BillingType: r.BillingType, BillingCycle: r.BillingCycle, CurrentPrice: r.CurrentPrice,
	}).PerCycle)
}

func newTransferNo() string {
	n, err := rand.Int(rand.Reader, big.NewInt(10000))
	if err != nil {
		n = big.NewInt(time.Now().UnixNano() % 10000)
	}
	return fmt.Sprintf("TR%s%04d", time.Now().Format("20060102150405"), n.Int64())
}

func fmtTime(t *time.Time) string {
	if t == nil || t.IsZero() {
		return ""
	}
	return t.Local().Format("2006-01-02 15:04:05")
}

func isManager(role string) bool { return middleware.TenantRoleIsManager(role) }
