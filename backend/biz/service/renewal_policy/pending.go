package renewal_policy

import (
	"time"

	"Printf/backend_template/pkg/money"
)

// Pending 客户约好、还没生效的降配（暂存在 service_instances.extra 的 pending_*）。零值 = 没约。
type Pending struct {
	Booked bool   // 约了降配
	Since  string // 约的时刻（pending_since），用来认是哪一次
	Price  string // 降配后的单周期价；当时算不出来的是空串，按现价算
	// PaidFrom 到期前就提前续了费的：从原到期日起的这段时间已经按降配价付过钱，降配也在那一刻生效
	// （extra.pending_defer，见 billing_engine.applyDeferredPendingSpecs）。零值 = 没有提前续。
	PaidFrom time.Time
}

// PendingOf 从实例的 extra 里读约好的降配。
func PendingOf(extra any) Pending {
	m, _ := extra.(map[string]any)
	if _, ok := m["pending_specs"]; !ok {
		return Pending{}
	}
	p := Pending{Booked: true, Since: str(m["pending_since"])}
	if v := str(m["pending_price"]); v != "" {
		p.Price = money.Normalize(v)
	}
	// 只认这一次降配的提前续标记：标记是上一次降配留下的，说明这一次还没按降配价收过钱
	if d, ok := m["pending_defer"].(map[string]any); ok && str(d["since"]) == p.Since {
		if at, err := time.Parse(time.RFC3339Nano, str(d["at"])); err == nil {
			p.PaidFrom = at
		}
	}
	return p
}

func str(v any) string {
	s, _ := v.(string)
	return s
}
