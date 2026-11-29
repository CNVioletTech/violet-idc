package middleware

import (
	"context"
	"errors"
	"strconv"
	"sync"
	"sync/atomic"
	"time"

	"Printf/backend_template/internal/globals"

	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// 账号状态闸：令牌签出去以后，账号被禁用 / 删除了，令牌也要跟着失效。
//
// 禁用、删除时会调 MarkForceLogout 打主体级失效时间戳（与改密、强制下线同一套），
// 那是"立刻生效"的主路径。但它只在发生那一刻写一次缓存：缓存写失败（fail-open）、
// 或有人直接在库里改了 status，旧令牌就一直有效到自然过期。
// 冒烟 6.2-2 就是这样：管理员被禁用后，旧令牌调 /admin/info 仍然 200。
// 这里在鉴权路径上按账号当前状态再判一次兜底，判成不可用 → 当作登录失效（401）。
//
// 口径：
//   - 管理员：admins 里还在、status = 1、deleted = false。和登录同一把尺子。
//   - 客户：users 里还在（deleted_at IS NULL）、不是 BlockedLoginStatus（3 禁用 / 4 锁定）。
//     同样和登录、刷新同一把尺子。租户冻结 / 欠费不在这里拦：冻结的客户要能登录看账单、
//     充值自助解冻，写接口由 TenantActive 挡（见 tenant_guard.go）。
//
// 缓存：只缓存"可用"，subjectActiveTTL 内不重复查库。
//   - 禁用时 MarkForceLogout 清掉本进程的缓存；多实例时别的实例最多晚 subjectActiveTTL
//     才看到 status，但主体级时间戳已经让它们立刻拒绝了。
//   - "不可用"不缓存：重新启用后马上能登录，不会被一份旧缓存挡在门外。
//
// 查库失败放行（与吊销检查同一条 fail-open 口径），本进程 subjectActiveTTL 内不重试，免得日志刷屏。
const subjectActiveTTL = 10 * time.Second

var (
	subjectActiveCache  sync.Map // "admin:42" → time.Time（缓存到期时刻）
	subjectActiveStores atomic.Int64
)

func subjectActiveKey(subject string, id int64) string {
	return subject + ":" + strconv.FormatInt(id, 10)
}

// subjectActive 账号此刻是否可用。数据库没初始化（单测、工具进程）时放行。
func subjectActive(ctx context.Context, subject string, id int64) bool {
	if id <= 0 {
		return true // 声明里没有 id：不是本系统签的身份，交给其它闸
	}
	db := globals.DB
	if db == nil || db.Pool == nil {
		return true
	}
	key := subjectActiveKey(subject, id)
	now := time.Now()
	if v, ok := subjectActiveCache.Load(key); ok {
		if until, _ := v.(time.Time); now.Before(until) {
			return true
		}
		subjectActiveCache.Delete(key)
	}

	var (
		status int16
		query  string
	)
	switch subject {
	case SubjectAdmin:
		query = `SELECT status FROM admins WHERE id = $1 AND deleted = false`
	case SubjectUser:
		query = `SELECT status FROM users WHERE id = $1 AND deleted_at IS NULL`
	default:
		return true
	}
	err := db.Pool.QueryRow(ctx, query, id).Scan(&status)
	active := false
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		active = false // 删了
	case err != nil:
		hlog.CtxErrorf(ctx, "[AUTH] 查账号状态失败（已放行）: %s=%d err=%v", subject, id, err)
		active = true
	case subject == SubjectAdmin:
		active = status == 1
	default:
		_, blocked := BlockedLoginStatus(status)
		active = !blocked
	}
	if active {
		subjectActiveCache.Store(key, now.Add(subjectActiveTTL))
		if subjectActiveStores.Add(1)%1024 == 0 {
			sweepSubjectActive(now)
		}
	}
	return active
}

// sweepSubjectActive 顺手清掉过期的缓存项：不回来的账号不会再被 Load 到，不清就一直占着。
func sweepSubjectActive(now time.Time) {
	subjectActiveCache.Range(func(k, v any) bool {
		if until, _ := v.(time.Time); !now.Before(until) {
			subjectActiveCache.Delete(k)
		}
		return true
	})
}

// forgetSubjectActive 清掉本进程里"该账号可用"的缓存（禁用 / 删除 / 强制下线时）。
func forgetSubjectActive(subject string, id int64) {
	subjectActiveCache.Delete(subjectActiveKey(subject, id))
}
