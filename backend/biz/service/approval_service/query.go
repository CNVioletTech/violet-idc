package approval_service

import (
	"context"
	"strconv"
	"strings"
	"time"

	"Printf/backend_template/biz/middleware"
	"Printf/backend_template/biz/model/entity"
	"Printf/backend_template/biz/model/repo"
	"Printf/backend_template/biz/service/payment_service"
	"Printf/backend_template/biz/utils"
	"Printf/backend_template/internal/globals"
	"Printf/backend_template/pkg/code"

	"github.com/cloudwego/hertz/pkg/app"
	"github.com/cloudwego/hertz/pkg/common/hlog"
)

// mineScanLimit 「待我审批」要逐条判断能不能审，最多看这么多张待审单据。
const mineScanLimit = 5000

// visibleKinds 这个人在审批中心能看到的类型：沿用原列表页的权限点（现有角色看到的不多不少）。
func visibleKinds(ctx context.Context, a *actor) []*Kind {
	out := []*Kind{}
	for _, k := range availableKinds() {
		if a.Super || middleware.RoleHasAuthority(ctx, a.RoleID, k.ViewAuthority) {
			out = append(out, k)
		}
	}
	return out
}

func unionSQL(ks []*Kind) string {
	parts := make([]string, 0, len(ks))
	for _, k := range ks {
		parts = append(parts, k.listSQL)
	}
	return strings.Join(parts, "\nUNION ALL\n")
}

// parseTime 接受 YYYY-MM-DD 或 YYYY-MM-DD HH:mm:ss；endOfDay=true 时纯日期按当天结束算。
func parseTime(s string, endOfDay bool) (*time.Time, bool) {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil, true
	}
	if t, err := time.ParseInLocation(timeLayout, s, time.Local); err == nil {
		return &t, true
	}
	if t, err := time.ParseInLocation("2006-01-02", s, time.Local); err == nil {
		if endOfDay {
			t = t.Add(24*time.Hour - time.Nanosecond)
		}
		return &t, true
	}
	return nil, false
}

// ==================== 列表 ====================

// ListReq GET /admin/approvals 的筛选条件。
type ListReq struct {
	Types     []string // 空 = 能看到的全部
	Status    string   // pending / approved / rejected / closed，空 = 全部
	TenantId  int64    // 申请人（客户 / 租户）
	Keyword   string   // 单号或客户名称
	StartTime string   // 申请时间起
	EndTime   string   // 申请时间止
	Mine      bool     // 只看当前这一步我能审的
	Page      int
	Limit     int
}

// Item 列表里的一张单据。
type Item struct {
	Type            string   `json:"type"`
	TypeTitle       string   `json:"type_title"`
	Id              int64    `json:"id"`
	No              string   `json:"no"`
	TenantId        int64    `json:"tenant_id"`
	TenantName      string   `json:"tenant_name"`
	Username        string   `json:"username"`
	Amount          string   `json:"amount"`
	Status          string   `json:"status"`
	RawStatus       int      `json:"raw_status"`
	Summary         string   `json:"summary"`
	CreatedAt       string   `json:"created_at"`
	CurrentStep     int      `json:"current_step"`      // 待审时：当前第几步；已结束为 0
	TotalSteps      int      `json:"total_steps"`       // 共几步（已开始审的按开始时的配置）
	CurrentStepName string   `json:"current_step_name"` // 待审时：当前步骤名称
	FinalStep       bool     `json:"final_step"`        // 当前是最后一步：通过即执行原动作（退款 / 放款 / 到账 / 开票）
	CanApprove      bool     `json:"can_approve"`
	CanReject       bool     `json:"can_reject"`
	RejectSupported bool     `json:"reject_supported"`
	FinalFields     []string `json:"final_fields"` // 最后一步通过时可带的字段
	BlockedReason   string   `json:"blocked_reason,omitempty"`
}

// TypeStat 能看到的类型 + 待审数（页签角标）。
type TypeStat struct {
	Type    string `json:"type"`
	Title   string `json:"title"`
	Pending int64  `json:"pending"`
}

