package middleware

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/internal/globals"
)

func setUserStatus(t *testing.T, ctx context.Context, id int64, status int16) {
	t.Helper()
	if _, err := globals.DB.Pool.Exec(ctx,
		"UPDATE users SET status = $1 WHERE id = $2", status, id); err != nil {
		t.Fatalf("set status: %v", err)
	}
}

// TestUserLogin_MessyStatusesStillPass 这是整个 status 校验里最重要的一条断言：
// 校验必须是黑名单，不能是"只认 status==1"的白名单。
//
// users.status 的存量数据是脏的 —— 建号路径长期漏设该列，一批真实付费客户停在 0；
// 2（未激活）在本系统里也没有任何激活流程可走，拦下来就是永远出不来的死账号。
// 白名单一上线就是一片客户登不进来，这条测试就是拦住那种改法的。
func TestUserLogin_MessyStatusesStillPass(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()

	for _, status := range []int16{
		repo.UserStatusUnspecified,
		repo.UserStatusActive,
		repo.UserStatusInactive,
	} {
		id, username := newLoginTestUser(t, ctx)
		setUserStatus(t, ctx, id, status)

		if !doUserLogin(ctx, username, userLoginTestPassword) {
			t.Errorf("status=%d 的账号密码正确时必须能登录", status)
		}
	}
}

// TestUserLogin_BlockedStatusesRejected 3（已禁用）/4（已锁定）是管理员显式置的终态，
// 密码再对也不能放行 —— 在此之前"禁用客户"是个彻底的空操作。
func TestUserLogin_BlockedStatusesRejected(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()

	for _, status := range []int16{repo.UserStatusBanned, repo.UserStatusLocked} {
		id, username := newLoginTestUser(t, ctx)
		setUserStatus(t, ctx, id, status)

		if doUserLogin(ctx, username, userLoginTestPassword) {
			t.Errorf("status=%d 的账号即使密码正确也必须被拒", status)
		}
	}
}

// TestUserLogin_BlockedStatusIndistinguishableFromWrongPassword 被 status 拦下的结果
// 必须和"密码错误"完全一样。
//
// verifyUserCredentials 只有"放行/不放行"两种结果，调用方 authenticateUser 对不放行
// 只有一条返回路径（code.InvalidCredentials），所以只要这里三种情况的放行结果一致，
// 响应就一定一致。给"账号被禁用"单独一个错误码，等于把登录接口变成账号枚举器：
// 攻击者能直接读出"这个用户名存在，而且被封了"。
func TestUserLogin_BlockedStatusIndistinguishableFromWrongPassword(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()

	bannedID, bannedName := newLoginTestUser(t, ctx)
	setUserStatus(t, ctx, bannedID, repo.UserStatusBanned)
	lockedID, lockedName := newLoginTestUser(t, ctx)
	setUserStatus(t, ctx, lockedID, repo.UserStatusLocked)
	_, normalName := newLoginTestUser(t, ctx)

	wrongPassword := doUserLogin(ctx, normalName, "definitely-wrong")
	unknownUser := doUserLogin(ctx, fmt.Sprintf("no_such_user_%d", time.Now().UnixNano()), "definitely-wrong")
	banned := doUserLogin(ctx, bannedName, userLoginTestPassword)
	locked := doUserLogin(ctx, lockedName, userLoginTestPassword)

	if banned != wrongPassword || locked != wrongPassword || unknownUser != wrongPassword {
		t.Fatalf("被 status 拦下必须与密码错误/账号不存在返回一致: banned=%v locked=%v wrong=%v unknown=%v",
			banned, locked, wrongPassword, unknownUser)
	}
}

// TestUserLogin_BlockedStatusAuditReasons 真实原因只走审计。
// 3 和 4 必须分开记：account_disabled 要管理员解封，account_status_locked 同样要人工处理，
// 但它绝不能跟失败计数触发的 account_locked 混为一谈 —— 那个 30 分钟自己解开。
func TestUserLogin_BlockedStatusAuditReasons(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()

	cases := []struct {
		status int16
		want   string
	}{
		{repo.UserStatusBanned, login_audit_service.ReasonAccountDisabled},
		{repo.UserStatusLocked, login_audit_service.ReasonAccountStatusLocked},
	}
	for _, tc := range cases {
		id, username := newLoginTestUser(t, ctx)
		setUserStatus(t, ctx, id, tc.status)

		if got := doUserLoginReason(ctx, username, userLoginTestPassword); got != tc.want {
			t.Errorf("status=%d 应记 %s, 实际 %q", tc.status, tc.want, got)
		}
	}
}

// TestUserLogin_BlockedStatusDoesNotTouchFailCount 校验放在密码校验之前的直接收益：
// 一个已经被禁用的账号不该再被错误密码顶到失败上限、叠一层 30 分钟的锁，
// 审计里也不该记成 password_incorrect —— 那会把"人家其实是被禁用了"这个事实盖掉。
func TestUserLogin_BlockedStatusDoesNotTouchFailCount(t *testing.T) {
	setupUserLoginEnv(t)
	ctx := context.Background()

	id, username := newLoginTestUser(t, ctx)
	setUserStatus(t, ctx, id, repo.UserStatusBanned)

	if got := doUserLoginReason(ctx, username, "definitely-wrong"); got != login_audit_service.ReasonAccountDisabled {
		t.Errorf("被禁用账号的错误密码也应记 %s, 实际 %q", login_audit_service.ReasonAccountDisabled, got)
	}

	failCount, lockedUntil := readUserLockState(t, ctx, id)
	if failCount != 0 {
		t.Errorf("被 status 拦下不应累加失败计数, 实际 %d", failCount)
	}
	if lockedUntil != nil {
		t.Errorf("被 status 拦下不应写 locked_until, 实际 %v", lockedUntil)
	}
}

// TestBlockedLoginStatus_BlacklistOnly 黑名单语义的纯函数断言：
// 只有 3/4 被拦，其余（含将来新增的枚举值）一律放行。
// 新枚举默认放行是有意的 —— 宁可漏拦一个，也不因为库里冒出个没见过的值就批量误伤客户。
func TestBlockedLoginStatus_BlacklistOnly(t *testing.T) {
	for _, status := range []int16{0, 1, 2, 5, 6, 99, -1} {
		if _, blocked := BlockedLoginStatus(status); blocked {
			t.Errorf("status=%d 不该被拦", status)
		}
	}
	for _, status := range []int16{repo.UserStatusBanned, repo.UserStatusLocked} {
		reason, blocked := BlockedLoginStatus(status)
		if !blocked {
			t.Errorf("status=%d 必须被拦", status)
		}
		if reason == "" {
			t.Errorf("status=%d 被拦时必须给出审计原因", status)
		}
	}
}
