package health_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// 平台自己建的回访单不算客户的未结工单，也不算差评，不能反过来把健康分再往下扣（#124 cont-02）。
func TestCollectSignals_InternalTicketsNotCounted(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	ctx := context.Background()
	tag := fmt.Sprintf("hit%d", time.Now().UnixNano())
	id := func(sql string, args ...any) (v int64) {
		t.Helper()
		if err := globals.DB.Pool.QueryRow(ctx, sql, args...).Scan(&v); err != nil {
			t.Fatalf("%s: %v", sql, err)
		}
		return v
	}
	uid := id(`INSERT INTO users (username, password, status) VALUES ($1, '', 1) RETURNING id`, tag)
	tid := id(`INSERT INTO tenants (user_id, name, type, status) VALUES ($1, $2, 1, 1) RETURNING id`, uid, tag)
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tickets WHERE tenant_id = $1`, tid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tid)
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, uid)
	})
	add := func(n int, relatedType string, status, rating int) {
		id(`WITH i AS (INSERT INTO tickets (ticket_no, tenant_id, user_id, title, content, status, rating, related_type)
			SELECT left(md5(random()::text), 20) || g, $1, $2, 't', '', $4, $5, $3 FROM generate_series(1, $6) g RETURNING id) SELECT COUNT(*) FROM i`,
			tid, uid, relatedType, status, rating, n)
	}
	signals := func() tenantSignals {
		for _, s := range collectSignals(ctx) {
			if s.tenantID == tid {
				return s
			}
		}
		t.Fatal("没取到这个客户")
		return tenantSignals{}
	}
	add(3, "internal:health", 2, 0)
	add(1, "internal:health", 4, 1)
	add(2, "health", 2, 0)
	if s := signals(); s.openTickets != 0 || s.badRatings != 0 {
		t.Errorf("内部单被算进去了：未关闭 %d 张、差评 %d 条", s.openTickets, s.badRatings)
	}
	add(2, "", 1, 0)
	add(1, "instance", 3, 0)
	add(1, "", 4, 2)
	if s := signals(); s.openTickets != 3 || s.badRatings != 1 {
		t.Errorf("对照：客户自己的单未关闭 %d 张、差评 %d 条，应该 3 / 1", s.openTickets, s.badRatings)
	}
}