// ListResp 列表结果。
type ListResp struct {
	List  []Item     `json:"list"`
	Count int64      `json:"count"`
	Types []TypeStat `json:"types"`
}

type rowScan struct {
	Item
	progRaw    *string
	progAllow  *bool
	progStep   *int
	progStatus *string
	progStart  *time.Time
	created    time.Time
}

// List 审批中心列表。
func List(ctx context.Context, c *app.RequestContext, req ListReq) (*ListResp, *Fail) {
	a := loadActor(ctx, c)
	if a == nil {
		return nil, fail(code.ApprovalRoleDenied)
	}
	visible := visibleKinds(ctx, a)
	resp := &ListResp{List: []Item{}, Types: []TypeStat{}}
	if len(visible) == 0 {
		return resp, nil
	}
	// 页签：能看到的每一类 + 待审数
	pend := map[string]int64{}
	if rows, err := globals.DB.Pool.Query(ctx,
		`SELECT u.biz_type, COUNT(*) FROM (`+unionSQL(visible)+`) u WHERE u.status = 'pending' GROUP BY 1`); err == nil {
		for rows.Next() {
			var t string
			var n int64
			if rows.Scan(&t, &n) == nil {
				pend[t] = n
			}
		}
		rows.Close()
	}
	for _, k := range visible {
		resp.Types = append(resp.Types, TypeStat{Type: k.Type, Title: k.Title, Pending: pend[k.Type]})
	}

	// 要查的类型 = 请求的 ∩ 能看到的
	ks := visible
	if len(req.Types) > 0 {
		want := map[string]bool{}
		for _, t := range req.Types {
			if t = strings.TrimSpace(t); t != "" {
				if kindFor(t) == nil {
					return nil, fail(code.ApprovalTypeUnknown)
				}
				want[t] = true
			}
		}
		ks = nil
		for _, k := range visible {
			if want[k.Type] {
				ks = append(ks, k)
			}
		}
		if len(ks) == 0 {
			return resp, nil
		}
	}

	where := []string{"1=1"}
	args := []any{}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	switch req.Status {
	case "":
	case StatusPending, StatusApproved, StatusRejected, StatusClosed:
		add("u.status = ?", req.Status)
	default:
		return nil, fail(code.ApprovalInvalidRequest)
	}
	if req.Mine {
		if req.Status != "" && req.Status != StatusPending {
			return resp, nil
		}
		if req.Status == "" {
			add("u.status = ?", StatusPending)
		}
	}
	if req.TenantId > 0 {
		add("u.tenant_id = ?", req.TenantId)
	}
	if kw := strings.TrimSpace(req.Keyword); kw != "" {
		add("(u.biz_no ILIKE ? OR COALESCE(t.name, '') ILIKE ?)", "%"+kw+"%")
	}
	st, ok1 := parseTime(req.StartTime, false)
	et, ok2 := parseTime(req.EndTime, true)
	if !ok1 || !ok2 {
		return nil, fail(code.ApprovalInvalidRequest)
	}
	if st != nil {
		add("u.created_at >= ?", *st)
	}
	if et != nil {
		add("u.created_at <= ?", *et)
	}

	from := ` FROM (` + unionSQL(ks) + `) u
		LEFT JOIN approval_progress p ON p.biz_type = u.biz_type AND p.biz_id = u.biz_id
		LEFT JOIN tenants t ON t.id = u.tenant_id
		WHERE ` + strings.Join(where, " AND ")
	sel := `SELECT u.biz_type, u.biz_id, u.biz_no, u.tenant_id, u.amount, u.raw_status, u.status, u.created_at, u.summary,
	               p.steps::text, p.allow_same_approver, p.current_step, p.status, p.started_at` + from +
		` ORDER BY u.created_at DESC, u.biz_id DESC`

	page, limit := req.Page, req.Limit
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}

	var rowsSQL string
	if req.Mine {
		rowsSQL = sel + " LIMIT " + strconv.Itoa(mineScanLimit)
	} else {
		if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*)`+from, args...).Scan(&resp.Count); err != nil {
			hlog.CtxErrorf(ctx, "approval list count: %v", err)
			return nil, fail(code.ApprovalSaveFailed)
		}
		rowsSQL = sel + " LIMIT " + strconv.Itoa(limit) + " OFFSET " + strconv.Itoa((page-1)*limit)
	}
	rows, err := globals.DB.Pool.Query(ctx, rowsSQL, args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "approval list: %v", err)
		return nil, fail(code.ApprovalSaveFailed)
	}
	var list []*rowScan
	for rows.Next() {
		r := &rowScan{}
		if err := rows.Scan(&r.Type, &r.Id, &r.No, &r.TenantId, &r.Amount, &r.RawStatus, &r.Status, &r.created, &r.Summary,
			&r.progRaw, &r.progAllow, &r.progStep, &r.progStatus, &r.progStart); err != nil {
			rows.Close()
			hlog.CtxErrorf(ctx, "approval list scan: %v", err)
			return nil, fail(code.ApprovalSaveFailed)
		}
		list = append(list, r)
	}
	rows.Close()

	ev := newEvaluator(ctx, a)
	ev.loadRejectable(list)
	items := make([]Item, 0, len(list))
	for _, r := range list {
		it := ev.fill(r)
		if req.Mine && !(it.CanApprove || it.CanReject) {
			continue
		}
		items = append(items, it)
	}
	if req.Mine {
		resp.Count = int64(len(items))
		lo := (page - 1) * limit
		if lo > len(items) {
			lo = len(items)
		}
		hi := lo + limit
		if hi > len(items) {
			hi = len(items)
		}
		items = items[lo:hi]
	}
	fillIdentity(ctx, items)
	resp.List = items
	return resp, nil
}

func fillIdentity(ctx context.Context, items []Item) {
	ids := make([]int64, 0, len(items))
	for _, it := range items {
		ids = append(ids, it.TenantId)
	}
	idm := repo.FindTenantIdentities(ctx, ids)
	for i := range items {
		if v, ok := idm[items[i].TenantId]; ok {
			items[i].TenantName, items[i].Username = v.TenantName, v.Username
		}
	}
}

// evaluator 判断一张待审单据当前这一步「我」能不能审（与 act / LegacyGuard 用同一套规则）。
type evaluator struct {
	ctx   context.Context
	a     *actor
	flows map[string]Flow // 各类当前配置（还没开始审的单据按它）
	mine  map[string]bool // 我在本轮已经通过过前面步骤的单据（type:id）
	auth  map[string]bool // 权限点缓存
	gates map[string]bool // centerGate 的缓存（type:action）
	// noReject 这一页里所属类别能驳回、但这张单据不能驳回的（type:id），见 Kind.rejectableIDs
	noReject map[string]bool
}

// loadRejectable 一次查好这一页里哪些单据不能驳回（每类一条查询）。查询出错时按不能驳回算（只少一个按钮，
// 通过不受影响；驳回接口自己还会再查一次）。
func (ev *evaluator) loadRejectable(rows []*rowScan) {
	ev.noReject = map[string]bool{}
	byType := map[string][]int64{}
	for _, r := range rows {
		byType[r.Type] = append(byType[r.Type], r.Id)
	}
	for t, ids := range byType {
		k := kindFor(t)
		if k == nil || !k.RejectSupported() || k.rejectableSQL == "" {
			continue
		}
		ok, err := k.rejectableIDs(ev.ctx, ids)
		if err != nil {
			hlog.CtxErrorf(ev.ctx, "approval: rejectable %s: %v", t, err)
		}
		for _, id := range ids {
			if !ok[id] {
				ev.noReject[t+":"+strconv.FormatInt(id, 10)] = true
			}
		}
	}
}

func newEvaluator(ctx context.Context, a *actor) *evaluator {
	ev := &evaluator{ctx: ctx, a: a, flows: map[string]Flow{}, mine: map[string]bool{}, auth: map[string]bool{}, gates: map[string]bool{}}
	if rows, err := globals.DB.Pool.Query(ctx, `
		SELECT DISTINCT r.biz_type, r.biz_id FROM approval_records r
		  JOIN approval_progress p ON p.biz_type = r.biz_type AND p.biz_id = r.biz_id
		 WHERE r.admin_id = $1 AND r.action = 'approve' AND p.status = 'pending' AND r.created_at >= p.started_at`, a.AdminID); err == nil {
		for rows.Next() {
			var t string
			var id int64
			if rows.Scan(&t, &id) == nil {
				ev.mine[t+":"+strconv.FormatInt(id, 10)] = true
			}
		}
		rows.Close()
	}
	return ev
}

func (ev *evaluator) flow(t string) Flow {
	if f, ok := ev.flows[t]; ok {
		return f
	}
	fr, err := loadFlow(ev.ctx, t)
	if err != nil {
		fr.Flow = factoryFlow()
	}
	ev.flows[t] = fr.Flow
	return fr.Flow
}

// stepNow 一张待审单据当前按哪个流程、走到第几步、本轮开始以来我审过没有。
func (ev *evaluator) stepNow(r *rowScan) (Flow, int) {
	f, cur := ev.flow(r.Type), 1
	if multiStepOn() && r.progStatus != nil && *r.progStatus == entity.ApprovalProgressPending && r.progRaw != nil {
		if steps := parseSteps(*r.progRaw); steps != nil {
			f = Flow{Steps: steps, AllowSameApprover: r.progAllow != nil && *r.progAllow}
			if r.progStep != nil {
				cur = *r.progStep
			}
		}
	}
	if cur < 1 {
		cur = 1
	}
	if cur > f.total() {
		cur = f.total()
	}
	return f, cur
}

func (ev *evaluator) fill(r *rowScan) Item {
	it := r.Item
	k := kindFor(it.Type)
	it.CreatedAt = fmtTime(r.created)
	if k == nil {
		return it
	}
	it.TypeTitle = k.Title
	it.RejectSupported = k.RejectSupported() && !ev.noReject[it.Type+":"+strconv.FormatInt(it.Id, 10)]
	it.FinalFields = k.FinalFields
	if it.FinalFields == nil {
		it.FinalFields = []string{}
	}
	if it.Status != StatusPending {
		if r.progRaw != nil {
			if steps := parseSteps(*r.progRaw); steps != nil && multiStepOn() {
				it.TotalSteps = len(steps)
			}
		}
		if it.TotalSteps == 0 {
			it.TotalSteps = 1
		}
		return it
	}
	f, cur := ev.stepNow(r)
	it.CurrentStep, it.TotalSteps = cur, f.total()
	it.CurrentStepName = f.step(cur).Name
	it.FinalStep = cur >= f.total()

	s := f.step(cur)
	approveOK := ev.roleOK(k, s, entity.ApprovalActionApprove)
	rejectOK := it.RejectSupported && ev.roleOK(k, s, entity.ApprovalActionReject)
	if !approveOK && !rejectOK {
		it.BlockedReason = "role"
	}
	if (approveOK || rejectOK) && !f.AllowSameApprover && cur > 1 && ev.mine[it.Type+":"+strconv.FormatInt(it.Id, 10)] {
		approveOK, rejectOK = false, false
		it.BlockedReason = "same_approver"
	}
	// 审批中心接口的按类把关（centerGate）：既没勾审批中心的「通过 / 驳回」权限点、也没有这一类原来的
	// 通过 / 驳回权限点的角色，就算步骤里配了它也不能在审批中心审——按钮不亮，免得点下去被拒
	gA, gR := ev.gate(k, entity.ApprovalActionApprove), ev.gate(k, entity.ApprovalActionReject)
	if (approveOK && !gA) || (rejectOK && !gR) {
		approveOK, rejectOK = approveOK && gA, rejectOK && gR
		if !approveOK && !rejectOK {
			it.BlockedReason = "center_permission"
		}
	}
	it.CanApprove, it.CanReject = approveOK, rejectOK
	return it
}

func (ev *evaluator) gate(k *Kind, action string) bool {
	key := k.Type + ":" + action
	if v, ok := ev.gates[key]; ok {
		return v
	}
	v := centerGate(ev.ctx, ev.a, k, action)
	ev.gates[key] = v
	return v
}

func (ev *evaluator) roleOK(k *Kind, s Step, action string) bool {
	if len(s.RoleIDs) > 0 {
		return roleAllowed(ev.ctx, ev.a, k, s, action, false)
	}
	auth := k.ApproveAuthority
	if action == entity.ApprovalActionReject {
		auth = k.RejectAuthority
	}
	if v, ok := ev.auth[auth]; ok {
		return v
	}
	v := roleAllowed(ev.ctx, ev.a, k, s, action, false)
	ev.auth[auth] = v
	return v
}

// ==================== 详情 ====================

// StepState 详情里每一步的状态。
type StepState struct {
	StepView
	State  string  `json:"state"` // approved / rejected / current / waiting；历史单据没有记录时为空
	Record *Record `json:"record,omitempty"`
}

// DetailFlow 详情里的流程。
type DetailFlow struct {
	TotalSteps        int         `json:"total_steps"`
	CurrentStep       int         `json:"current_step"`
	AllowSameApprover bool        `json:"allow_same_approver"`
	Started           bool        `json:"started"` // 已开始审：按开始时拍下的配置走完，改配置不影响它
	Steps             []StepState `json:"steps"`
}

// Detail 单据详情。
type Detail struct {
	Item
	Flow    DetailFlow     `json:"flow"`
	Biz     map[string]any `json:"biz"`
	Records []Record       `json:"records"`
}

// GetDetail GET /admin/approvals/:type/:id
func GetDetail(ctx context.Context, c *app.RequestContext, bizType string, id int64) (*Detail, *Fail) {
	a := loadActor(ctx, c)
	if a == nil {
		return nil, fail(code.ApprovalRoleDenied)
	}
	k := kindFor(bizType)
	if k == nil {
		return nil, fail(code.ApprovalTypeUnknown)
	}
	if !a.Super && !middleware.RoleHasAuthority(ctx, a.RoleID, k.ViewAuthority) {
		return nil, fail(code.ApprovalRoleDenied)
	}
	r := &rowScan{}
	err := globals.DB.Pool.QueryRow(ctx, `
		SELECT u.biz_type, u.biz_id, u.biz_no, u.tenant_id, u.amount, u.raw_status, u.status, u.created_at, u.summary,
		       p.steps::text, p.allow_same_approver, p.current_step, p.status, p.started_at
		  FROM (`+k.scope()+`) u
		  LEFT JOIN approval_progress p ON p.biz_type = u.biz_type AND p.biz_id = u.biz_id
		 WHERE u.biz_id = $1`, id).
		Scan(&r.Type, &r.Id, &r.No, &r.TenantId, &r.Amount, &r.RawStatus, &r.Status, &r.created, &r.Summary,
			&r.progRaw, &r.progAllow, &r.progStep, &r.progStatus, &r.progStart)
	if err != nil {
		return nil, fail(code.ApprovalNotFound)
	}
	ev := newEvaluator(ctx, a)
	ev.loadRejectable([]*rowScan{r})
	items := []Item{ev.fill(r)}
	fillIdentity(ctx, items)
	d := &Detail{Item: items[0], Records: []Record{}}
	if d.Biz, err = k.detail(ctx, id); err != nil {
		hlog.CtxErrorf(ctx, "approval detail %s %d: %v", k.Type, id, err)
		d.Biz = map[string]any{}
	}
	if k.Type == TypeRefund {
		// 后台「退回多收的钱」允许发起人自己审批（很多站只有一个超管），详情告诉前端「发起人就是你」，前端据此提示
		// （2.6.3.1 第四轮复核 四-P2-4）。客户自己申请的退款单 initiated_by_admin 是 0，这里恒为 false。
		by := bizInt64(d.Biz["initiated_by_admin"])
		d.Biz["initiated_by_me"] = by > 0 && by == a.AdminID
	}
	if k.notices != nil {
		// 要管理员自己处理的事：还没审的是预告（现在通过会怎样），审过的是通过时记下的
		ns := k.notices(ctx, utils.RequestLang(ctx, c), id)
		if ns == nil {
			ns = []payment_service.RefundNotice{}
		}
		d.Biz["notices"] = ns
	}
	recs, _ := listRecords(ctx, RecordsReq{Types: []string{k.Type}, BizId: id, Limit: 200, Asc: true}, []*Kind{k})
	if recs != nil {
		d.Records = recs.List
	}

	// 流程：待审的按「当前生效的那份」（已开始的是快照）；已结束的按进度快照，没有就按当前配置
	var f Flow
	cur := 0
	if d.Status == StatusPending {
		f, cur = ev.stepNow(r)
	} else {
		f = ev.flow(k.Type)
		if r.progRaw != nil && multiStepOn() {
			if steps := parseSteps(*r.progRaw); steps != nil {
				f = Flow{Steps: steps, AllowSameApprover: r.progAllow != nil && *r.progAllow}
			}
		}
	}
	started := d.Status == StatusPending && multiStepOn() && r.progStatus != nil && *r.progStatus == entity.ApprovalProgressPending
	d.Flow = DetailFlow{TotalSteps: f.total(), CurrentStep: cur, AllowSameApprover: f.AllowSameApprover, Started: started, Steps: []StepState{}}
	// 本轮的记录：进度开始以来的
	var since time.Time
	if r.progStart != nil {
		since = *r.progStart
	}
	byStep := map[int]*Record{}
	for i := range d.Records {
		rec := &d.Records[i]
		if !since.IsZero() && rec.createdAt.Before(since) {
			continue
		}
		byStep[rec.Step] = rec
	}
	for _, sv := range stepViews(ctx, f) {
		ss := StepState{StepView: sv}
		if rec := byStep[sv.Step]; rec != nil {
			ss.Record = rec
			ss.State = StatusApproved
			if rec.Action == entity.ApprovalActionReject {
				ss.State = StatusRejected
			}
		} else if d.Status == StatusPending {
			if sv.Step == cur {
				ss.State = "current"
			} else if sv.Step > cur {
				ss.State = "waiting"
			}
		}
		d.Flow.Steps = append(d.Flow.Steps, ss)
	}
	return d, nil
}

// ==================== 审批记录 ====================

// Record 一条审批记录。
type Record struct {
	Id         int64  `json:"id"`
	Type       string `json:"type"`
	TypeTitle  string `json:"type_title"`
	BizId      int64  `json:"biz_id"`
	BizNo      string `json:"biz_no"`
	TenantId   int64  `json:"tenant_id"`
	Step       int    `json:"step"`
	TotalSteps int    `json:"total_steps"`
	StepName   string `json:"step_name"`
	Action     string `json:"action"` // approve / reject
	Final      bool   `json:"final"`  // 这一条执行了原动作（最后一步通过 / 驳回）
	AdminId    int64  `json:"admin_id"`
	AdminName  string `json:"admin_name"`
	RoleId     int64  `json:"role_id"`
	RoleName   string `json:"role_name"`
	Comment    string `json:"comment"`
	Source     string `json:"source"` // center = 审批中心，legacy = 原接口
	CreatedAt  string `json:"created_at"`
	createdAt  time.Time
}

// RecordsReq GET /admin/approval-records 的筛选条件。
type RecordsReq struct {
	Types     []string
	BizId     int64
	TenantId  int64
	AdminId   int64
	Action    string
	Source    string
	StartTime string
	EndTime   string
	Page      int
	Limit     int
	Asc       bool
}

// RecordsResp 审批记录列表。
type RecordsResp struct {
	List  []Record `json:"list"`
	Count int64    `json:"count"`
}

// ListRecords 审批记录（只列这个人能看到的类型）。
func ListRecords(ctx context.Context, c *app.RequestContext, req RecordsReq) (*RecordsResp, *Fail) {
	a := loadActor(ctx, c)
	if a == nil {
		return nil, fail(code.ApprovalRoleDenied)
	}
	return listRecords(ctx, req, visibleKinds(ctx, a))
}

func listRecords(ctx context.Context, req RecordsReq, visible []*Kind) (*RecordsResp, *Fail) {
	resp := &RecordsResp{List: []Record{}}
	allowed := map[string]bool{}
	for _, k := range visible {
		allowed[k.Type] = true
	}
	types := []string{}
	if len(req.Types) > 0 {
		for _, t := range req.Types {
			t = strings.TrimSpace(t)
			if t == "" {
				continue
			}
			if kindFor(t) == nil {
				return nil, fail(code.ApprovalTypeUnknown)
			}
			if allowed[t] {
				types = append(types, t)
			}
		}
	} else {
		for t := range allowed {
			types = append(types, t)
		}
	}
	if len(types) == 0 {
		return resp, nil
	}
	where := []string{"biz_type = ANY($1)"}
	args := []any{types}
	add := func(cond string, v any) {
		args = append(args, v)
		where = append(where, strings.ReplaceAll(cond, "?", "$"+strconv.Itoa(len(args))))
	}
	if req.BizId > 0 {
		add("biz_id = ?", req.BizId)
	}
	if req.TenantId > 0 {
		add("tenant_id = ?", req.TenantId)
	}
	if req.AdminId > 0 {
		add("admin_id = ?", req.AdminId)
	}
	switch req.Action {
	case "":
	case entity.ApprovalActionApprove, entity.ApprovalActionReject:
		add("action = ?", req.Action)
	default:
		return nil, fail(code.ApprovalInvalidRequest)
	}
	switch req.Source {
	case "":
	case entity.ApprovalSourceCenter, entity.ApprovalSourceLegacy:
		add("source = ?", req.Source)
	default:
		return nil, fail(code.ApprovalInvalidRequest)
	}
	st, ok1 := parseTime(req.StartTime, false)
	et, ok2 := parseTime(req.EndTime, true)
	if !ok1 || !ok2 {
		return nil, fail(code.ApprovalInvalidRequest)
	}
	if st != nil {
		add("created_at >= ?", *st)
	}
	if et != nil {
		add("created_at <= ?", *et)
	}
	w := strings.Join(where, " AND ")
	if err := globals.DB.Pool.QueryRow(ctx, `SELECT COUNT(*) FROM approval_records WHERE `+w, args...).Scan(&resp.Count); err != nil {
		if !isUndefinedTable(err) {
			hlog.CtxErrorf(ctx, "approval records count: %v", err)
		}
		return resp, nil
	}
	page, limit := req.Page, req.Limit
	if page < 1 {
		page = 1
	}
	if limit < 1 {
		limit = 20
	}
	if limit > 200 {
		limit = 200
	}
	order := "id DESC"
	if req.Asc {
		order = "id ASC"
	}
	rows, err := globals.DB.Pool.Query(ctx, `
		SELECT id, biz_type, biz_id, biz_no, tenant_id, step, total_steps, step_name, action, final,
		       admin_id, admin_name, role_id, role_name, comment, source, created_at
		  FROM approval_records WHERE `+w+` ORDER BY `+order+
		` LIMIT `+strconv.Itoa(limit)+` OFFSET `+strconv.Itoa((page-1)*limit), args...)
	if err != nil {
		hlog.CtxErrorf(ctx, "approval records: %v", err)
		return resp, nil
	}
	defer rows.Close()
	for rows.Next() {
		var r Record
		if err := rows.Scan(&r.Id, &r.Type, &r.BizId, &r.BizNo, &r.TenantId, &r.Step, &r.TotalSteps, &r.StepName,
			&r.Action, &r.Final, &r.AdminId, &r.AdminName, &r.RoleId, &r.RoleName, &r.Comment, &r.Source, &r.createdAt); err != nil {
			continue
		}
		r.CreatedAt = fmtTime(r.createdAt)
		if k := kinds[r.Type]; k != nil {
			r.TypeTitle = k.Title
		}
		resp.List = append(resp.List, r)
	}
	return resp, nil
}

// bizInt64 单据详情（JSON 解出来的 map）里的整数字段：数字可能是 float64、json.Number 或字符串。
func bizInt64(v any) int64 {
	switch x := v.(type) {
	case float64:
		return int64(x)
	case int64:
		return x
	case int:
		return int64(x)
	case interface{ Int64() (int64, error) }:
		n, _ := x.Int64()
		return n
	case string:
		n, _ := strconv.ParseInt(x, 10, 64)
		return n
	}
	return 0
}
