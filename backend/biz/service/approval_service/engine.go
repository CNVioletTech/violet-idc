package approval_service

import (
	"context"
	"strconv"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/bytedance/sonic"
	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
	"github.com/jackc/pgx/v5"
)

// ==================== 单据 ====================

// doc 单据在原表里的样子（统一列）。
type doc struct {
	No       string
	TenantId int64
	Status   string // 统一状态
}

// loadDoc 读单据；不存在（或不属于这一类，比如支付宝的待支付单不算线下入款）回 nil。
// 走各类的 listSQL 再按主键筛：简单子查询，PostgreSQL 会把条件下推到原表主键上。
func loadDoc(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, k *Kind, id int64) (*doc, error) {
	d := &doc{}
	err := q.QueryRow(ctx, `SELECT u.biz_no, u.tenant_id, u.status FROM (`+k.scope()+`) u WHERE u.biz_id = $1`, id).
		Scan(&d.No, &d.TenantId, &d.Status)
	if err == pgx.ErrNoRows {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return d, nil
}

// ==================== 审批人 ====================

// actor 这次操作的管理员。角色用令牌里那份——与接口鉴权（authorizeAdmin）看到的是同一个角色。
type actor struct {
	AdminID  int64
	Name     string
	RoleID   int64
	RoleName string
	Super    bool
	// auths 预先查好的接口权限点（hasAuth）。审批事务里只读这里、不再查库：
	// 事务开着的时候再去连接池要第二条连接，并发高时会整池卡死（复查问题 2）。
	auths map[string]bool
}

// hasAuth 角色有没有某个接口权限点（第一次查库、之后读缓存）。在开事务之前调用。
func (a *actor) hasAuth(ctx context.Context, authority string) bool {
	if authority == "" {
		return false
	}
	if v, ok := a.auths[authority]; ok {
		return v
	}
	if a.auths == nil {
		a.auths = map[string]bool{}
	}
	v := middleware.RoleHasAuthority(ctx, a.RoleID, authority)
	a.auths[authority] = v
	return v
}

func loadActor(ctx context.Context, c *app.RequestContext) *actor {
	id := middleware.CurrentAdminIdentity(c)
	if id == nil || id.AdminID <= 0 {
		return nil
	}
	a := &actor{AdminID: id.AdminID, Name: id.Username, RoleID: id.RoleID}
	_ = globals.DB.Pool.QueryRow(ctx, `SELECT COALESCE(name, '') FROM roles WHERE id = $1`, id.RoleID).Scan(&a.RoleName)
	if a.Name == "" {
		_ = globals.DB.Pool.QueryRow(ctx, `SELECT username FROM admins WHERE id = $1`, id.AdminID).Scan(&a.Name)
	}
	a.Super = middleware.IsSuperAdminRoleID(ctx, id.RoleID)
	return a
}

// ==================== 进度 ====================

// progress 一张单据的审批进度：步骤快照 + 走到第几步。
type progress struct {
	Flow
	Current   int
	Status    string
	StartedAt time.Time
	// Executing 最后一步 / 驳回正在执行原来那段逻辑（认领中），认领超过 claimTTL 视为进程中途退出、作废
	Executing bool
}

// 认领：最后一步通过 / 驳回要调原来那段逻辑，原逻辑自己开事务、要自己的连接。为了不「占着一条连接
// 等另一条」，认领在一个短事务里写进进度行（executing_since）就提交，原逻辑在事务外执行，
// 执行完再开一个短事务写记录、清认领；失败则清认领（第一次审批新建的进度行整行删掉）——
// 效果与「整体回滚」相同。同一张单据在认领期间的其他通过 / 驳回（审批中心和原接口都算）等它结束。
const (
	claimTTL      = 10 * time.Minute       // 认领多久没结束算作中途退出（原逻辑里最长的网关 / 上游调用远小于它；过期后别人能重新认领，见 finish）
	claimWait     = 15 * time.Second       // 别人在执行时最多等多久，等不到回 73014
	claimInterval = 200 * time.Millisecond // 等的时候多久看一次（不占连接）
)

// lockProgress 在事务里锁住一张单据的进度；还没有就按 cur（开事务前读好的当前配置）新建（拍快照）。
// 事务回滚时新建的那一行一起消失：只有真正审过一步的单据才会留下进度。只用 tx，不碰连接池。
func lockProgress(ctx context.Context, tx pgx.Tx, k *Kind, id int64, cur flowRow) (p *progress, created bool, err error) {
	tag, err := tx.Exec(ctx, `
		INSERT INTO approval_progress (biz_type, biz_id, steps, allow_same_approver, current_step, status, started_at, created_at, updated_at)
		VALUES ($1, $2, $3::jsonb, $4, 1, 'pending', NOW(), NOW(), NOW())
		ON CONFLICT (biz_type, biz_id) DO NOTHING`,
		k.Type, id, cur.stepsJSON(), cur.AllowSameApprover)
	if err != nil {
		return nil, false, err
	}
	created = tag.RowsAffected() == 1
	p = &progress{}
	var raw string
	var execSince *time.Time
	if err := tx.QueryRow(ctx, `
		SELECT steps::text, allow_same_approver, current_step, status, started_at, executing_since
		  FROM approval_progress WHERE biz_type = $1 AND biz_id = $2 FOR UPDATE`, k.Type, id).
		Scan(&raw, &p.AllowSameApprover, &p.Current, &p.Status, &p.StartedAt, &execSince); err != nil {
		return nil, false, err
	}
	p.Executing = execSince != nil && time.Since(*execSince) < claimTTL
	if steps := parseSteps(raw); steps != nil {
		p.Steps = steps
	} else {
		p.Flow = cur.Flow
	}
	if p.Status != entity.ApprovalProgressPending {
		// 单据还在待审、进度却已结束（库被手工改过之类）：按当前配置重开一轮
		if err := tx.QueryRow(ctx, `
			UPDATE approval_progress
			   SET steps = $3::jsonb, allow_same_approver = $4, current_step = 1, status = 'pending',
			       started_at = NOW(), executing_since = NULL, executing_by = 0, updated_at = NOW()
			 WHERE biz_type = $1 AND biz_id = $2
			RETURNING started_at`, k.Type, id, cur.stepsJSON(), cur.AllowSameApprover).Scan(&p.StartedAt); err != nil {
			return nil, false, err
		}
		p.Flow, p.Current, p.Status, p.Executing = cur.Flow, 1, entity.ApprovalProgressPending, false
	}
	if !multiStepOn() {
		// 社区版固定 1 步、不限角色：库里留着的多步快照不生效
		p.Flow, p.Current = factoryFlow(), 1
	}
	if p.Current < 1 {
		p.Current = 1
	}
	if p.Current > p.total() {
		p.Current = p.total()
	}
	return p, created, nil
}

// ==================== 能不能审 ====================

// roleAllowed 这个人能不能对这一步做这个动作（只看角色，不看「能否连审」）。
//
//   - 这一步配了角色：只认这些角色；超级管理员不受限。
//   - 没配角色：谁能审跟改造前一样——持有该类原「通过 / 驳回」接口权限点的角色。
//     从原接口进来时接口鉴权已经按原权限点放行过（legacy=true），不再判断。
func roleAllowed(ctx context.Context, a *actor, k *Kind, s Step, action string, legacy bool) bool {
	if len(s.RoleIDs) > 0 {
		if a.Super {
			return true
		}
		for _, id := range s.RoleIDs {
			if id == a.RoleID {
				return true
			}
		}
		return false
	}
	if legacy {
		return true
	}
	auth := k.ApproveAuthority
	if action == entity.ApprovalActionReject {
		auth = k.RejectAuthority
	}
	return a.hasAuth(ctx, auth)
}

// approvedEarlier 这个人在这一轮里审过这张单据前面的步骤没有（「能否连审」用）。
func approvedEarlier(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}, bizType string, id, adminID int64, since time.Time) (bool, error) {
	var n int
	err := q.QueryRow(ctx, `
		SELECT COUNT(*) FROM approval_records
		 WHERE biz_type = $1 AND biz_id = $2 AND admin_id = $3 AND action = 'approve' AND created_at >= $4`,
		bizType, id, adminID, since).Scan(&n)
	return n > 0, err
}

