package repo

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// TestTenantRepo_Seed inserts 1 user + 1 tenant, asserts via SELECT COUNT, cleans up.
func TestTenantRepo_Seed(t *testing.T) {
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	// 注: defer 是 LIFO, 所以下面的清理 defers 会先于 globals.Close 执行.
	defer globals.Close()

	ctx := context.Background()
	suffix := time.Now().UnixNano()
	username := fmt.Sprintf("repo_seed_user_%d", suffix)
	tenantName := fmt.Sprintf("repo_seed_tenant_%d", suffix)

	// 1) seed user
	var userID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status, permission) VALUES ($1, $2, 1, 2) RETURNING id`,
		username, "hash:disabled",
	).Scan(&userID); err != nil {
		t.Fatalf("insert user failed: %v", err)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM users WHERE id = $1`, userID)
	}()

	// 2) seed tenant
	var tenantID int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO tenants (user_id, name, type, status, real_name_status, credit_limit, balance_alert_threshold)
		 VALUES ($1, $2, 1, 1, 0, 0, 0) RETURNING id`,
		userID, tenantName,
	).Scan(&tenantID); err != nil {
		t.Fatalf("insert tenant failed: %v", err)
	}
	defer func() {
		_, _ = globals.DB.Pool.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, tenantID)
	}()

	// 3) verify via SELECT COUNT
	var n int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`SELECT COUNT(*) FROM tenants WHERE id = $1 AND user_id = $2 AND deleted_at IS NULL`,
		tenantID, userID,
	).Scan(&n); err != nil {
		t.Fatalf("count failed: %v", err)
	}
	if n != 1 {
		t.Errorf("expected count 1 got %d", n)
	}

	// 4) verify via repo helper
	repoInst := NewTenantRepo()
	if got := repoInst.FindByID(ctx, tenantID); got == nil {
		t.Errorf("FindByID returned nil for id=%d", tenantID)
	} else if got.Name != tenantName {
		t.Errorf("FindByID name mismatch want=%s got=%s", tenantName, got.Name)
	}
	if got := repoInst.FindByUserId(ctx, userID); got == nil {
		t.Errorf("FindByUserId returned nil for user_id=%d", userID)
	}
	if c := repoInst.CountByUserId(ctx, userID); c != 1 {
		t.Errorf("CountByUserId expected 1 got %d", c)
	}
}
