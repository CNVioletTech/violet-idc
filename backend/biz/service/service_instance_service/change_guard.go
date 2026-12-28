package service_instance_service

// 续费单、升配单付款时的核对。
//
// 这两种单的价钱是按开单那一刻机器的配置、单价、到期日算的，付款可以晚到 30 分钟以后。中间机器变了
// （升了配、续了费、约了降配、后台改了价），单上的价就不再对应现在这台机器，不能照旧收。
// 所以开单时把机器当时的样子记进明细（pricing_snapshot.base），付款时在锁订单的同一个事务里再比一次，
// 不一样就不收，让客户重新下单。渠道已经把钱收了的不能拒，记成没算进订单（order_service.ApplyGatewayMoneyTx）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"sort"
	"strings"
	"time"

	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/pricing_service"
	"Printf/backend_template/biz/service/renewal_policy"
	"Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/money"
	"Printf/backend_template/pkg/plugin"
	"Printf/backend_template/pkg/postgres/types"
	"Printf/backend_template/pkg/specrule"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype/zeronull"
	"github.com/shopspring/decimal"
)

// instanceBase 机器在某一刻和算钱有关的样子，记进订单明细的 pricing_snapshot.base。
func instanceBase(si *entity.ServiceInstance) map[string]any {
	expires := ""
	if t := time.Time(si.ExpiresAt); !t.IsZero() {
		expires = t.UTC().Format(time.RFC3339Nano)
	}
	pending := ""
	if p := renewal_policy.PendingOf(any(si.Extra)); p.Booked {
		pending = p.Since + " " + p.Price
	}
	return map[string]any{
		"price":   money.Normalize(si.CurrentPrice),
		"cycle":   string(si.BillingCycle),
		"specs":   specsDigest(any(si.Specs)),
		"pending": pending,
		"expires": expires,
	}
}

// specsDigest 规格的指纹，只用来比较变没变。服务端自己写的键（_ 开头的内部键、渠道回写的配额）不算：
// 它们会在后台自己变，和客户买的配置无关。
func specsDigest(specs any) string {
	m, _ := specs.(map[string]any)
	lines := make([]string, 0, len(m))
	for k, v := range m {
		if strings.HasPrefix(k, "_") || strings.HasSuffix(k, "_limit") || plugin.SpecLimitKeys[k] {
			continue
		}
		if s := specrule.Str(v); s != "" {
			lines = append(lines, k+"="+s)
		}
	}
	sort.Strings(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:12])
}

// CheckChangeOrder 付款前核对订单里的续费、升配明细还能不能按原价付。必须在锁住订单行的事务里调。
//
//	Success               能付（没有这类明细的也回 Success）
//	OrderInstanceChanged  机器和开单时不一样了，要重新下单
//	OrderInstanceBusy     同一台机器刚付的另一张单还没办完，稍后再付
//	UpgradeNeedsRenew 等   机器现在的状态办不了这张单（已到期、已停机、已终止）
//	SystemError           没查成，这次先别收
//	别的业务自己的码        企业邮箱等非商品行没核对过（见 RegisterExtChangeChecker）
//
// 同一台机器的两张单可能同时在付：先拿这台机器的事务锁，后付的那张等前一张提交了再看。
// 不锁实例行——自动续费是先锁余额、再锁实例，这里是先锁订单、后面还要锁余额，锁实例行会和它互相死锁。
func CheckChangeOrder(ctx context.Context, tx pgx.Tx, orderID int64) int {
	rows, err := tx.Query(ctx, `
		SELECT oi.service_instance_id, oi.type, oi.unit_price::numeric::text, o.total_amount::numeric::text,
		       COALESCE(oi.pricing_snapshot->'base', '{}'::jsonb)
		  FROM order_items oi JOIN orders o ON o.id = oi.order_id
		 WHERE oi.order_id = $1 AND oi.type IN ('renew', 'upgrade') AND oi.service_instance_id > 0
		 ORDER BY oi.service_instance_id`, orderID)
	if err != nil {
		hlog.CtxErrorf(ctx, "check change order %d: %v", orderID, err)
		return code.SystemError
	}
	var items []changeItem
	for rows.Next() {
		var it changeItem
		if err = rows.Scan(&it.siID, &it.typ, &it.unitPrice, &it.total, &it.base); err != nil {
			break
		}
		items = append(items, it)
	}
	rows.Close()
	if err == nil {
		err = rows.Err()
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "check change order %d: %v", orderID, err)
		return code.SystemError
	}
	for _, it := range items {
		if rc := it.check(ctx, tx, orderID); rc != code.Success {
			hlog.CtxWarnf(ctx, "check change order %d: si=%d %s 单不能再按原价付，code=%d", orderID, it.siID, it.typ, rc)
			return rc
		}
	}
	return runExtChangeCheckers(ctx, tx, orderID) // 企业邮箱这类非商品行，各自核对
}

type changeItem struct {
	siID             int64
	typ              string // renew / upgrade
	unitPrice, total string
	base             map[string]any // 开单时机器的样子；这个版本以前开的单没有
}

