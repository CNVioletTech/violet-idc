package middleware

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/password"
)

const userLoginTestPassword = "Qp#4tN8!hXe2"

// setupUserLoginEnv 初始化 globals（仓储方法直接依赖 globals.DB.Pool）
func setupUserLoginEnv(t *testing.T) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
}

// newLoginTestUser 建一个用完即删的客户账号，避免污染真实账号的锁定状态
func newLoginTestUser(t *testing.T, ctx context.Context) (int64, string) {
	t.Helper()

	hash, err := password.HashPassword(userLoginTestPassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	username := fmt.Sprintf("user_lock_test_%d", time.Now().UnixNano())
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO users (username, password, status) VALUES ($1, $2, 1) RETURNING id`,
		username, hash).Scan(&id); err != nil {
		t.Fatalf("seed user: %v", err)
	}

	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(), "DELETE FROM users WHERE id = $1", id)
	})

	return id, username
}

func setUserLockState(t *testing.T, ctx context.Context, id int64, failCount int, lockedUntil any) {
	t.Helper()
	if _, err := globals.DB.Pool.Exec(ctx,
		"UPDATE users SET login_fail_count = $1, locked_until = $2 WHERE id = $3",
		failCount, lockedUntil, id); err != nil {
		t.Fatalf("set lock state: %v", err)
	}
}

func readUserLockState(t *testing.T, ctx context.Context, id int64) (int, *time.Time) {
	t.Helper()
	var failCount int
	var lockedUntil *time.Time
	if err := globals.DB.Pool.QueryRow(ctx,
		"SELECT login_fail_count, locked_until FROM users WHERE id = $1", id).
		Scan(&failCount, &lockedUntil); err != nil {
		t.Fatalf("read lock state: %v", err)
	}
	return failCount, lockedUntil
}

func doUserLogin(ctx context.Context, username, pwd string) bool {
	user, _ := verifyUserCredentials(ctx, repo.NewUserRepo(), username, pwd)
	return user != nil
}

// doUserLoginReason 返回仅供审计的失败原因（放行时为空串）
func doUserLoginReason(ctx context.Context, username, pwd string) string {
	_, failure := verifyUserCredentials(ctx, repo.NewUserRepo(), username, pwd)
	if failure == nil {
		return ""
	}
	return failure.reason
}

// TestUserLogin_ExpiredLockDoesNotRelock 覆盖管理员侧踩过的坑：
// 锁定期已过但失败计数仍停在上限时，攻击者再送一个错误密码不能把账号重新锁上，
// 否则每 30 分钟一个错密码就能让人永远登不进来。
func TestUserLogin_ExpiredLockDoesNotRelock(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	setUserLockState(t, ctx, id, maxUserLoginFailCount, time.Now().Add(-time.Minute))

	if doUserLogin(ctx, username, "definitely-wrong") {
		t.Fatal("锁过期后的错误密码不应放行")
	}

	failCount, lockedUntil := readUserLockState(t, ctx, id)
	if failCount != 1 {
		t.Errorf("失败计数应从 0 重新累积, 期望 1, 实际 %d", failCount)
	}
	if lockedUntil != nil && lockedUntil.After(time.Now()) {
		t.Errorf("锁不该被这一次失败重新推后, locked_until=%v", lockedUntil)
	}

	if !doUserLogin(ctx, username, userLoginTestPassword) {
		t.Fatal("正确密码应能登入")
	}
}

// TestUserLogin_ActiveLockRejectsCorrectPassword 保证锁定机制没被"防永久锁死"的改动一起改没
func TestUserLogin_ActiveLockRejectsCorrectPassword(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	setUserLockState(t, ctx, id, maxUserLoginFailCount, time.Now().Add(userLoginLockDuration))

	if doUserLogin(ctx, username, userLoginTestPassword) {
		t.Fatal("锁定期内正确密码也应被拒")
	}

	failCount, lockedUntil := readUserLockState(t, ctx, id)
	if failCount != maxUserLoginFailCount {
		t.Errorf("锁定期内不该清零失败计数, 期望 %d, 实际 %d", maxUserLoginFailCount, failCount)
	}
	if lockedUntil == nil || !lockedUntil.After(time.Now()) {
		t.Errorf("锁定期内不该清掉 locked_until, 实际 %v", lockedUntil)
	}
}

// TestUserLogin_ActiveLockDoesNotExtendLock 锁定期内的失败尝试不能把锁往后推
func TestUserLogin_ActiveLockDoesNotExtendLock(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	setUserLockState(t, ctx, id, maxUserLoginFailCount, time.Now().Add(time.Minute))
	_, before := readUserLockState(t, ctx, id)

	if doUserLogin(ctx, username, "definitely-wrong") {
		t.Fatal("锁定期内错误密码不应放行")
	}

	failCount, after := readUserLockState(t, ctx, id)
	if failCount != maxUserLoginFailCount {
		t.Errorf("锁定期内不该继续累加失败计数, 期望 %d, 实际 %d", maxUserLoginFailCount, failCount)
	}
	if after == nil || !after.Equal(*before) {
		t.Errorf("锁定期内的失败尝试不该延长锁定, before=%v after=%v", before, after)
	}
}

// TestUserLogin_FiveFailuresLockAccount 连续 5 次错密码后，第 6 次即使密码正确也进不去
func TestUserLogin_FiveFailuresLockAccount(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	for i := 1; i <= maxUserLoginFailCount; i++ {
		if doUserLogin(ctx, username, "definitely-wrong") {
			t.Fatalf("第 %d 次错误密码不应放行", i)
		}
		failCount, _ := readUserLockState(t, ctx, id)
		if failCount != i {
			t.Fatalf("第 %d 次失败后计数应为 %d, 实际 %d", i, i, failCount)
		}
	}

	_, lockedUntil := readUserLockState(t, ctx, id)
	if lockedUntil == nil || !lockedUntil.After(time.Now()) {
		t.Fatalf("第 %d 次失败后应上锁, locked_until=%v", maxUserLoginFailCount, lockedUntil)
	}

	if doUserLogin(ctx, username, userLoginTestPassword) {
		t.Fatal("上锁后正确密码应被拒")
	}
}

// TestUserLogin_PendingFailuresNotCleared 边界：locked_until 为 NULL 但计数 > 0 属于正常累积中，
// 清零会让失败次数永远攒不满，锁定机制形同虚设
func TestUserLogin_PendingFailuresNotCleared(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	setUserLockState(t, ctx, id, maxUserLoginFailCount-2, nil)

	if doUserLogin(ctx, username, "definitely-wrong") {
		t.Fatal("错误密码不应放行")
	}

	failCount, _ := readUserLockState(t, ctx, id)
	if failCount != maxUserLoginFailCount-1 {
		t.Fatalf("未锁定时的失败计数应继续累积, 期望 %d, 实际 %d", maxUserLoginFailCount-1, failCount)
	}
}

// TestUserLogin_SuccessClearsFailures 登录成功清空历史失败痕迹，
// 否则残留计数会把下一次偶发输错直接顶到上限
func TestUserLogin_SuccessClearsFailures(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	setUserLockState(t, ctx, id, maxUserLoginFailCount-1, nil)

	if !doUserLogin(ctx, username, userLoginTestPassword) {
		t.Fatal("未锁定时正确密码应能登入")
	}

	failCount, lockedUntil := readUserLockState(t, ctx, id)
	if failCount != 0 {
		t.Errorf("登录成功后失败计数应清零, 实际 %d", failCount)
	}
	if lockedUntil != nil {
		t.Errorf("登录成功后 locked_until 应为空, 实际 %v", lockedUntil)
	}
}

// TestUserLogin_LockedAndUnknownIndistinguishable 锁定状态不能成为账号枚举面：
// verifyUserCredentials 只有"放行/不放行"两种结果，
// 调用方 authenticateUser 对不放行的情况只有一条返回路径（code.InvalidCredentials），
// 因此账号被锁与账号不存在在响应上完全一致。
func TestUserLogin_LockedAndUnknownIndistinguishable(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	setUserLockState(t, ctx, id, maxUserLoginFailCount, time.Now().Add(userLoginLockDuration))

	locked := doUserLogin(ctx, username, userLoginTestPassword)
	unknown := doUserLogin(ctx, fmt.Sprintf("no_such_user_%d", time.Now().UnixNano()), "definitely-wrong")

	if locked != unknown {
		t.Fatalf("账号已锁定(%v)与账号不存在(%v)必须返回一致的结果", locked, unknown)
	}
}

// TestUserLogin_AuditReasons 失败原因必须逐条落到正确的枚举值上。
// 审计里全是同一个原因，跟没记一样：分不清"扫不存在的账号"和"对着真账号试密码"。
func TestUserLogin_AuditReasons(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestUser(t, ctx)

	if got := doUserLoginReason(ctx, fmt.Sprintf("no_such_user_%d", time.Now().UnixNano()), "definitely-wrong"); got != login_audit_service.ReasonAccountNotFound {
		t.Errorf("用户名不存在应记 %s, 实际 %q", login_audit_service.ReasonAccountNotFound, got)
	}
	if got := doUserLoginReason(ctx, username, "definitely-wrong"); got != login_audit_service.ReasonPasswordIncorrect {
		t.Errorf("密码错误应记 %s, 实际 %q", login_audit_service.ReasonPasswordIncorrect, got)
	}

	setUserLockState(t, ctx, id, maxUserLoginFailCount, time.Now().Add(userLoginLockDuration))
	if got := doUserLoginReason(ctx, username, userLoginTestPassword); got != login_audit_service.ReasonAccountLocked {
		t.Errorf("锁定中应记 %s, 实际 %q", login_audit_service.ReasonAccountLocked, got)
	}

	setUserLockState(t, ctx, id, 0, nil)
	if got := doUserLoginReason(ctx, username, userLoginTestPassword); got != "" {
		t.Errorf("登录成功不应产生失败原因, 实际 %q", got)
	}
}

// TestUserLogin_AuditNeverLeaksCredentials 失败原因只能是枚举常量。
// 一旦有人图省事把提交的密码拼进 fail_reason，凭据就会明文躺在
// 所有能看登录日志的人面前，还会跟着备份流出去。
func TestUserLogin_AuditNeverLeaksCredentials(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()
	_, username := newLoginTestUser(t, ctx)

	const secret = "SuperSecret-Passw0rd!"
	allowed := map[string]bool{
		login_audit_service.ReasonAccountNotFound:   true,
		login_audit_service.ReasonAccountDisabled:   true,
		login_audit_service.ReasonAccountLocked:     true,
		login_audit_service.ReasonPasswordIncorrect: true,
		login_audit_service.ReasonTotpInvalid:       true,
	}
	for _, name := range []string{username, fmt.Sprintf("no_such_user_%d", time.Now().UnixNano())} {
		got := doUserLoginReason(ctx, name, secret)
		if !allowed[got] {
			t.Errorf("失败原因 %q 不在枚举范围内", got)
		}
		if strings.Contains(got, secret) {
			t.Errorf("失败原因 %q 泄露了提交的密码", got)
		}
	}
}
