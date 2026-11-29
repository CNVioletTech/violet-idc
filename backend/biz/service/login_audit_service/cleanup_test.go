package login_audit_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/internal/globals"
)

// setupCleanupEnv 初始化 globals（Cleanup 直接依赖 globals.DB.Pool）
func setupCleanupEnv(t *testing.T) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
}

// seedRecord 插一条指定账龄的登录记录，用完即删，避免污染真实审计数据
func seedRecord(t *testing.T, ctx context.Context, tag string, ageDays int) int64 {
	t.Helper()
	username := fmt.Sprintf("cleanup_ut_%s_%d", tag, time.Now().UnixNano())
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx, `
		INSERT INTO login_records (admin_id, username, ip, login_type, tenant_id, created_at, result, subject_type)
		VALUES (NULL, $1, '10.255.0.1', 0, 0, now() - ($2 || ' days')::interval, 2, 'admin')
		RETURNING id`, username, fmt.Sprint(ageDays)).Scan(&id); err != nil {
		t.Fatalf("seed login_record: %v", err)
	}
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), "DELETE FROM login_records WHERE id = $1", id)
	})
	return id
}

func recordExists(t *testing.T, ctx context.Context, id int64) bool {
	t.Helper()
	var n int
	if err := globals.DB.Pool.QueryRow(ctx,
		"SELECT count(*) FROM login_records WHERE id = $1", id).Scan(&n); err != nil {
		t.Fatalf("count login_record: %v", err)
	}
	return n > 0
}

func setRetentionConfigValue(ctx context.Context, value string) {
	_, _ = globals.DB.Pool.Exec(ctx, `
		INSERT INTO config (key, value, description, title, user_visible, type)
		VALUES ('login_audit.retention_days', $1, '登录日志保留天数', '登录日志保留天数', false, 'number')
		ON CONFLICT (key) DO UPDATE SET value = EXCLUDED.value`, value)
}

// setRetentionConfig 临时改 config 表里的保留天数，测试结束还原
func setRetentionConfig(t *testing.T, ctx context.Context, value string) {
	t.Helper()
	var old string
	restore := globals.DB.Pool.QueryRow(ctx,
		"SELECT value FROM config WHERE key = 'login_audit.retention_days'").Scan(&old) == nil

	setRetentionConfigValue(ctx, value)
	t.Cleanup(func() {
		if restore {
			setRetentionConfigValue(context.Background(), old)
			return
		}
		_, _ = globals.DB.Pool.Exec(context.Background(),
			"DELETE FROM config WHERE key = 'login_audit.retention_days'")
	})
}

// clearRetentionConfig 临时移除保留期配置以测默认值，结束时把原值还回去
func clearRetentionConfig(t *testing.T, ctx context.Context) {
	t.Helper()
	var old string
	err := globals.DB.Pool.QueryRow(ctx,
		"SELECT value FROM config WHERE key = 'login_audit.retention_days'").Scan(&old)
	if _, derr := globals.DB.Pool.Exec(ctx,
		"DELETE FROM config WHERE key = 'login_audit.retention_days'"); derr != nil {
		t.Fatalf("clear retention config: %v", derr)
	}
	if err == nil {
		t.Cleanup(func() { setRetentionConfigValue(context.Background(), old) })
	}
}

// TestCleanup_DefaultRetention 未配置时按 90 天清理：超期的删掉，没超期的一条都不能少。
// 误删新记录等于把最近的攻击痕迹一起抹了，比不清理更糟。
func TestCleanup_DefaultRetention(t *testing.T) {
	setupCleanupEnv(t)
	ctx := context.Background()
	clearRetentionConfig(t, ctx)

	old := seedRecord(t, ctx, "old", 100)
	edge := seedRecord(t, ctx, "edge", 89)
	fresh := seedRecord(t, ctx, "fresh", 0)

	Cleanup(ctx)

	if recordExists(t, ctx, old) {
		t.Error("100 天前的记录应被清理")
	}
	if !recordExists(t, ctx, edge) {
		t.Error("89 天前的记录未超过 90 天保留期，不应被清理")
	}
	if !recordExists(t, ctx, fresh) {
		t.Error("刚写入的记录不应被清理")
	}
}

// TestCleanup_ConfigOverride config 表里的保留天数要真的生效，否则这个可调项是假的
func TestCleanup_ConfigOverride(t *testing.T) {
	setupCleanupEnv(t)
	ctx := context.Background()

	setRetentionConfig(t, ctx, "30")
	over := seedRecord(t, ctx, "over30", 45)
	under := seedRecord(t, ctx, "under30", 20)

	Cleanup(ctx)

	if recordExists(t, ctx, over) {
		t.Error("保留期改成 30 天后，45 天前的记录应被清理")
	}
	if !recordExists(t, ctx, under) {
		t.Error("20 天前的记录在 30 天保留期内，不应被清理")
	}
}

// TestCleanup_RejectsTooShortRetention 保留期被配成极小值时必须退回默认值。
// 配置页上手滑填个 1，审计链就没了，这种自毁操作不能照单执行。
func TestCleanup_RejectsTooShortRetention(t *testing.T) {
	setupCleanupEnv(t)
	ctx := context.Background()

	setRetentionConfig(t, ctx, "1")
	if got := retentionDays(ctx); got != defaultRetentionDays {
		t.Errorf("非法保留期应退回默认值 %d, 实际 %d", defaultRetentionDays, got)
	}

	recent := seedRecord(t, ctx, "recent", 10)
	Cleanup(ctx)
	if !recordExists(t, ctx, recent) {
		t.Error("保留期非法时不得按 1 天清理，10 天前的记录应保留")
	}
}
