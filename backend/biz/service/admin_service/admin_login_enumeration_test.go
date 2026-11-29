package admin_service

import (
	"context"
	"fmt"
	"testing"
	"time"

	"Printf/backend_template/biz/service/login_audit_service"
	"Printf/backend_template/internal/globals"
	pkgcode "Printf/backend_template/pkg/code"
)

func setAdminStatus(t *testing.T, ctx context.Context, id int64, status int16) {
	t.Helper()
	if _, err := globals.DB.Pool.Exec(ctx,
		"UPDATE admins SET status = $1 WHERE id = $2", status, id); err != nil {
		t.Fatalf("set admin status: %v", err)
	}
}

// lastFailReason 取该用户名最近一条失败审计的原因。
// 管理端的失败原因不像客户端那样有返回值可读，只能回表查 login_records ——
// 这恰恰是本次改动的要点：原因只存在于审计里，响应里一个字都不能漏。
func lastFailReason(t *testing.T, ctx context.Context, username string) string {
	t.Helper()
	var reason *string
	err := globals.DB.Pool.QueryRow(ctx,
		`SELECT fail_reason FROM login_records
		 WHERE username = $1 AND subject_type = $2
		 ORDER BY id DESC LIMIT 1`,
		username, login_audit_service.SubjectAdmin).Scan(&reason)
	if err != nil {
		t.Fatalf("read login_records: %v", err)
	}
	if reason == nil {
		return ""
	}
	return *reason
}

// TestAdminLogin_BlockedStatesIndistinguishable 四种失败必须返回同一个码：
// 账号不存在 / 密码错误 / 账号被禁用 / 账号被锁定。
//
// 只要其中任何一种有独立的码，登录接口就是一个免费的管理员账号枚举器：
// 禁用是直接读出"这个用户名存在且被封了"；锁定更好用 —— 对任意用户名连送 5 个错密码，
// 第 6 次收到"已锁定"就说明账号存在，不存在的账号永远只会回密码错误。
func TestAdminLogin_BlockedStatesIndistinguishable(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()

	disabledID, disabledName := newLoginTestAdmin(t, ctx)
	setAdminStatus(t, ctx, disabledID, 0)
	lockedID, lockedName := newLoginTestAdmin(t, ctx)
	setLockState(t, ctx, lockedID, maxLoginFailCount, time.Now().Add(loginLockDuration))
	_, normalName := newLoginTestAdmin(t, ctx)

	unknownName := fmt.Sprintf("no_such_admin_%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = globals.DB.Pool.Exec(context.Background(),
			"DELETE FROM login_records WHERE username = $1", unknownName)
	})

	wrongPassword := doLogin(ctx, normalName, "definitely-wrong", nil)
	unknownUser := doLogin(ctx, unknownName, "definitely-wrong", nil)
	// 禁用/锁定这两个用的是正确密码：真正被拦的原因是状态，
	// 但对外的结果必须和"密码错了"一模一样
	disabled := doLogin(ctx, disabledName, loginTestPassword, nil)
	locked := doLogin(ctx, lockedName, loginTestPassword, nil)

	if wrongPassword != pkgcode.InvalidCredentials {
		t.Fatalf("密码错误应返回 %d, 实际 %d", pkgcode.InvalidCredentials, wrongPassword)
	}
	if unknownUser != wrongPassword || disabled != wrongPassword || locked != wrongPassword {
		t.Fatalf("四种失败必须同码: wrong=%d unknown=%d disabled=%d locked=%d",
			wrongPassword, unknownUser, disabled, locked)
	}
	if disabled == pkgcode.AdminAccountDisabled || locked == pkgcode.AdminAccountLocked {
		t.Fatalf("登录接口不应再返回 %d/%d", pkgcode.AdminAccountDisabled, pkgcode.AdminAccountLocked)
	}
}

// TestAdminLogin_BlockedStatesAuditRealReason 响应统一了，审计不能跟着一起糊掉：
// 满屏 account_not_found 是扫号信号，account_disabled 是"有人在试被封的账号"，
// 分不出来就等于把入侵排查的线索一起删了。
func TestAdminLogin_BlockedStatesAuditRealReason(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()

	id, username := newLoginTestAdmin(t, ctx)

	if got := doLogin(ctx, username, "definitely-wrong", nil); got != pkgcode.InvalidCredentials {
		t.Fatalf("密码错误期望 %d, 实际 %d", pkgcode.InvalidCredentials, got)
	}
	if got := lastFailReason(t, ctx, username); got != login_audit_service.ReasonPasswordIncorrect {
		t.Errorf("密码错误应记 %s, 实际 %q", login_audit_service.ReasonPasswordIncorrect, got)
	}

	setLockState(t, ctx, id, 0, nil)
	setAdminStatus(t, ctx, id, 0)
	doLogin(ctx, username, loginTestPassword, nil)
	if got := lastFailReason(t, ctx, username); got != login_audit_service.ReasonAccountDisabled {
		t.Errorf("账号禁用应记 %s, 实际 %q", login_audit_service.ReasonAccountDisabled, got)
	}

	setAdminStatus(t, ctx, id, 1)
	setLockState(t, ctx, id, maxLoginFailCount, time.Now().Add(loginLockDuration))
	doLogin(ctx, username, loginTestPassword, nil)
	if got := lastFailReason(t, ctx, username); got != login_audit_service.ReasonAccountLocked {
		t.Errorf("账号锁定应记 %s, 实际 %q", login_audit_service.ReasonAccountLocked, got)
	}
}

// TestAdminLogin_BlockedStatesDoNotSkipBcrypt 码统一了还有第二条信道：耗时。
// 禁用/锁定分支若直接 return，会比"密码错误"快上一个 bcrypt 的量级（毫秒 vs 几十毫秒），
// 拿秒表就能把"哪些管理员存在且被封/被锁"扫出来。
//
// 阈值取"密码错误耗时的一半"而不是精确相等：CI 机器抖动大，
// 这里要抓的是"少跑了一整个 bcrypt"这种数量级差异，不是纳秒级对齐。
func TestAdminLogin_BlockedStatesDoNotSkipBcrypt(t *testing.T) {
	setupLoginEnv(t)
	ctx := context.Background()

	disabledID, disabledName := newLoginTestAdmin(t, ctx)
	setAdminStatus(t, ctx, disabledID, 0)
	lockedID, lockedName := newLoginTestAdmin(t, ctx)
	setLockState(t, ctx, lockedID, maxLoginFailCount, time.Now().Add(loginLockDuration))
	_, normalName := newLoginTestAdmin(t, ctx)

	elapsed := func(username, pwd string) time.Duration {
		start := time.Now()
		doLogin(ctx, username, pwd, nil)
		return time.Since(start)
	}

	baseline := elapsed(normalName, "definitely-wrong")
	floor := baseline / 2

	if got := elapsed(disabledName, loginTestPassword); got < floor {
		t.Errorf("禁用分支耗时 %v 明显短于密码错误 %v，说明没有空跑 bcrypt", got, baseline)
	}
	if got := elapsed(lockedName, loginTestPassword); got < floor {
		t.Errorf("锁定分支耗时 %v 明显短于密码错误 %v，说明没有空跑 bcrypt", got, baseline)
	}
}
