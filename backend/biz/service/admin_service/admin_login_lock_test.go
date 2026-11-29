package admin_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/hertz/admin"
	"Printf/backend_template/internal/globals"
	pkgcode "Printf/backend_template/pkg/code"
	"Printf/backend_template/pkg/password"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/pquerna/otp/totp"
)

const loginTestPassword = "Lk#9wQ2!zVr7"

// setupLoginEnv 初始化 globals 与管理员 JWT 中间件。
// 不初始化中间件的话 GenerateAdminToken 直接返回错误，
// 登录成功也会被判成 TokenGenerateFailed，测不出"能不能登进去"。
func setupLoginEnv(t *testing.T) {
	t.Helper()
	if err := globals.Init(); err != nil {
		t.Skipf("skip: init globals failed: %v", err)
	}
	t.Cleanup(globals.Close)
	if err := middleware.InitAdminJWTMiddleware(); err != nil {
		t.Fatalf("init admin jwt middleware: %v", err)
	}
}

// newLoginTestAdmin 建一个用完即删的管理员，避免污染 admin 账号的锁定状态
func newLoginTestAdmin(t *testing.T, ctx context.Context) (int64, string) {
	t.Helper()

	hash, err := password.HashPassword(loginTestPassword)
	if err != nil {
		t.Fatalf("hash password: %v", err)
	}

	username := fmt.Sprintf("lock_test_%d", time.Now().UnixNano())
	var id int64
	if err := globals.DB.Pool.QueryRow(ctx,
		`INSERT INTO admins (username, password, status, tenant_id) VALUES ($1, $2, 1, 0) RETURNING id`,
		username, hash).Scan(&id); err != nil {
		t.Fatalf("seed admin: %v", err)
	}

	t.Cleanup(func() {
		cleanupCtx := context.Background()
		_, _ = globals.DB.Pool.Exec(cleanupCtx, "DELETE FROM login_records WHERE admin_id = $1", id)
		_, _ = globals.DB.Pool.Exec(cleanupCtx, "DELETE FROM admins WHERE id = $1", id)
	})

	return id, username
}

func setLockState(t *testing.T, ctx context.Context, id int64, failCount int, lockedUntil any) {
	t.Helper()
	if _, err := globals.DB.Pool.Exec(ctx,
		"UPDATE admins SET login_fail_count = $1, locked_until = $2 WHERE id = $3",
		failCount, lockedUntil, id); err != nil {
		t.Fatalf("set lock state: %v", err)
	}
}

func readLockState(t *testing.T, ctx context.Context, id int64) (int, *time.Time) {
	t.Helper()
	var failCount int
	var lockedUntil *time.Time
	if err := globals.DB.Pool.QueryRow(ctx,
		"SELECT login_fail_count, locked_until FROM admins WHERE id = $1", id).
		Scan(&failCount, &lockedUntil); err != nil {
		t.Fatalf("read lock state: %v", err)
	}
	return failCount, lockedUntil
}

func doLogin(ctx context.Context, username, pwd string, totpCode *string) int {
	c := app.NewContext(1)
	_, bizCode := Get().AdminLogin(ctx, c, &admin.AdminLoginReq{
		Username: username,
		Password: pwd,
		TotpCode: totpCode,
	})
	return bizCode
}

// TestAdminLogin_ExpiredLockDoesNotRelock 覆盖本次修复的核心场景：
// 锁定期已过但失败计数仍停在上限时，攻击者再送一个错误密码不能把账号重新锁上。
func TestAdminLogin_ExpiredLockDoesNotRelock(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestAdmin(t, ctx)

	setLockState(t, ctx, id, maxLoginFailCount, time.Now().Add(-time.Minute))

	if got := doLogin(ctx, username, "definitely-wrong", nil); got != pkgcode.InvalidCredentials {
		t.Fatalf("锁过期后的错误密码应返回 %d, 实际 %d", pkgcode.InvalidCredentials, got)
	}

	failCount, lockedUntil := readLockState(t, ctx, id)
	if failCount != 1 {
		t.Errorf("失败计数应从 0 重新累积, 期望 1, 实际 %d", failCount)
	}
	if lockedUntil != nil && lockedUntil.After(time.Now()) {
		t.Errorf("锁不该被这一次失败重新推后, locked_until=%v", lockedUntil)
	}

	if got := doLogin(ctx, username, loginTestPassword, nil); got != pkgcode.LoginSuccess {
		t.Fatalf("正确密码应能登入, 期望 %d, 实际 %d", pkgcode.LoginSuccess, got)
	}
}