func (it changeItem) check(ctx context.Context, tx pgx.Tx, orderID int64) int {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended('instance_change_pay:' || $1::bigint::text, 0))`, it.siID); err != nil {
		hlog.CtxErrorf(ctx, "check change order %d: lock si=%d: %v", orderID, it.siID, err)
		return code.SystemError
	}
	// 付了钱、还没办到机器上的：机器现在的样子还是旧的，比了也不准。续费单之间不影响对方的价，只挡别的组合。
	// 正常几秒就办完；事件丢了的由对账任务几分钟内补上。更久的是出了故障，不能一直挡着客户续费
	var busy bool
	if err := tx.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM order_items oi JOIN orders o ON o.id = oi.order_id
			 WHERE oi.service_instance_id = $1 AND o.id <> $2 AND o.status = 1
			   AND (oi.type = 'upgrade' OR (oi.type = 'renew' AND $3::text = 'upgrade'))
			   AND ((o.extra->>'provisioned_at') IS NULL OR (o.extra->>'provisioning') = 'true') AND o.paid_at > NOW() - INTERVAL '15 minutes')`,
		it.siID, orderID, it.typ).Scan(&busy); err != nil {
		hlog.CtxErrorf(ctx, "check change order %d: %v", orderID, err)
		return code.SystemError
	}
	if busy {
		return code.OrderInstanceBusy
	}

	si, err := loadForCheck(ctx, tx, it.siID)
	if errors.Is(err, pgx.ErrNoRows) {
		return code.ServiceInstanceNotFound
	}
	if err != nil {
		hlog.CtxErrorf(ctx, "check change order %d: load si=%d: %v", orderID, it.siID, err)
		return code.SystemError
	}
	switch {
	case si.Status == repo.ServiceInstanceStatusTerminated:
		return code.ServiceInstanceTerminated
	case it.typ == "upgrade" && (si.Status == repo.ServiceInstanceStatusExpired || pricing_service.NeedsRenew(si, time.Now())):
		return code.UpgradeNeedsRenew
	case it.typ == "upgrade" && si.Status != repo.ServiceInstanceStatusActive:
		return code.UpgradeNotAllowed
	}
	if len(it.base) == 0 {
		return it.checkWithoutBase(ctx, tx, si)
	}
	now := instanceBase(si)
	for k, v := range now {
		if k == "expires" && it.typ == "renew" {
			continue // 续费不管到期日变没变，都是接着往后加
		}
		if it.base[k] != v {
			hlog.CtxInfof(ctx, "check change order %d: si=%d %s 变了：开单时 %v，现在 %v", orderID, it.siID, k, it.base[k], v)
			return code.OrderInstanceChanged
		}
	}
	return code.Success
}

// checkWithoutBase 升级到这个版本以前开的单，没记开单时机器的样子：按现在的情况重算一遍，
// 续费的单价没变、升配的差价没有变多，就照原单付。
func (it changeItem) checkWithoutBase(ctx context.Context, tx pgx.Tx, si *entity.ServiceInstance) int {
	if it.typ == "renew" {
		perCycle, _, rc := renewPerCycle(ctx, tx, si)
		if rc != code.Success {
			return rc
		}
		if money.Cmp(perCycle, it.unitPrice) != 0 {
			return code.OrderInstanceChanged
		}
		return code.Success
	}
	newPrice := money.Parse(it.unitPrice)
	if newPrice.LessThan(money.Parse(si.CurrentPrice)) {
		return code.OrderInstanceChanged
	}
	// 开通费当时没有单独记，那时候也只按一期算，这里按没有算
	diff, _, rc := pricing_service.UpgradeDiff(ctx, tx, si, newPrice, decimal.Zero, time.Now())
	if rc == code.Success && diff.GreaterThan(money.Parse(it.total)) {
		return code.OrderInstanceChanged
	}
	return rc
}

// loadForCheck 在付款的事务里读机器现在的样子（不再从连接池另拿一条连接）。
func loadForCheck(ctx context.Context, tx pgx.Tx, siID int64) (*entity.ServiceInstance, error) {
	var (
		si           = &entity.ServiceInstance{Id: siID}
		specs, extra map[string]any
		cycle        string
		// 剩几期要用到买的日子和当前周期（pricing_service.UpgradeDiff）：少读一个，月底买的机器就会多算出一两天
		expires, cycleStart, cycleEnd, purchased, created *time.Time
	)
	if err := tx.QueryRow(ctx, `
		SELECT status, product_id, tenant_id, COALESCE(billing_type, ''), COALESCE(billing_cycle, ''), current_price::numeric::text,
		       expires_at, current_cycle_start, current_cycle_end, purchased_at, created_at,
		       CASE WHEN jsonb_typeof(specs) = 'object' THEN specs ELSE '{}'::jsonb END,
		       CASE WHEN jsonb_typeof(extra) = 'object' THEN extra ELSE '{}'::jsonb END
		  FROM service_instances WHERE id = $1 AND deleted_at IS NULL`, siID).
		Scan(&si.Status, &si.ProductId, &si.TenantId, &si.BillingType, &cycle, &si.CurrentPrice,
			&expires, &cycleStart, &cycleEnd, &purchased, &created, &specs, &extra); err != nil {
		return nil, err
	}
	si.BillingCycle, si.Specs, si.Extra = zeronull.Text(cycle), specs, extra
	at := func(t *time.Time) (v time.Time) {
		if t != nil {
			v = *t
		}
		return v
	}
	si.ExpiresAt, si.PurchasedAt = types.ZeroNullJsonTime(at(expires)), types.ZeroNullJsonTime(at(purchased))
	si.CurrentCycleStart, si.CurrentCycleEnd = types.ZeroNullJsonTime(at(cycleStart)), types.ZeroNullJsonTime(at(cycleEnd))
	si.CreatedAt = types.JsonTime(at(created))
	return si, nil
}