// centerGate 审批中心「通过 / 驳回」接口的按类把关。
//
// 接口鉴权放行有两种：角色勾了审批中心的「通过 / 驳回」权限点；或者没勾、但有任一类原来的通过 / 驳回
// 权限点（替代权限点，见 internal/app/finance_module.go）。后一种只能审它原本就能审的那一类——
// 这一类的原权限点必须在手里，就算步骤里配了它的角色也一样，免得「有提现放款权限」顺带审了退款。
// 超级管理员不受限。
func centerGate(ctx context.Context, a *actor, k *Kind, action string) bool {
	if a.Super {
		return true
	}
	center, old := centerApproveAuthority, k.ApproveAuthority
	if action == entity.ApprovalActionReject {
		center, old = centerRejectAuthority, k.RejectAuthority
	}
	if a.hasAuth(ctx, center) {
		return true
	}
	return a.hasAuth(ctx, old)
}

// checkActor 角色 + 「同一张单据的不同步骤必须由不同的人审」（配置为不能连审时）。
func checkActor(ctx context.Context, tx pgx.Tx, a *actor, k *Kind, p *progress, id int64, action string, legacy bool) *Fail {
	if !roleAllowed(ctx, a, k, p.step(p.Current), action, legacy) {
		return fail(code.ApprovalRoleDenied)
	}
	if !p.AllowSameApprover && p.Current > 1 {
		dup, err := approvedEarlier(ctx, tx, k.Type, id, a.AdminID, p.StartedAt)
		if err != nil {
			return fail(code.ApprovalSaveFailed)
		}
		if dup {
			return fail(code.ApprovalSameApprover)
		}
	}
	return nil
}