// TestAdminLogin_ActiveLockRejectsCorrectPassword 保证修复没有把锁定机制一起改没
func TestAdminLogin_ActiveLockRejectsCorrectPassword(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestAdmin(t, ctx)

	setLockState(t, ctx, id, maxLoginFailCount, time.Now().Add(loginLockDuration))

	// 期望 InvalidCredentials 而不是 AdminAccountLocked：锁定状态不出现在响应里，
	// 否则连送 5 个错密码看第 6 次的返回就能确认这个管理员存在（见 admin_login_enumeration_test.go）
	if got := doLogin(ctx, username, loginTestPassword, nil); got != pkgcode.InvalidCredentials {
		t.Fatalf("锁定期内正确密码也应被拒, 期望 %d, 实际 %d", pkgcode.InvalidCredentials, got)
	}

	failCount, lockedUntil := readLockState(t, ctx, id)
	if failCount != maxLoginFailCount {
		t.Errorf("锁定期内不该清零失败计数, 期望 %d, 实际 %d", maxLoginFailCount, failCount)
	}
	if lockedUntil == nil || !lockedUntil.After(time.Now()) {
		t.Errorf("锁定期内不该清掉 locked_until, 实际 %v", lockedUntil)
	}
}

// TestAdminLogin_FiveFailuresLockAccount 连续 5 次错密码后，第 6 次即使密码正确也进不去
func TestAdminLogin_FiveFailuresLockAccount(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestAdmin(t, ctx)

	for i := 1; i <= maxLoginFailCount; i++ {
		if got := doLogin(ctx, username, "definitely-wrong", nil); got != pkgcode.InvalidCredentials {
			t.Fatalf("第 %d 次错误密码期望 %d, 实际 %d", i, pkgcode.InvalidCredentials, got)
		}
		failCount, _ := readLockState(t, ctx, id)
		if failCount != i {
			t.Fatalf("第 %d 次失败后计数应为 %d, 实际 %d", i, i, failCount)
		}
	}

	_, lockedUntil := readLockState(t, ctx, id)
	if lockedUntil == nil || !lockedUntil.After(time.Now()) {
		t.Fatalf("第 %d 次失败后应上锁, locked_until=%v", maxLoginFailCount, lockedUntil)
	}

	if got := doLogin(ctx, username, loginTestPassword, nil); got != pkgcode.InvalidCredentials {
		t.Fatalf("上锁后正确密码应被拒, 期望 %d, 实际 %d", pkgcode.InvalidCredentials, got)
	}
}

// TestAdminLogin_UnknownUsernameIndistinguishable 账号不存在必须和密码错误同码，
// 否则登录接口就是一个免费的管理员账号枚举器
func TestAdminLogin_UnknownUsernameIndistinguishable(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()
	_, username := newLoginTestAdmin(t, ctx)

	wrongPassword := doLogin(ctx, username, "definitely-wrong", nil)
	unknownUser := doLogin(ctx, fmt.Sprintf("no_such_admin_%d", time.Now().UnixNano()), "definitely-wrong", nil)

	if wrongPassword != unknownUser {
		t.Fatalf("账号不存在(%d)与密码错误(%d)返回了不同错误码", unknownUser, wrongPassword)
	}
	if unknownUser == pkgcode.AdminNotFound {
		t.Fatalf("登录接口不应再返回 %d(管理员不存在)", pkgcode.AdminNotFound)
	}
}

// TestAdminLogin_TotpFailureCountsTowardLock 密码正确后的动态码只有 10^6 空间，
// 必须同样计入失败计数，否则等于对拿到密码的人不设防
func TestAdminLogin_TotpFailureCountsTowardLock(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()
	id, username := newLoginTestAdmin(t, ctx)

	key, err := totp.Generate(totp.GenerateOpts{Issuer: "Dijiang", AccountName: username})
	if err != nil {
		t.Fatalf("generate totp secret: %v", err)
	}
	if _, err := globals.DB.Pool.Exec(ctx,
		"UPDATE admins SET totp_secret = $1, totp_enabled = true WHERE id = $2", key.Secret(), id); err != nil {
		t.Fatalf("enable totp: %v", err)
	}

	// 避开当前时间窗口（含 ±1 skew）真正有效的那几个码
	badCode := ""
	for _, candidate := range []string{"000000", "111111", "222222", "333333"} {
		if !totp.Validate(candidate, key.Secret()) {
			badCode = candidate
			break
		}
	}
	if badCode == "" {
		t.Fatal("找不到一个无效的动态码候选")
	}

	if got := doLogin(ctx, username, loginTestPassword, &badCode); got != pkgcode.AdminTotpInvalid {
		t.Fatalf("错误动态码期望 %d, 实际 %d", pkgcode.AdminTotpInvalid, got)
	}

	failCount, _ := readLockState(t, ctx, id)
	if failCount != 1 {
		t.Fatalf("动态码失败应计入失败计数, 期望 1, 实际 %d", failCount)
	}
}