// ==================== 记录 ====================

func insertRecord(ctx context.Context, tx pgx.Tx, k *Kind, id int64, d *doc, p *progress, action string, final bool, a *actor, comment, source string) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO approval_records (biz_type, biz_id, biz_no, tenant_id, step, total_steps, step_name, action, final,
		                              admin_id, admin_name, role_id, role_name, comment, source, created_at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, NOW())`,
		k.Type, id, clip(d.No, 64), d.TenantId, p.Current, p.total(), clip(p.step(p.Current).Name, 64), action, final,
		a.AdminID, clip(a.Name, 128), a.RoleID, clip(a.RoleName, 128), clip(comment, 1000), source)
	return err
}

// finishProgress 原动作已执行：进度收尾（快照一并写回，社区版把库里的多步快照覆盖成实际走的 1 步）。
func finishProgress(ctx context.Context, tx pgx.Tx, k *Kind, id int64, p *progress, status string) error {
	_, err := tx.Exec(ctx, `
		UPDATE approval_progress
		   SET status = $3, steps = $4::jsonb, allow_same_approver = $5, current_step = $6,
		       executing_since = NULL, executing_by = 0, updated_at = NOW()
		 WHERE biz_type = $1 AND biz_id = $2`,
		k.Type, id, status, p.stepsJSON(), p.AllowSameApprover, p.Current)
	return err
}

// ==================== 审批中心：通过 / 驳回 ====================

// ActionResult 通过 / 驳回的结果。
type ActionResult struct {
	Type         string `json:"type"`
	Id           int64  `json:"id"`
	Action       string `json:"action"`
	Step         int    `json:"step"`        // 这次审的是第几步
	TotalSteps   int    `json:"total_steps"` // 共几步
	Finished     bool   `json:"finished"`    // true = 原动作已执行（最后一步通过 / 驳回）；false = 流转到下一步
	NextStep     int    `json:"next_step,omitempty"`
	NextStepName string `json:"next_step_name,omitempty"`
	Status       string `json:"status"` // 单据的统一状态
	// Notices 原动作执行完了、还要审批人自己处理的事（现在只有退款有，例如渠道不会自动打款）
	Notices []payment_service.RefundNotice `json:"notices,omitempty"`
}

// Approve 审批中心「通过」：中间步骤只流转到下一步；最后一步执行原来那段逻辑。
func Approve(ctx context.Context, c *app.RequestContext, bizType string, id int64, in ActionInput) (*ActionResult, *Fail) {
	return act(ctx, c, bizType, id, in, entity.ApprovalActionApprove)
}

// Reject 审批中心「驳回」：任何一步驳回即结束，执行原来的驳回逻辑。必须填原因。
func Reject(ctx context.Context, c *app.RequestContext, bizType string, id int64, in ActionInput) (*ActionResult, *Fail) {
	return act(ctx, c, bizType, id, in, entity.ApprovalActionReject)
}

func act(ctx context.Context, c *app.RequestContext, bizType string, id int64, in ActionInput, action string) (*ActionResult, *Fail) {
	k := kindFor(bizType)
	if k == nil {
		return nil, fail(code.ApprovalTypeUnknown)
	}
	if id <= 0 {
		return nil, fail(code.ApprovalNotFound)
	}
	in.Comment = clip(in.Comment, 500)
	if action == entity.ApprovalActionReject {
		if !k.RejectSupported() {
			return nil, fail(code.ApprovalRejectUnsupported)
		}
		if in.Comment == "" {
			return nil, fail(code.ApprovalReasonRequired)
		}
	}
	// 开事务之前把要查库的都查好（人、权限点、单据、当前配置），事务里只用那一条连接
	a := loadActor(ctx, c)
	if a == nil || !centerGate(ctx, a, k, action) {
		return nil, fail(code.ApprovalRoleDenied)
	}
	a.hasAuth(ctx, k.ApproveAuthority)
	a.hasAuth(ctx, k.RejectAuthority)
	d, err := loadDoc(ctx, globals.DB.Pool, k, id)
	if err != nil {
		hlog.CtxErrorf(ctx, "approval: load %s %d: %v", k.Type, id, err)
		return nil, fail(code.ApprovalSaveFailed)
	}
	if d == nil {
		return nil, fail(code.ApprovalNotFound)
	}
	if d.Status != StatusPending {
		return nil, fail(code.ApprovalNotPending)
	}
	if action == entity.ApprovalActionReject {
		// 这一类能驳回，具体这张单据还要看（线下入款只有对公转账 / USDT 能驳回）
		ok, err := k.rejectableIDs(ctx, []int64{id})
		if err != nil {
			hlog.CtxErrorf(ctx, "approval: rejectable %s %d: %v", k.Type, id, err)
			return nil, fail(code.ApprovalSaveFailed)
		}
		if !ok[id] {
			return nil, &Fail{Code: code.ApprovalRejectUnsupported, Detail: k.rejectNote}
		}
	}
	cur, err := loadFlow(ctx, k.Type)
	if err != nil {
		return nil, fail(code.ApprovalSaveFailed)
	}

	cl, res, pass, f := begin(ctx, a, k, id, action, false, in.Comment, cur, stepExpect{Step: in.Step, Total: in.TotalSteps})
	if f != nil {
		return nil, f
	}
	if pass {
		return nil, fail(code.ApprovalNotPending)
	}
	if res != nil { // 中间步骤：只流转，钱和单据都不动，已经写完
		return res, nil
	}

	// 最后一步通过 / 驳回：原来那段逻辑（自己开事务、自己再校验一遍状态），此时没有占着任何连接。
	// 原逻辑 panic 时也要收尾（settleOnPanic），不然认领留着，这张单据 claimTTL 内谁都审不了
	func() {
		defer settleOnPanic(ctx, k, id, cl, a, action, in.Comment, entity.ApprovalSourceCenter)
		if action == entity.ApprovalActionApprove {
			f = k.execApprove(ctx, c, id, in)
		} else {
			f = k.execReject(ctx, c, id, in)
		}
	}()
	finish(ctx, k, id, cl, a, action, in.Comment, entity.ApprovalSourceCenter, f == nil)
	if f != nil {
		return nil, f
	}
	res = &ActionResult{Type: k.Type, Id: id, Action: action, Step: cl.p.Current, TotalSteps: cl.p.total(),
		Finished: true, Status: StatusApproved}
	if action == entity.ApprovalActionReject {
		res.Status = StatusRejected
	} else if k.notices != nil {
		res.Notices = k.notices(ctx, utils.RequestLang(ctx, c), id)
	}
	return res, nil
}

// stepExpect 调用方以为单据现在在第几步、共几步（审批中心通过 / 驳回的可选参数 step、total_steps）。
// 0 = 没传，不核对；原接口不传。
type stepExpect struct{ Step, Total int }

// check 和单据现在的真实步骤核对，对不上回 73015，data 带上真实步骤（前端据此刷新对话框）。
func (e stepExpect) check(p *progress, d *doc) *Fail {
	if (e.Step <= 0 || e.Step == p.Current) && (e.Total <= 0 || e.Total == p.total()) {
		return nil
	}
	return &Fail{Code: code.ApprovalStepChanged, Data: map[string]any{
		"current_step":      p.Current,
		"total_steps":       p.total(),
		"current_step_name": p.step(p.Current).Name,
		"final_step":        p.Current >= p.total(),
		"status":            d.Status,
	}}
}

// claimed 第一段认领到的最后一步。
type claimed struct {
	p       *progress
	d       *doc
	created bool // 进度行是这一次新建的（执行失败时整行删掉，等于从没审过）
	// since / by 这一次认领写进进度行的 executing_since / executing_by：撤销认领时用它们认出「还是不是我的认领」
	since time.Time
	by    int64
}

// begin 审批动作的第一段：一条连接、一个短事务——锁进度、核对单据和人。
//
//   - 中间步骤的通过（只有审批中心会走到）：写记录、流转到下一步、提交，返回 res。
//   - 最后一步 / 驳回：在进度行上认领后提交，返回 claimed；原逻辑由调用方在事务外执行，再调 finish。
//   - pass=true：单据已不在待审（等的时候被别人处理了），或审批中心的表还没迁移（只对原接口），由调用方决定怎么回。
//
// 同一张单据有人正在执行最后一步时，不占连接地等 claimWait，等不到回 73014。
func begin(ctx context.Context, a *actor, k *Kind, id int64, action string, legacy bool, comment string, cur flowRow, exp stepExpect) (cl *claimed, res *ActionResult, pass bool, f *Fail) {
	deadline := time.Now().Add(claimWait)
	for {
		var busy bool
		cl, res, pass, busy, f = beginOnce(ctx, a, k, id, action, legacy, comment, cur, exp)
		if !busy {
			return cl, res, pass, f
		}
		if time.Now().After(deadline) {
			return nil, nil, false, fail(code.ApprovalBusy)
		}
		select {
		case <-ctx.Done():
			return nil, nil, false, fail(code.ApprovalBusy)
		case <-time.After(claimInterval):
		}
	}
}

func beginOnce(ctx context.Context, a *actor, k *Kind, id int64, action string, legacy bool, comment string, cur flowRow, exp stepExpect) (cl *claimed, res *ActionResult, pass, busy bool, f *Fail) {
	tx, err := globals.DB.Pool.Begin(ctx)
	if err != nil {
		return nil, nil, false, false, fail(code.ApprovalSaveFailed)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // 提交后回滚是 no-op

	p, created, err := lockProgress(ctx, tx, k, id, cur)
	if err != nil {
		if legacy && isUndefinedTable(err) {
			// 审批中心的表还没建（升级后没跑迁移）：只可能是出厂配置，原接口照改造前放行
			return nil, nil, true, false, nil
		}
		hlog.CtxErrorf(ctx, "approval: lock progress %s %d: %v", k.Type, id, err)
		return nil, nil, false, false, fail(code.ApprovalSaveFailed)
	}
	if p.Executing {
		return nil, nil, false, true, nil
	}
	// 拿到锁以后再看一眼：等锁的时候可能已经被别人处理掉了（用同一条连接）
	d, err := loadDoc(ctx, tx, k, id)
	if err != nil {
		hlog.CtxErrorf(ctx, "approval: reload %s %d: %v", k.Type, id, err)
		return nil, nil, false, false, fail(code.ApprovalSaveFailed)
	}
	if d == nil || d.Status != StatusPending {
		return nil, nil, true, false, nil
	}
	// 调用方带了「以为是第几步」：锁住进度以后和真实步骤核对，对不上什么都不做（事务回滚，
	// 这一次新建的进度行一起消失）
	if f := exp.check(p, d); f != nil {
		return nil, nil, false, false, f
	}
	if legacy && action == entity.ApprovalActionApprove && p.Current < p.total() {
		return nil, nil, false, false, fail(code.ApprovalPriorSteps)
	}
	if f := checkActor(ctx, tx, a, k, p, id, action, legacy); f != nil {
		return nil, nil, false, false, f
	}

	final := action == entity.ApprovalActionReject || p.Current >= p.total()
	if !final {
		if err := insertRecord(ctx, tx, k, id, d, p, action, false, a, comment, entity.ApprovalSourceCenter); err != nil {
			return nil, nil, false, false, fail(code.ApprovalSaveFailed)
		}
		if _, err := tx.Exec(ctx, `
			UPDATE approval_progress SET current_step = $3, updated_at = NOW() WHERE biz_type = $1 AND biz_id = $2`,
			k.Type, id, p.Current+1); err != nil {
			return nil, nil, false, false, fail(code.ApprovalSaveFailed)
		}
		if err := tx.Commit(ctx); err != nil {
			return nil, nil, false, false, fail(code.ApprovalSaveFailed)
		}
		return nil, &ActionResult{Type: k.Type, Id: id, Action: action, Step: p.Current, TotalSteps: p.total(),
			Status: StatusPending, NextStep: p.Current + 1, NextStepName: p.step(p.Current + 1).Name}, false, false, nil
	}

	var since time.Time
	if err := tx.QueryRow(ctx, `
		UPDATE approval_progress SET executing_since = NOW(), executing_by = $3, updated_at = NOW()
		 WHERE biz_type = $1 AND biz_id = $2
		RETURNING executing_since`, k.Type, id, a.AdminID).Scan(&since); err != nil {
		return nil, nil, false, false, fail(code.ApprovalSaveFailed)
	}
	if err := tx.Commit(ctx); err != nil {
		return nil, nil, false, false, fail(code.ApprovalSaveFailed)
	}
	return &claimed{p: p, d: d, created: created, since: since, by: a.AdminID}, nil, false, false, nil
}

// finish 审批动作的最后一段（又一个短事务）：原逻辑成功就写记录、收尾进度；失败就撤销认领
// （这一次新建的进度行整行删掉）——不留进度、不留记录，与「整体回滚」相同。
//
// 撤销只动**自己的**认领（executing_since、executing_by 都还是这一次写的）。原逻辑跑得比 claimTTL 还久时，
// 认领会被当作进程中途退出而作废，别人可以重新认领、执行（复查第二轮以后再说第 1 条）。这时原来这一次
// 失败了，不能把别人的认领撤掉、更不能把别人已经收好尾的进度行整行删掉。成功时照常写记录、收尾：
// 钱是这一次动的，记录必须有；别人的那一次执行到原逻辑时单据已不在待审，会失败，它的撤销同样不动这里的结果。
//
// 钱会不会因此动两次：不会。四类单据的原逻辑都在自己的事务里先锁单据行、再核对状态，动钱和改状态同一个事务
// （退款 / 提现 / 确认收款 SELECT … FOR UPDATE 后核对状态；驳回关单是带 status=0 条件的 UPDATE；开票不动钱），
// 后来的那一次要么等前一次提交后读到「已处理」，要么前一次失败回滚、它再做一次是正常重试。退款走网关时
// 退款单号是网关侧的幂等键（plugin.RefundRequest.RefundNo）。退款里耗时最长的「联动终止实例」在退款事务
// 提交之后，那时单据已经不在待审，别人再审回 73003。依据和逐条核对见财务复查修复报告。
func finish(ctx context.Context, k *Kind, id int64, cl *claimed, a *actor, action, comment, source string, ok bool) {
	err := func() error {
		tx, err := globals.DB.Pool.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx) //nolint:errcheck
		if _, err := tx.Exec(ctx, `SELECT 1 FROM approval_progress WHERE biz_type = $1 AND biz_id = $2 FOR UPDATE`, k.Type, id); err != nil {
			return err
		}
		if ok {
			status := entity.ApprovalProgressApproved
			if action == entity.ApprovalActionReject {
				status = entity.ApprovalProgressRejected
			}
			if err := insertRecord(ctx, tx, k, id, cl.d, cl.p, action, true, a, comment, source); err != nil {
				return err
			}
			if err := finishProgress(ctx, tx, k, id, cl.p, status); err != nil {
				return err
			}
		} else {
			sql := `UPDATE approval_progress SET executing_since = NULL, executing_by = 0, updated_at = NOW()
			         WHERE biz_type = $1 AND biz_id = $2 AND executing_since = $3 AND executing_by = $4`
			if cl.created {
				sql = `DELETE FROM approval_progress WHERE biz_type = $1 AND biz_id = $2 AND executing_since = $3 AND executing_by = $4`
			}
			tag, err := tx.Exec(ctx, sql, k.Type, id, cl.since, cl.by)
			if err != nil {
				return err
			}
			if tag.RowsAffected() == 0 {
				hlog.CtxWarnf(ctx, "approval: %s %d 执行失败，但认领已过期、被别人接手（或已收尾），不再撤销", k.Type, id)
			}
		}
		return tx.Commit(ctx)
	}()
	if err == nil {
		return
	}
	if ok {
		// 钱 / 单据已经按原逻辑处理完了，只是记录没写进去：照实回成功，留告警给人补记录
		hlog.CtxErrorf(ctx, "[ALERT] approval: %s %d 已执行%s，但审批记录写入失败: %v", k.Type, id, action, err)
		return
	}
	// 撤销认领失败：认领 claimTTL 后自动作废，期间这张单据的审批会回 73014
	hlog.CtxErrorf(ctx, "approval: %s %d 撤销认领失败（%s 后自动作废）: %v", k.Type, id, claimTTL, err)
}

// settleOnPanic 原逻辑 panic 时的收尾（复查第二轮建议修第 1 条），用 defer 挂在执行原逻辑的地方。
//
// 认领在执行原逻辑之前就提交了，panic 时如果走不到 finish，认领就一直留着：claimTTL（10 分钟）内这张单据
// 的任何通过 / 驳回（审批中心和原接口都一样）都要空等 claimWait 再回 73014；钱要是已经动了，还缺一条审批记录。
// （改成认领之前，事务会整体回滚，单据马上就能再审。）
//
// 钱动没动按单据现在还在不在待审判断——原逻辑都是「动钱和改单据状态在同一个事务里」：
//   - 不在待审了：钱已经动了，照常写审批记录、进度收尾（意见后面注明是出错后补记的）；
//   - 还在待审（或读不到）：撤销认领，第一次审批新建的进度行整行删掉，和执行失败一样；读不到时宁可撤销——
//     钱真动了的话单据也已不在待审，再审会回 73003，不会重复执行。
//
// 收完尾把 panic 原样抛出去，交给 hertz 的 recover（回 500、打日志），行为和以前一样。
func settleOnPanic(ctx context.Context, k *Kind, id int64, cl *claimed, a *actor, action, comment, source string) {
	r := recover()
	if r == nil {
		return
	}
	bg := context.WithoutCancel(ctx)
	moved := false
	d, err := loadDoc(bg, globals.DB.Pool, k, id)
	if err != nil {
		hlog.CtxErrorf(bg, "approval: %s %d panic 后读单据失败，按钱没动撤销认领: %v", k.Type, id, err)
	} else {
		moved = d != nil && d.Status != StatusPending
	}
	if moved {
		comment = clip(comment+"（执行时程序出错，按单据已处理补记）", 1000)
	}
	hlog.CtxErrorf(bg, "[ALERT] approval: %s %d 执行%s时程序出错（panic: %v），单据%s，已%s",
		k.Type, id, action, r, map[bool]string{true: "已不在待审", false: "仍在待审"}[moved],
		map[bool]string{true: "补写审批记录", false: "撤销认领，可以马上重新审"}[moved])
	finish(bg, k, id, cl, a, action, comment, source, moved)
	panic(r)
}

// ==================== 原接口（方案 C） ====================

// moduleOn 审批中心模块开着没有（APP_MODULE_FINANCE_ENABLED）。关着时原接口按出厂行为放行，
// 免得配成多步以后把模块关掉、单据卡在第 1 步谁也审不了。
func moduleOn() bool {
	return globals.Cfg == nil || globals.Cfg.Module.Finance.Enabled
}

// LegacyGuard 原有审批接口前面挂的一层（方案 C，协调方 2026-12-03 确认）：
//
//   - 原接口的含义不变，仍是「执行动作」（退款 / 放款 / 开票 / 确认收款）。只有前面的步骤都已通过、
//     当前是最后一步时才放行，并同样检查这一步配的角色和「能否连审」；还有前置步骤没审完时回
//     73006，钱和状态都不动。
//   - 原驳回接口任何一步都能用，驳回即结束，同样检查当前步的角色。
//   - 原接口成功了就写一条审批记录（source=legacy）。
//   - 出厂 1 步、不限角色时，当前步就是最后一步、角色交给原来的接口鉴权，行为与改造前一致。
//   - 单据不存在 / 已处理 / 不属于这一类（比如支付宝的待支付单）时不介入，原接口照旧回它自己的结果。
func LegacyGuard(bizType, action string) app.HandlerFunc {
	return func(ctx context.Context, c *app.RequestContext) {
		k := kindFor(bizType)
		if k == nil || !moduleOn() || globals.DB == nil || globals.DB.Pool == nil {
			c.Next(ctx)
			return
		}
		id, _ := strconv.ParseInt(c.Param("id"), 10, 64)
		if id <= 0 {
			c.Next(ctx)
			return
		}
		d, err := loadDoc(ctx, globals.DB.Pool, k, id)
		if err != nil {
			if isUndefinedTable(err) {
				// 表还没迁移：只可能是出厂配置，照改造前放行
				c.Next(ctx)
				return
			}
			// 其余数据库错误（超时、连接抖动）不放行：这是资金入口，出错时宁可拒绝（复查建议 4）
			hlog.CtxErrorf(ctx, "approval legacy: load %s %d: %v", k.Type, id, err)
			utils.Error(ctx, c, code.ApprovalSaveFailed)
			c.Abort()
			return
		}
		if d == nil || d.Status != StatusPending {
			c.Next(ctx)
			return
		}
		a := loadActor(ctx, c)
		if a == nil {
			// 取不到操作人（不该发生：原接口都挂在管理员鉴权之后）时拒绝，不放行原接口（安全检查顺带提示第一条）。
			// 放行的话这一步既核对不了角色和「能否连审」，也写不了审批记录。
			utils.Error(ctx, c, code.ApprovalRoleDenied)
			c.Abort()
			return
		}
		a.hasAuth(ctx, k.ApproveAuthority)
		a.hasAuth(ctx, k.RejectAuthority)
		cur, err := loadFlow(ctx, k.Type)
		if err != nil {
			utils.Error(ctx, c, code.ApprovalSaveFailed)
			c.Abort()
			return
		}
		cl, _, pass, f := begin(ctx, a, k, id, action, true, "", cur, stepExpect{})
		if pass {
			c.Next(ctx)
			return
		}
		if f != nil {
			utils.Error(ctx, c, f.Code)
			c.Abort()
			return
		}

		comment := legacyComment(c, bizType, action)
		// 原接口原样执行；没有占着连接，同一张单据的其他审批等认领结束。原接口 panic 时同样要收尾
		func() {
			defer settleOnPanic(ctx, k, id, cl, a, action, comment, entity.ApprovalSourceLegacy)
			c.Next(ctx)
		}()

		ok := legacySucceeded(c)
		if ok {
			// 原接口回成功、单据也确实不再待审了，才算这一步审过（读失败时按原接口的结果算）
			if d3, err := loadDoc(ctx, globals.DB.Pool, k, id); err == nil && d3 != nil && d3.Status == StatusPending {
				ok = false
			}
		}
		finish(ctx, k, id, cl, a, action, comment, entity.ApprovalSourceLegacy, ok)
	}
}

// legacySucceeded 原接口的响应是不是成功（统一响应里的 success；重复确认收款虽是成功码但没有执行动作）。
func legacySucceeded(c *app.RequestContext) bool {
	var r struct {
		Code    int  `json:"code"`
		Success bool `json:"success"`
	}
	if err := sonic.Unmarshal(c.Response.Body(), &r); err != nil {
		return false
	}
	return r.Success && r.Code != code.PaymentModAlreadyConfirmed
}

// legacyComment 从原接口的请求体里取意见：各接口字段名不一样。
func legacyComment(c *app.RequestContext, bizType, action string) string {
	var b map[string]any
	if err := sonic.Unmarshal(c.Request.Body(), &b); err != nil {
		return ""
	}
	keys := []string{"remark", "note", "reason", "reject_reason"}
	switch {
	case bizType == TypeRefund && action == entity.ApprovalActionReject:
		keys = []string{"reject_reason"}
	case bizType == TypeRefund:
		keys = []string{"remark"}
	case bizType == TypeWithdrawal:
		keys = []string{"note"}
	case bizType == TypeOfflinePayment:
		keys = []string{"remark"}
	case bizType == TypeFapiao && action == entity.ApprovalActionReject:
		keys = []string{"reason"}
	case bizType == TypeFapiao:
		keys = []string{"remark"}
	}
	for _, key := range keys {
		if s, ok := b[key].(string); ok && s != "" {
			return s
		}
	}
	return ""
}
